// SPDX-License-Identifier: GPL-2.0-only

package main

import (
	"context"
	"errors"
	"fmt"
	"log"
	"os"
	"path/filepath"
	"runtime"
	"slices"
	"strings"
	"sync"

	yui "github.com/archeopternix/goyui"
	"github.com/archeopternix/pcd_decode_go"
	"github.com/archeopternix/pcdgopng/internal/convert"
	"github.com/archeopternix/pcdgopng/photoeditor"
	"github.com/gogpu/gogpu"
	"github.com/gogpu/ui/core/datatable"
	"github.com/gogpu/ui/core/dialog"
	"github.com/gogpu/ui/core/popover"
	"github.com/gogpu/ui/core/scrollview"
	"github.com/gogpu/ui/primitives"
	"github.com/gogpu/ui/widget"
)

func main() {
	if err := run(); err != nil {
		log.Fatal(err)
	}
}

func run() error {
	window := newDesktopWindow()
	ctx, cancel := context.WithCancel(context.Background())
	var work sync.WaitGroup
	defer func() {
		cancel()
		work.Wait()
	}()

	destination := yui.NewValue("")
	status, selectionStatus := yui.NewValue(""), yui.NewValue("")
	selectionScroll := yui.NewValue(float32(0))
	progress, ready := yui.NewValue(0.0), yui.NewValue(true)
	count, selected := yui.NewValue(0), yui.NewValue(-1)
	var rows []queueRow
	rowByPath := make(map[string]int)
	var destinationChosen bool
	updateDestination := func() {
		if destinationChosen {
			return
		}
		path := ""
		if len(rows) > 0 {
			path = filepath.Dir(rows[0].source)
		}
		destination.Set(path)
	}

	var cancelWork context.CancelFunc
	var exiting, confirming bool
	workAsync := func(workFn func(context.Context) func()) {
		workCtx, stop := context.WithCancel(ctx)
		cancelWork = stop
		ready.Set(false)
		work.Go(func() {
			finish := workFn(workCtx)
			stop()
			window.post(ctx, func() {
				finish()
				cancelWork = nil
				if exiting {
					window.host.Close()
				} else {
					ready.Set(true)
				}
			})
		})
	}

	addPath := func(path string) {
		if !ready.Get() {
			return
		}
		status.Set("Scanning for PCD images…")
		workAsync(func(workCtx context.Context) func() {
			found, walkErrors, err := convert.Discover(workCtx, path, "")
			return func() {
				if err != nil {
					status.Set(err.Error())
					return
				}
				added := 0
				for _, file := range found.Files {
					key := pathKey(file)
					if _, exists := rowByPath[key]; exists {
						continue
					}
					rowByPath[key] = len(rows)
					rows = append(rows, queueRow{source: file, root: found.Root, status: "-"})
					added++
				}
				if added > 0 {
					count.Set(len(rows))
					progress.Set(0)
					updateDestination()
				}
				message := fmt.Sprintf("Added %d images", added)
				if len(found.Files) == 0 {
					message = "No convertible PCD images found"
				} else if added == 0 {
					message = "These images are already queued"
				}
				if len(walkErrors) > 0 {
					message = fmt.Sprintf("%s | %d unreadable paths | %v", message, len(walkErrors), walkErrors[0])
				}
				status.Set(message)
			}
		})
	}

	setOutput := func(path string) {
		info, err := os.Stat(path)
		switch {
		case err != nil:
			status.Set(fmt.Sprintf("Inspect destination: %v", err))
		case !info.IsDir():
			status.Set("Choose a destination directory.")
		default:
			destinationChosen = true
			destination.Set(path)
		}
	}

	resolution, depth, workers, compression := yui.NewValue(0), yui.NewValue(0), yui.NewValue(1), yui.NewValue(0)
	metadata, strict, overwrite := yui.NewValue(false), yui.NewValue(false), yui.NewValue(false)
	resolutions := [...]pcd.Resolution{pcd.Auto, pcd.Base16, pcd.Base4, pcd.Base, pcd.FourBase, pcd.SixteenBase, pcd.SixtyFourBase}
	compressions := []string{"default", "fast", "best", "none"}
	conversionOptions := func() convert.Options {
		output := strings.TrimSpace(destination.Get())
		if output == "" {
			destinationChosen = false
			updateDestination()
			output = destination.Get()
		}
		return convert.Options{
			Destination: output, Resolution: resolutions[resolution.Get()], Depth: [...]pcd.BitDepth{pcd.Depth16, pcd.Depth8}[depth.Get()],
			Workers: workers.Get() + 1, Compression: compressions[compression.Get()],
			Metadata: metadata.Get(), Strict: strict.Get(), Overwrite: overwrite.Get(),
		}
	}
	var config *popover.Popover
	var configButton widget.Widget
	uiCtx := window.ui.Window().Context()
	settings := yui.Column().Padding(12).Gap(8).Children(
		yui.Grid(2).Gap(8).Children(
			choice("Resolution", []string{"Maximum available", "Base/16", "Base/4", "Base", "4Base", "16Base", "64Base"}, resolution),
			choice("Depth", []string{"16 bit", "8 bit"}, depth),
			choice("Workers", []string{"1", "2", "3", "4"}, workers),
			choice("Compression", compressions, compression),
		),
		yui.Checkbox("JSON metadata sidecar", metadata),
		yui.Checkbox("Overwrite existing files", overwrite),
		yui.Checkbox("Strict resolution", strict),
		yui.Row().Children(yui.Button("Done").OnClick(func() { config.Hide(uiCtx) })),
	)
	openConfig := func() {
		if config == nil {
			body, err := nativeWidget(settings)
			if err != nil {
				status.Set(err.Error())
				return
			}
			config = popover.NewPopover(popover.TriggerWidget(configButton), popover.Content(body),
				popover.ContentSize(400, 310), popover.PlacementOpt(popover.BottomEnd))
		}
		config.Toggle(uiCtx)
	}

	drops := &dropTarget{
		scale: window.host.ScaleFactor, enabled: func() bool { return ready.Get() && !window.ui.Window().HasOverlays() },
		add: addPath, setOutput: setOutput,
	}
	showSelection := func(row int) {
		message := ""
		if row >= 0 && row < len(rows) {
			entry := rows[row]
			message = entry.source
			if entry.detail != "" {
				message += " | " + strings.ReplaceAll(entry.detail, "\n", " | ")
			}
		}
		if message != selectionStatus.Get() {
			selectionScroll.Set(0)
			selectionStatus.Set(message)
		}
	}
	table := yui.DataTable("Files to convert", []yui.TableColumn{
		{ID: "status", Title: "Status", Width: 96},
		{ID: "file", Title: "File", Width: 520},
	}, count, selected, func(row int, column string) string {
		if row < 0 || row >= len(rows) {
			return ""
		}
		if column == "status" {
			return rows[row].status
		}
		return filepath.Base(rows[row].source)
	}, nil, nil)
	var openEditor func(int)
	queue := yui.WrapNative(table, func(w widget.Widget) widget.Widget {
		w = &activatingTable{Widget: w.(*datatable.Widget), selected: selected, activate: openEditor}
		drops.queue = w
		return w
	})
	redrawTable := func() {
		if table, ok := drops.queue.(interface{ SetNeedsRedraw(bool) }); ok {
			table.SetNeedsRedraw(true)
		}
	}
	deleteSelected := func() {
		index := selected.Get()
		if !ready.Get() || index < 0 || index >= len(rows) {
			return
		}
		removed := rows[index].source
		selected.Set(-1)
		delete(rowByPath, pathKey(removed))
		rows = slices.Delete(rows, index, index+1)
		for i := index; i < len(rows); i++ {
			rowByPath[pathKey(rows[i].source)] = i
		}
		count.Set(len(rows))
		updateDestination()
		progress.Set(0)
		status.Set("Removed " + filepath.Base(removed))
	}
	deleteButton := yui.NewRegion(yui.Button("Delete").EnabledWhen(ready).OnClick(deleteSelected))
	deleteButton.SetVisible(false)
	unsubscribeSelected := selected.SubscribeForever(func(row int) {
		deleteButton.SetVisible(row >= 0 && row < len(rows))
		showSelection(row)
	})
	defer unsubscribeSelected()

	updateRow := func(path, state, message string) {
		index := rowByPath[pathKey(path)]
		rows[index].status, rows[index].detail = state, message
		redrawTable()
		if index == selected.Get() {
			showSelection(index)
		}
	}

	var editor *photoeditor.PhotoEditor
	openEditor = func(index int) {
		if !ready.Get() || index < 0 || index >= len(rows) {
			return
		}
		row := rows[index]
		opts := conversionOptions()
		closeEditor := func() {
			editor = nil
			window.ui.SetRoot(window.root)
			ready.Set(true)
		}
		next := photoeditor.New(ctx, photoeditor.Options{
			Name: filepath.Base(row.source),
			Load: func(workCtx context.Context, full bool) (photoeditor.Source, error) {
				return loadEditorSource(workCtx, row, opts, full)
			},
			Post:       func(update func()) { window.post(ctx, update) },
			OnCancel:   closeEditor,
			LoadPreset: func() (string, []byte, error) { return window.loadPreset(ctx, filepath.Dir(row.source)) },
			SavePreset: func(data []byte) (string, error) { return window.savePreset(ctx, filepath.Dir(row.source), data) },
			OnSaved: func(message string) {
				closeEditor()
				updateRow(row.source, "ok", message)
				status.Set("Saved edited PNG")
			},
		})
		root, err := nativeWidget(next.Component())
		if err != nil {
			status.Set(err.Error())
			return
		}
		editor = next
		ready.Set(false)
		if config != nil {
			config.Hide(uiCtx)
		}
		window.ui.SetRoot(root)
		editor.Open()
	}

	start := func(first, end int) {
		if !ready.Get() || first < 0 || end > len(rows) || first >= end {
			return
		}
		opts := conversionOptions()
		var input []convert.Discovery
		for i := first; i < end; i++ {
			row := &rows[i]
			row.status, row.detail = "-", ""
			if len(input) == 0 || input[len(input)-1].Root != row.root {
				input = append(input, convert.Discovery{Root: row.root})
			}
			last := &input[len(input)-1]
			last.Files = append(last.Files, row.source)
		}
		redrawTable()
		showSelection(selected.Get())
		progress.Set(0)
		status.Set("Planning output paths…")
		total := end - first
		workAsync(func(workCtx context.Context) func() {
			summary, err := runConversion(workCtx, input, opts, func(item convert.PlanItem) {
				window.post(ctx, func() { updateRow(item.Source, "running", "") })
			}, func(result convert.ItemResult, counts convert.Summary) {
				state, message := rowResult(result)
				window.post(ctx, func() {
					updateRow(result.Item.Source, state, message)
					progress.Set(float64(total-counts.NotStarted) / float64(total))
				})
			}, func(message string) {
				window.post(ctx, func() { status.Set(message) })
			})
			return func() {
				switch {
				case errors.Is(err, context.Canceled):
					status.Set("Conversion cancelled.")
				case err != nil:
					status.Set(err.Error())
				default:
					status.Set(summary)
				}
			}
		})
	}

	convertQueue := func() {
		if !ready.Get() {
			return
		}
		if len(rows) == 0 {
			status.Set("Add at least one PCD image.")
			return
		}
		index := selected.Get()
		if index < 0 || index >= len(rows) {
			start(0, len(rows))
			return
		}
		dialog.New(dialog.Title("Which files should be converted?"),
			dialog.Content(primitives.Text("Convert the selected file or all files in the queue.")),
			dialog.MaxWidth(560),
			dialog.Actions(
				dialog.Action{Label: "Convert selected file", OnClick: func() { start(index, index+1) }},
				dialog.Action{Label: "Convert all files", OnClick: func() { start(0, len(rows)) }},
				dialog.Action{Label: "Cancel", Default: true},
			)).Show(uiCtx)
	}

	pick := func(options gogpu.FileDialogOptions, apply func(string)) {
		paths, err := window.host.ShowOpenFileDialog(options)
		if err != nil {
			status.Set(fmt.Sprintf("Open picker: %v", err))
		} else if len(paths) > 0 {
			apply(paths[0])
		}
	}
	addFile := func() {
		pick(gogpu.FileDialogOptions{Title: "Add file",
			Filters: []gogpu.FileTypeFilter{{Name: "Photo CD images", Extensions: []string{"*.pcd"}}}}, addPath)
	}
	disabled := func() bool { return !ready.Get() }
	destinationField := yui.TextField("Destination directory").HideLabel().Bind(destination).DisabledWhen(disabled).
		OnChange(func(path string) { destinationChosen = strings.TrimSpace(path) != "" })

	closeGuard := func() bool {
		if editor != nil && editor.Saving() {
			editor.Cancel()
			return false
		}
		if cancelWork == nil {
			return true
		}
		if !confirming && !exiting {
			confirming = true
			dialog.New(dialog.Title("Cancel current work?"),
				dialog.Content(primitives.Text("The window will close after cancellation and cleanup.")),
				dialog.OnClose(func() { confirming = false }),
				dialog.Actions(
					dialog.Action{Label: "Keep working", Default: true},
					dialog.Action{Label: "Cancel and exit", OnClick: func() {
						exiting = true
						if cancelWork == nil {
							window.host.Close()
						} else {
							cancelWork()
						}
					}})).Show(uiCtx)
		}
		return false
	}

	destinationRow := yui.Column().Gap(4).Children(yui.Text("Destination directory"),
		yui.Flex(8, false, yui.Center,
			yui.FlexItem{Grow: 1, Content: destinationField},
			yui.FlexItem{Content: yui.Button("Choose Destination").EnabledWhen(ready).OnClick(func() {
				pick(gogpu.FileDialogOptions{Title: "Choose Destination", Directory: true, InitialDirectory: destination.Get()}, setOutput)
			})},
		))
	selectionLine := yui.Box(yui.BoxStyle{Height: 27, Align: yui.Stretch}, yui.WrapNative(
		yui.Column().Children(yui.TextFunc(selectionStatus.Get, yui.Observe(selectionStatus))), func(text widget.Widget) widget.Widget {
			return scrollview.New(text, scrollview.DirectionOpt(scrollview.Horizontal), scrollview.ScrollXSignal(selectionScroll))
		}))
	content := yui.Column().Padding(16).Gap(10).Children(
		yui.Row().Gap(8).Align(yui.Center).Children(
			yui.Expanded(yui.Text("Drop PCD files, folders, or a mounted Photo CD.")),
			deleteButton,
			yui.Button("Add file").EnabledWhen(ready).OnClick(addFile),
			yui.WrapNative(yui.Button("Config").EnabledWhen(ready).OnClick(openConfig), func(w widget.Widget) widget.Widget {
				configButton = w
				return w
			}),
		),
		yui.Expanded(queue),
		yui.ProgressBar(progress),
		yui.WrapNative(destinationRow, func(w widget.Widget) widget.Widget {
			drops.destination = w
			return w
		}),
		yui.Row().Gap(8).Children(
			yui.Button("Convert").Primary().EnabledWhen(ready).OnClick(convertQueue),
			yui.Expanded(yui.Text("")),
			yui.Button("Exit").OnClick(func() {
				if closeGuard() {
					window.host.Close()
				}
			}),
		),
		yui.Column().Gap(4).Children(yui.StatusBar(status), selectionLine),
	)
	return window.run(content, closeGuard, drops)
}

func choice(label string, items []string, selected yui.Value[int]) yui.Component {
	return yui.Column().Gap(4).Children(yui.Text(label), yui.DropdownWith(label, label, items, selected, nil))
}

func pathKey(path string) string {
	if runtime.GOOS == "windows" {
		return strings.ToLower(path)
	}
	return path
}
