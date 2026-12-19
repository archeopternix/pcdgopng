// SPDX-License-Identifier: GPL-2.0-only

package main

import (
	"context"
	"fmt"
	"log"
	"os"
	"path/filepath"
	"runtime"
	"slices"
	"strings"

	yui "github.com/archeopternix/goyui"
	"github.com/archeopternix/pcdgopng/internal/convert"
	"github.com/archeopternix/pcdgopng/photoeditor"
	"github.com/gogpu/gogpu"
	"github.com/gogpu/ui/core/datatable"
	"github.com/gogpu/ui/widget"
)

const removeWidth = 74

type queueRow struct {
	source, root, origin   string
	size                   int64
	status, detail, output string
}

func (a *wizard) filesPage() yui.Component {
	a.refreshFiles()
	addFile := func() {
		a.pick(gogpu.FileDialogOptions{Title: "Add file", Multiple: true, Filters: []gogpu.FileTypeFilter{{Name: "Photo CD images", Extensions: []string{"*.pcd"}}}}, func(paths []string) { a.add(paths, "Added") })
	}
	addFolder := func() {
		a.pick(gogpu.FileDialogOptions{Title: "Add folder", Directory: true}, func(paths []string) { a.add(paths, "Folder") })
	}
	table := yui.DataTable("Files to convert", []yui.TableColumn{
		{ID: "file", Title: "File"}, {ID: "size", Title: "Size", Width: 110}, {ID: "source", Title: "Source", Width: 108}, {ID: "remove", Title: "Remove", Width: removeWidth},
	}, a.count, a.selected, func(i int, col string) string {
		if i < 0 || i >= len(a.rows) {
			return ""
		}
		row := a.rows[i]
		switch col {
		case "size":
			return fileSize(row.size)
		case "source":
			return row.origin
		case "remove":
			return "    ×"
		}
		return filepath.Base(row.source)
	}, nil, nil)
	grid := yui.WrapNative(table, func(w widget.Widget) widget.Widget {
		a.drops.queue = &activatingTable{Widget: w.(*datatable.Widget), selected: a.selected, activate: a.openEditor, remove: a.remove}
		return a.drops.queue
	})
	a.placeholder = yui.NewRegion(yui.Box(yui.BoxStyle{Surface: yui.Raised, Width: 322, PaddingX: 12, PaddingY: 16, Radius: 6}, yui.Text("Drop PCD files, folders, or a mounted Photo CD").Muted()))
	a.placeholder.SetVisible(len(a.rows) == 0)
	a.drops.highlight = yui.NewRegion(yui.Box(yui.BoxStyle{Surface: yui.AccentTint, PaddingX: 32, PaddingY: 20, Radius: 8, Border: true}, yui.Text("Release to add files").Bold()))
	a.drops.leave()
	return yui.Column().Gap(8).Children(
		yui.Row().Gap(8).Children(yui.Button("Add file").EnabledWhen(a.ready).OnClick(addFile), yui.Button("Add folder").EnabledWhen(a.ready).OnClick(addFolder)),
		yui.Expanded(yui.Stack(yui.Center, grid, a.placeholder, a.drops.highlight)), a.detailLine())
}

func fileCount(n int) string {
	if n == 1 {
		return "1 file"
	}
	return fmt.Sprintf("%d files", n)
}

func fileSize(n int64) string {
	if n < 1000000 {
		return fmt.Sprintf("%.1f KB", float64(n)/1000)
	}
	return fmt.Sprintf("%.1f MB", float64(n)/1e6)
}

func (a *wizard) refreshFiles() {
	a.count.Set(len(a.rows))
	a.canAdvance.Set(len(a.rows) > 0)
	if a.placeholder != nil {
		a.placeholder.SetVisible(len(a.rows) == 0)
	}
	if !a.chosen {
		path := ""
		if len(a.rows) > 0 {
			path = filepath.Dir(a.rows[0].source)
		}
		a.destination.Set(path)
	}
	if len(a.rows) == 0 {
		a.status.Set("No files added yet.")
		return
	}
	var total int64
	for _, row := range a.rows {
		total += row.size
	}
	a.status.Set(fmt.Sprintf("%s · %s", fileCount(len(a.rows)), fileSize(total)))
}

