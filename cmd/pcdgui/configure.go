// SPDX-License-Identifier: GPL-2.0-only

package main

import (
	"context"
	"encoding/json"
	"fmt"
	"log"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"time"

	yui "github.com/archeopternix/goyui"
	"github.com/archeopternix/pcd_decode_go"
	"github.com/archeopternix/pcdgopng/internal/convert"
	"github.com/gogpu/gogpu"
	"github.com/gogpu/ui/geometry"
	"github.com/gogpu/ui/widget"
)

type settings struct {
	path                                    string
	resolution, depth, workers, compression yui.Value[int]
	metadata, overwrite, strict             yui.Value[bool]
	hint                                    yui.Value[string]
}

func compressions() []string { return []string{"default", "none", "fast", "best"} }
func workerCounts() []int    { return []int{1, 2, 4, 8} }

func loadSettings(dir string) settings {
	opts := convert.DefaultOptions()
	path := ""
	if dir != "" {
		path = filepath.Join(dir, "settings.json")
		data, err := os.ReadFile(path)
		var saved convert.Options
		if err == nil && json.Unmarshal(data, &saved) == nil && saved.Validate() == nil && slices.Contains(workerCounts(), saved.Workers) {
			opts = saved
		}
	}
	return settings{path: path, resolution: yui.NewValue(int(opts.Resolution)), depth: yui.NewValue(slices.Index([]pcd.BitDepth{pcd.Depth16, pcd.Depth8}, opts.Depth)),
		workers: yui.NewValue(slices.Index(workerCounts(), opts.Workers)), compression: yui.NewValue(slices.Index(compressions(), opts.Compression)),
		metadata: yui.NewValue(opts.Metadata), overwrite: yui.NewValue(opts.Overwrite), strict: yui.NewValue(opts.Strict), hint: yui.NewValue("")}
}

func (a *wizard) options() convert.Options {
	s := a.settings
	return convert.Options{Destination: strings.TrimSpace(a.destination.Get()), Resolution: pcd.Resolution(s.resolution.Get()),
		Depth: []pcd.BitDepth{pcd.Depth16, pcd.Depth8}[s.depth.Get()], Workers: workerCounts()[s.workers.Get()], Compression: compressions()[s.compression.Get()],
		Metadata: s.metadata.Get(), Overwrite: s.overwrite.Get(), Strict: s.strict.Get()}
}

func (s settings) save(opts convert.Options) {
	if s.path == "" {
		return
	}
	opts.Destination = ""
	data, err := json.Marshal(opts)
	if err == nil {
		err = os.WriteFile(s.path, data, 0600)
	}
	if err != nil {
		log.Print(err)
	}
}

func (a *wizard) configurePage() yui.Component {
	s := a.settings
	type target interface{ ScreenBounds() geometry.Rect }
	hints := make(map[target]string)
	help := func(c yui.Component, text string) yui.Component {
		return yui.WrapNative(c, func(w widget.Widget) widget.Widget {
			hints[w.(target)] = text
			return w
		})
	}
	a.window.events.hover = func(pt geometry.Point) {
		message := ""
		if !a.window.ui.Window().HasOverlays() {
			for w, tip := range hints {
				if w.ScreenBounds().Contains(pt) {
					message = tip
					break
				}
			}
		}
		a.helpText.Set(message)
	}
	choice := func(label string, items []string, value yui.Value[int], tip string) yui.Component {
		return yui.Column().Gap(4).Children(help(yui.Text(label), tip), yui.DropdownWith(label, tip, items, value, nil))
	}
	checkOption := func(label string, checked yui.Value[bool], tip string) yui.Component {
		return yui.Row().Gap(8).Align(yui.Center).Children(yui.Box(yui.BoxStyle{Width: 215}, yui.Checkbox(label, checked)),
			help(yui.Box(yui.BoxStyle{PaddingX: 6, PaddingY: 4}, yui.Text("(?)").Muted()), tip))
	}
	a.checkDestination()
	field := yui.TextField("Destination").HideLabel().Bind(a.destination).OnChange(func(path string) {
		a.chosen = true
		a.checkDestination()
	}).OnSubmit(func(string) { a.start() })
	choose := func() {
		a.pick(gogpu.FileDialogOptions{Title: "Choose Destination", Directory: true, InitialDirectory: a.destination.Get()}, func(paths []string) { a.choose(paths[0]) })
	}
	destination := yui.WrapNative(yui.Flex(8, false, yui.Center,
		yui.FlexItem{Grow: 1, Content: field}, yui.FlexItem{Content: yui.Button("Choose…").OnClick(choose)}), func(w widget.Widget) widget.Widget { a.drops.destination = w; return w })
	resolutions := []string{"Maximum available", "Base/16", "Base/4", "Base (768 × 512)", "4Base", "16Base", "64Base"}
	summary := yui.TextFunc(func() string {
		opts := a.options()
		return fmt.Sprintf("%s → %s · %d bit · %s · %d workers", fileCount(len(a.rows)), opts.Destination, opts.Depth, resolutions[opts.Resolution], opts.Workers)
	}, yui.Observe(a.destination), yui.Observe(s.depth), yui.Observe(s.resolution), yui.Observe(s.workers)).MiddleEllipsis()
	grid := yui.Grid(2).Gap(8).Children(
		choice("Resolution", resolutions, s.resolution, "Select the native Photo CD image level."),
		choice("Depth", []string{"16 bit", "8 bit"}, s.depth, "Bits per color channel in the PNG."),
		choice("Workers", []string{"1", "2", "4", "8"}, s.workers, "Maximum number of files converted at once."),
		choice("Compression", compressions(), s.compression, "Higher compression trades time for smaller files."))
	return yui.ScrollContent(yui.Column().Gap(20).Children(
		section("Destination", destination, yui.TextFunc(s.hint.Get, yui.Observe(s.hint)).Muted().Size(12)),
		section("Settings", grid, checkOption("JSON metadata sidecar", s.metadata, "Write a JSON file beside each PNG."),
			checkOption("Overwrite existing files", s.overwrite, "Replace existing outputs instead of skipping them."),
			checkOption("Strict resolution", s.strict, "Fail the file if the requested resolution is not available.")),
		summary), false, nil)
}

func (a *wizard) choose(path string) {
	a.chosen = true
	a.destination.Set(path)
	a.checkDestination()
}

// Delay filesystem access while typing and discard stale checks after navigation.
func (a *wizard) checkDestination() {
	if a.cancelCheck != nil {
		a.cancelCheck()
	}
	ctx, cancel := context.WithCancel(a.ctx)
	a.cancelCheck = cancel
	path := strings.TrimSpace(a.destination.Get())
	a.canAdvance.Set(false)
	a.status.Set("Checking destination…")
	a.settings.hint.Set("Defaults to the source folder.")
	a.work.Go(func() {
		select {
		case <-ctx.Done():
			return
		case <-time.After(200 * time.Millisecond):
		}
		_, err := convert.WritableDestination(path)
		a.window.post(ctx, func() {
			if ctx.Err() != nil {
				return
			}
			if err != nil {
				a.settings.hint.Set("Choose an existing folder with write access.")
				a.status.Set("Destination not writable. Choose another folder.")
				return
			}
			a.status.Set("Destination: " + path + " · Settings apply to all files.")
			a.canAdvance.Set(true)
		})
	})
}
