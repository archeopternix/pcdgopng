// SPDX-License-Identifier: GPL-2.0-only

package main

import (
	"context"
	"errors"
	"io"
	"log"
	"os"
	"path/filepath"
	"sync"

	yui "github.com/archeopternix/goyui"
	"github.com/gogpu/gogpu"
	"github.com/gogpu/ui/core/dialog"
	"github.com/gogpu/ui/primitives"
	"github.com/gogpu/ui/theme/material3"
)

func main() {
	if err := run(); err != nil {
		log.Fatal(err)
	}
}

type stage int

const (
	addFiles stage = iota
	configure
	progress
)

type wizard struct {
	ctx                      context.Context
	work                     sync.WaitGroup
	window                   *desktopWindow
	drops                    dropTarget
	stage                    stage
	rows                     []queueRow
	settings                 settings
	destination              yui.Value[string]
	chosen                   bool
	status, detail, helpText yui.Value[string]
	selected, count          yui.Value[int]
	ready, canAdvance        yui.Value[bool]
	primary                  func()
	batchView
	cancelWork, cancelCheck       context.CancelFunc
	exiting, confirming, stopping bool
}

func run() error {
	ctx, cancel := context.WithCancel(context.Background())
	window := newDesktopWindow()
	dir, err := os.UserConfigDir()
	if err == nil {
		dir = filepath.Join(dir, "pcdgopng")
		err = os.MkdirAll(dir, 0700)
	}
	if err == nil {
		if file, e := os.OpenFile(filepath.Join(dir, "pcdgui.log"), os.O_CREATE|os.O_APPEND|os.O_WRONLY, 0600); e == nil {
			defer file.Close()
			log.SetOutput(io.MultiWriter(os.Stderr, file))
			defer log.SetOutput(os.Stderr)
		}
	} else {
		dir = ""
	}
	a := &wizard{ctx: ctx, window: window, settings: loadSettings(dir),
		helpText: yui.NewValue(""), destination: yui.NewValue(""), status: yui.NewValue(""), detail: yui.NewValue(""),
		selected: yui.NewValue(-1), count: yui.NewValue(0), ready: yui.NewValue(true), canAdvance: yui.NewValue(false)}
	defer func() { cancel(); a.work.Wait() }()
	a.drops = dropTarget{scale: window.host.ScaleFactor, enabled: func() bool { return a.ready.Get() && !window.ui.Window().HasOverlays() },
		add: func(paths []string) { a.add(paths, "Dropped") }, setOutput: a.choose}
	defer a.selected.SubscribeForever(a.showDetail)()
	window.events.handle = a.key
	a.show(addFiles)
	if window.root == nil {
		return errors.New(a.status.Get())
	}
	return window.run(a.closeGuard, &a.drops)
}