func (a *wizard) add(paths []string, origin string) {
	if !a.ready.Get() || a.stage != addFiles {
		return
	}
	a.status.Set("Scanning for PCD images…")
	a.canAdvance.Set(false)
	seen := make(map[string]bool, len(a.rows))
	for _, r := range a.rows {
		seen[pathKey(r.source)] = true
	}
	a.async(func(ctx context.Context) func() {
		var added []queueRow
		var skipped, duplicates, unreadable int
		for _, path := range paths {
			if ctx.Err() != nil {
				break
			}
			info, err := os.Lstat(path)
			if err == nil && info.Mode().IsRegular() && !strings.EqualFold(filepath.Ext(path), ".pcd") {
				skipped++
				continue
			}
			found, walkErrors, err := convert.Discover(ctx, path, "")
			for _, e := range walkErrors {
				log.Print(e)
				unreadable++
			}
			if err != nil {
				log.Print(err)
				unreadable++
				continue
			}
			source := origin
			if info != nil && info.IsDir() {
				source = "Folder"
			}
			for _, file := range found.Files {
				if ctx.Err() != nil {
					break
				}
				key := pathKey(file)
				if seen[key] {
					duplicates++
					continue
				}
				stat, err := os.Stat(file)
				if err != nil {
					log.Print(err)
					unreadable++
					continue
				}
				seen[key] = true
				added = append(added, queueRow{source: file, root: found.Root, origin: source, size: stat.Size()})
			}
		}
		return func() {
			a.rows = append(a.rows, added...)
			a.refreshFiles()
			if skipped+unreadable+duplicates > 0 {
				message := fmt.Sprintf("%d added", len(added))
				if skipped > 0 {
					message += fmt.Sprintf(" · %d skipped (not PCD)", skipped)
				}
				if duplicates > 0 {
					message += fmt.Sprintf(" · %d duplicates", duplicates)
				}
				if unreadable > 0 {
					message += fmt.Sprintf(" · %d unreadable or unsupported", unreadable)
				}
				a.status.Set(message)
			} else if len(added) == 0 {
				a.status.Set("No PCD files found in folder.")
			}
		}
	})
}

func (a *wizard) remove(i int) {
	if !a.ready.Get() || i < 0 || i >= len(a.rows) {
		return
	}
	a.selected.Set(-1)
	a.rows = slices.Delete(a.rows, i, i+1)
	a.refreshFiles()
}

func (a *wizard) showDetail(i int) {
	text := ""
	if i >= 0 && i < len(a.rows) {
		r := a.rows[i]
		text = r.source
		if r.detail != "" {
			text += " · " + strings.ReplaceAll(r.detail, "\n", " ")
		}
	}
	a.detail.Set(text)
}

func (a *wizard) detailLine() yui.Component {
	return yui.TextFunc(a.detail.Get, yui.Observe(a.detail)).MiddleEllipsis().Size(12)
}

func (a *wizard) openEditor(index int) {
	if !a.ready.Get() || index < 0 || index >= len(a.rows) {
		return
	}
	row := a.rows[index]
	opts := a.options()
	closeEditor := func() {
		a.editor = nil
		a.window.ui.SetRoot(a.window.root)
		a.ready.Set(true)
	}
	next := photoeditor.New(a.ctx, photoeditor.Options{
		Name: filepath.Base(row.source),
		Load: func(workCtx context.Context, full bool) (photoeditor.Source, error) {
			return loadEditorSource(workCtx, row, opts, full)
		},
		Post:       func(update func()) { a.window.post(a.ctx, update) },
		OnCancel:   closeEditor,
		LoadPreset: func() (string, []byte, error) { return a.window.loadPreset(a.ctx, filepath.Dir(row.source)) },
		SavePreset: func(data []byte) (string, error) { return a.window.savePreset(a.ctx, filepath.Dir(row.source), data) },
		OnSaved: func(message string) {
			closeEditor()
			a.rows[index].detail = message
			a.showDetail(index)
			a.status.Set("Saved edited PNG")
		},
	})
	root, err := nativeWidget(next.Component())
	if err != nil {
		a.status.Set(err.Error())
		return
	}
	a.editor = next
	a.ready.Set(false)

	a.window.ui.SetRoot(root)
	a.editor.Open()
}

func pathKey(path string) string {
	if runtime.GOOS == "windows" {
		return strings.ToLower(path)
	}
	return path
}
