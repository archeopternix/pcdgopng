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
	"strings"
	"sync"

	yui "github.com/archeopternix/goyui"
	"github.com/archeopternix/pcd_decode_go"
	"github.com/archeopternix/pcdgopng/internal/convert"
	"github.com/gogpu/gogpu"
	"github.com/gogpu/ui/core/dialog"
	"github.com/gogpu/ui/core/popover"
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

	source, destination := yui.NewValue(""), yui.NewValue("")
	status, detail := yui.NewValue(""), yui.NewValue("")
	progress, ready := yui.NewValue(0.0), yui.NewValue(true)
	count, selected := yui.NewValue(0), yui.NewValue(-1)
	var rows []queueRow
	var discoveries []convert.Discovery
	rowByPath := make(map[string]int)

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
				files := found.Files[:0]
				for _, file := range found.Files {
					key := pathKey(file)
					if _, exists := rowByPath[key]; exists {
						continue
					}
					rowByPath[key] = len(rows)
					rows = append(rows, queueRow{source: file, status: "-"})
					files = append(files, file)
				}
				if len(files) > 0 {
					found.Files = files
					discoveries = append(discoveries, found)
					count.Set(len(rows))
					progress.Set(0)
					if strings.TrimSpace(destination.Get()) == "" {
						destination.Set(filepath.Dir(rows[0].source))
					}
				}
				message := fmt.Sprintf("Added %d images", len(files))
				if len(found.Files) == 0 {
					message = "No convertible PCD images found"
				} else if len(files) == 0 {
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
			destination.Set(path)
		}
	}

	resolution, depth, workers, compression := yui.NewValue(0), yui.NewValue(0), yui.NewValue(1), yui.NewValue(0)
	metadata, strict, overwrite := yui.NewValue(false), yui.NewValue(false), yui.NewValue(false)
	resolutions := [...]pcd.Resolution{pcd.Auto, pcd.Base16, pcd.Base4, pcd.Base, pcd.FourBase, pcd.SixteenBase, pcd.SixtyFourBase}
	compressions := []string{"default", "fast", "best", "none"}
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
	showDetail := func(row int) {
		if row < 0 || row >= len(rows) {
			detail.Set("")
			return
		}
		entry := rows[row]
		message := entry.detail
		if message == "" {
			message = entry.source
		}
		detail.Set(message)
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
	}, showDetail, nil)
	queue := yui.WrapNative(table, func(w widget.Widget) widget.Widget {
		drops.queue = w
		return w
	})
	redrawTable := func() {
		if table, ok := drops.queue.(interface{ SetNeedsRedraw(bool) }); ok {
			table.SetNeedsRedraw(true)
		}
	}
	updateRow := func(path, state, message string) {
		index := rowByPath[pathKey(path)]
		rows[index].status, rows[index].detail = state, message
		redrawTable()
		if index == selected.Get() {
			showDetail(index)
		}
	}

	start := func() {
		if !ready.Get() {
			return
		}
		if len(rows) == 0 {
			status.Set("Add at least one PCD image.")
			return
		}
		output := strings.TrimSpace(destination.Get())
		if output == "" {
			output = filepath.Dir(rows[0].source)
			destination.Set(output)
		}
		opts := convert.Options{
			Destination: output, Resolution: resolutions[resolution.Get()], Depth: [...]pcd.BitDepth{pcd.Depth16, pcd.Depth8}[depth.Get()],
			Workers: workers.Get() + 1, Compression: compressions[compression.Get()],
			Metadata: metadata.Get(), Strict: strict.Get(), Overwrite: overwrite.Get(),
		}
		for index := range rows {
			rows[index].status, rows[index].detail = "-", ""
		}
		redrawTable()
		showDetail(selected.Get())
		progress.Set(0)
		status.Set("Planning output paths…")
		total := len(rows)
		input := discoveries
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

	nativePickers := runtime.GOOS == "windows" || runtime.GOOS == "darwin"
	pick := func(options gogpu.FileDialogOptions, apply func(string)) {
		paths, err := window.host.ShowOpenFileDialog(options)
		if err != nil {
			status.Set(fmt.Sprintf("Open picker: %v", err))
		} else if len(paths) > 0 {
			apply(paths[0])
		}
	}
	submit := func(path string) {
		if path = strings.TrimSpace(path); path != "" && ready.Get() {
			source.Set("")
			addPath(path)
		}
	}
	addFile := func() {
		if path := strings.TrimSpace(source.Get()); path != "" {
			submit(path)
		} else if nativePickers {
			pick(gogpu.FileDialogOptions{Title: "Add file",
				Filters: []gogpu.FileTypeFilter{{Name: "Photo CD images", Extensions: []string{"*.pcd"}}}}, addPath)
		} else {
			status.Set("Enter the path to a PCD image or folder.")
		}
	}
	disabled := func() bool { return !ready.Get() }
	sourceControls := yui.Flex(8, false, yui.Center,
		yui.FlexItem{Grow: 1, Content: yui.TextField("Source path").HideLabel().Bind(source).OnSubmit(submit).DisabledWhen(disabled)},
		yui.FlexItem{Content: yui.Button("Add file").EnabledWhen(ready).OnClick(addFile)},
	)
	destinationField := yui.TextField("Destination directory").HideLabel().Bind(destination).DisabledWhen(disabled)
	destinationControls := []yui.FlexItem{{Grow: 1, Content: destinationField}}
	if nativePickers {
		destinationControls = append(destinationControls, yui.FlexItem{Content: yui.Button("Choose Destination").EnabledWhen(ready).OnClick(func() {
			pick(gogpu.FileDialogOptions{Title: "Choose Destination", Directory: true, InitialDirectory: destination.Get()}, setOutput)
		})})
	}

	closeGuard := func() bool {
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
		yui.Flex(8, false, yui.Center, destinationControls...))
	content := yui.Column().Padding(16).Gap(10).Children(
		yui.Column().Gap(4).Children(yui.Text("Source path"), sourceControls),
		yui.WrapNative(destinationRow, func(w widget.Widget) widget.Widget {
			drops.destination = w
			return w
		}),
		yui.Row().Gap(8).Align(yui.Center).Children(
			yui.Expanded(yui.Text("Drop a PCD file, folder, or mounted Photo CD onto the list.")),
			yui.WrapNative(yui.Button("Config").EnabledWhen(ready).OnClick(openConfig), func(w widget.Widget) widget.Widget {
				configButton = w
				return w
			}),
		),
		yui.Expanded(queue),
		yui.BoundLabel(detail),
		yui.ProgressBar(progress),
		yui.StatusBar(status),
		yui.Row().Gap(8).Children(
			yui.Button("Convert").Primary().EnabledWhen(ready).OnClick(start),
			yui.Button("Exit").OnClick(func() {
				if closeGuard() {
					window.host.Close()
				}
			}),
		),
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