func (a *wizard) show(next stage) {
	if a.cancelCheck != nil {
		a.cancelCheck()
		a.cancelCheck = nil
	}
	a.stage = next
	a.selected.Set(-1)
	a.detail.Set("")
	a.drops.queue = nil
	a.drops.destination = nil
	a.drops.highlight = nil
	a.window.events.hover = nil
	a.helpText.Set("")
	a.canAdvance.Set(false)
	var body, left, right yui.Component
	switch next {
	case addFiles:
		body = a.filesPage()
		a.primary = func() { a.show(configure) }
		right = yui.Button("Next").Primary().EnabledWhen(a.canAdvance).OnClick(a.primary)
	case configure:
		body = a.configurePage()
		a.primary = a.start
		left = yui.Button("Back").OnClick(func() { a.show(addFiles) })
		right = yui.Button("Convert").Primary().EnabledWhen(a.canAdvance).OnClick(a.primary)
	case progress:
		body, left = a.progressPage()
		a.primary = a.exit
		a.canAdvance.Set(true)
		right = yui.Button("Exit").OnClick(a.exit)
	}
	var steps []yui.Component
	for i, name := range []string{"1  Add Files", "2  Configure", "3  Progress"} {
		label := yui.Text(name).Size(16)
		style := yui.BoxStyle{PaddingX: 12, PaddingY: 6, Radius: 6}
		if stage(i) == next {
			style.Surface = yui.AccentTint
			label.Bold()
		} else {
			label.Muted()
		}
		steps = append(steps, yui.Box(style, label))
	}
	var buttons []yui.Component
	if left != nil {
		buttons = append(buttons, left)
	}
	buttons = append(buttons, yui.Expanded(yui.Text("")), right)
	line := []yui.Component{yui.Expanded(yui.TextFunc(func() string {
		if help := a.helpText.Get(); help != "" && a.canAdvance.Get() {
			return help
		}
		return a.status.Get()
	}, yui.Observe(a.status), yui.Observe(a.helpText), yui.Observe(a.canAdvance)).MiddleEllipsis().Size(12).Muted())}
	if next == progress {
		line = append(line, a.folderLink)
	}
	content := yui.Column().Padding(16).Gap(10).Children(
		yui.Expanded(yui.Column().Gap(24).Children(
			yui.Row().Gap(12).Children(steps...), yui.Expanded(body))),
		yui.Row().Align(yui.Center).Gap(8).Children(line...),
		yui.Row().Children(buttons...))
	root, err := a.window.nativeWidget(content)
	if err != nil {
		a.status.Set(err.Error())
		log.Print(err)
		return
	}
	a.window.root = root
	a.window.ui.SetRoot(root)
}

func section(title string, children ...yui.Component) yui.Component {
	return yui.Box(yui.BoxStyle{Border: true, BorderColor: yui.RGB(0x484848), Radius: 8, PaddingX: 12, PaddingY: 12, Gap: 8, Align: yui.Stretch, Surface: yui.Raised}, append([]yui.Component{yui.Text(title).Bold()}, children...)...)
}

func (a *wizard) async(fn func(context.Context) func()) {
	ctx, stop := context.WithCancel(a.ctx)
	a.cancelWork = stop
	a.ready.Set(false)
	a.work.Go(func() {
		finish := fn(ctx)
		stop()
		a.window.post(a.ctx, func() {
			a.cancelWork = nil
			a.ready.Set(true)
			finish()
			if a.exiting {
				a.window.host.Close()
			}
		})
	})
}

func (a *wizard) pick(options gogpu.FileDialogOptions, apply func([]string)) {
	paths, err := a.window.host.ShowOpenFileDialog(options)
	if err != nil {
		a.status.Set(err.Error())
	} else if len(paths) > 0 {
		apply(paths)
	}
}

func (a *wizard) exit() {
	if a.closeGuard() {
		a.window.host.Close()
	}
}

func (a *wizard) closeGuard() bool {
	if a.cancelWork == nil {
		return true
	}
	a.confirmStop(true)
	return false
}

func (a *wizard) confirmStop(exit bool) {
	if a.confirming || a.exiting {
		return
	}
	title, action := "Cancel conversion?", "Cancel conversion"
	if exit {
		title, action = "Stop work and exit?", "Stop and exit"
	}
	a.confirming = true
	dialog.New(dialog.PainterOpt(material3.DialogPainter{Theme: material3.NewDark(yui.RGB(wizardAccent))}), dialog.Title(title), dialog.Content(primitives.Text("Active files will finish. Remaining files will not start.")),
		dialog.OnClose(func() { a.confirming = false }),
		dialog.Actions(dialog.Action{Label: "Keep working", Default: true}, dialog.Action{Label: action, OnClick: func() {
			a.exiting = exit
			if a.cancelWork != nil {
				a.stopping = true
				a.cancelWork()
				a.status.Set("Cancelling… Waiting for active work to finish.")
				if a.stage == progress {
					a.cancelEnabled.Set(false)
				}
			} else if exit {
				a.window.host.Close()
			}
		}})).Show(a.window.ui.Window().Context())
}
