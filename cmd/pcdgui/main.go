// SPDX-License-Identifier: GPL-2.0-only

package main

import (
	"context"
	"errors"
	"log"
	"runtime"
	"strings"

	yui "github.com/archeopternix/goyui"
	"github.com/archeopternix/pcd_decode_go"
	"github.com/archeopternix/pcdgopng/internal/convert"
)

func main() {
	if err := run(); err != nil {
		log.Fatal(err)
	}
}

func run() error {
	app := yui.New()
	job := yui.NewJob(app)
	ctx, cancel := context.WithCancel(context.Background())
	var currentLog *runLog
	defer func() {
		cancel()
		job.Wait()
		currentLog.closeReader()
	}()

	source, destination := yui.NewValue(""), yui.NewValue("")
	resolution, depth, workers, compression := yui.NewValue(0), yui.NewValue(0), yui.NewValue(1), yui.NewValue(0)
	metadata, strict, overwrite := yui.NewValue(false), yui.NewValue(false), yui.NewValue(false)
	status, logStatus := yui.NewValue(""), yui.NewValue("")
	logView := yui.NewRegion(nil)
	failurePreview := yui.NewValue("")
	progress := yui.NewRegion(nil)
	resolutions := [...]pcd.Resolution{pcd.Auto, pcd.Base16, pcd.Base4, pcd.Base, pcd.FourBase, pcd.SixteenBase, pcd.SixtyFourBase}
	compressions := []string{"default", "fast", "best", "none"}

	start := func(mode yui.JobMode) error {
		if !job.Ready().Get() {
			return errors.New("a run is already active")
		}
		input, output := source.Get(), destination.Get()
		if strings.TrimSpace(input) == "" || strings.TrimSpace(output) == "" {
			return errors.New("enter a source path and destination directory")
		}
		r, d, w, c := resolution.Get(), depth.Get(), workers.Get(), compression.Get()
		if r < 0 || r >= len(resolutions) || d < 0 || d > 1 || w < 0 || w > 3 || c < 0 || c >= len(compressions) {
			return errors.New("choose valid conversion settings")
		}
		opts := convert.Options{
			Destination: output, Resolution: resolutions[r], Depth: [...]pcd.BitDepth{pcd.Depth16, pcd.Depth8}[d],
			Workers: w + 1, Compression: compressions[c],
			Metadata: metadata.Get(), Strict: strict.Get(), Overwrite: overwrite.Get(),
		}
		if err := logView.Replace(nil); err != nil {
			return err
		}
		currentLog.closeReader()
		logStatus.Set("")
		failurePreview.Set("")
		status.Set("Checking destination…")
		scanning := false
		setScanning := func(active bool) {
			if active == scanning {
				return
			}
			scanning = active
			var content yui.Component = yui.JobProgress(job)
			if active {
				content = yui.Indicator(24, job.Progress(), true)
			}
			app.ShowError("Update progress", progress.Replace(content))
		}
		entry := &runLog{}
		currentLog = entry
		display := runDisplay{
			status: status, logStatus: logStatus, failurePreview: failurePreview,
			setScanning: setScanning,
			post:        func(update func()) { _ = app.Post(ctx, update) },
			mountLog: func() {
				if err := logView.Replace(yui.LogViewer(app, entry.reader)); err != nil {
					app.ShowError("Open log viewer", err)
				}
			},
		}
		err := job.Start(ctx, mode, func(workCtx context.Context, task *yui.JobRun) error {
			return runConversion(workCtx, ctx, task, input, opts, entry, display)
		})
		if err == nil {
			setScanning(true)
		}
		return err
	}

	file := yui.FilePicker(app, "Choose file", source, ".pcd")
	folder := yui.DirectoryPicker(app, "Choose folder", source)
	output := yui.DirectoryPicker(app, "Choose destination", destination)
	nativePickers := runtime.GOOS == "windows" || runtime.GOOS == "darwin"
	disabled := func() bool { return !job.Ready().Get() }
	sourceControls := []yui.Component{
		yui.Expanded(yui.TextField("Source file or folder").Bind(source).DisabledWhen(disabled)),
	}
	destinationControls := []yui.Component{
		yui.Expanded(yui.TextField("Destination directory").Bind(destination).DisabledWhen(disabled)),
	}
	if nativePickers {
		sourceControls = append(sourceControls,
			file.Button().EnabledWhenReadonly(job.Ready()),
			folder.Button().EnabledWhenReadonly(job.Ready()),
		)
		destinationControls = append(destinationControls, output.Button().EnabledWhenReadonly(job.Ready()))
	}
	if runtime.GOOS == "windows" {
		unregister := file.AcceptWindowDrops(job.Ready().Get)
		defer unregister()
	}
	settings := yui.Column().Gap(8).Children(
		yui.Flex(8, true, yui.Stretch,
			choice("Resolution", []string{"Maximum available", "Base/16", "Base/4", "Base", "4Base", "16Base", "64Base"}, resolution),
			choice("Depth", []string{"16 bit", "8 bit"}, depth),
			choice("Workers", []string{"1", "2", "3", "4"}, workers),
			choice("Compression", compressions, compression),
		),
		yui.Flex(12, true, yui.Center,
			yui.FlexItem{Content: yui.Checkbox("JSON metadata sidecar", metadata)},
			yui.FlexItem{Content: yui.Checkbox("Overwrite existing files", overwrite)},
			yui.FlexItem{Content: yui.Checkbox("Strict resolution", strict)},
		),
	)
	options := yui.NewRegion(settings)
	unsubscribe := job.Ready().SubscribeForever(func(ready bool) {
		if !ready {
			_ = options.Replace(nil)
			return
		}
		app.ShowError("Restore settings", options.Replace(settings))
	})
	defer unsubscribe()

	confirming := false
	closeGuard := func() bool {
		if job.CanClose() {
			return true
		}
		if job.Active().Get() && !confirming {
			confirming = true
			err := app.Confirm("Cancel current run?", "The window stays open until cancellation and cleanup finish.", func(yes bool) {
				confirming = false
				if yes {
					job.Cancel()
				}
			})
			if err != nil {
				confirming = false
				app.ShowError("Confirm cancellation", err)
			}
		}
		return false
	}

	view := yui.Window("PCD to PNG Converter").Size(820, 560).OnClose(closeGuard).Children(
		yui.Scroll().Padding(16).Gap(12).Children(
			yui.Row().Gap(8).Align(yui.End).Children(sourceControls...),
			yui.Row().Gap(8).Align(yui.End).Children(destinationControls...),
			options,
			yui.Row().Gap(8).Children(
				yui.Button("Convert to PNG").Primary().EnabledWhenReadonly(job.Ready()).OnClick(func() {
					app.ShowError("Start conversion", start(yui.Execute))
				}),
				yui.Button("Dry run").EnabledWhenReadonly(job.Ready()).OnClick(func() {
					app.ShowError("Start dry run", start(yui.Simulate))
				}),
				yui.Button("Cancel").EnabledWhenReadonly(job.Active()).OnClick(job.Cancel),
			),
			progress,
			yui.StatusBar(status),
			yui.BoundLabel(logStatus),
			yui.BoundLabel(failurePreview),
			logView,
		),
	)
	return app.RunWindow(view)
}

func choice(label string, items []string, selected yui.Value[int]) yui.FlexItem {
	return yui.FlexItem{Grow: 1, Content: yui.Box(yui.BoxStyle{Width: 150, Gap: 4, Align: yui.Stretch},
		yui.Text(label), yui.DropdownWith(label, label, items, selected, nil),
	)}
}
