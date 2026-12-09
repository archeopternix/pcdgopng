// SPDX-License-Identifier: GPL-2.0-only

package main

import (
	"context"
	"os"
	"runtime"

	yui "github.com/archeopternix/goyui"
	"github.com/gogpu/gogpu"
	"github.com/gogpu/ui/app"
	"github.com/gogpu/ui/desktop"
	"github.com/gogpu/ui/geometry"
	"github.com/gogpu/ui/theme/fluent"
	"github.com/gogpu/ui/widget"
)

// GoYUI's picker registers a window-wide file target. Build its components
// against the desktop host directly so the GUI can route drops by widget bounds.
type desktopWindow struct {
	host    *gogpu.App
	ui      *app.App
	updates chan func()
}

func newDesktopWindow() *desktopWindow {
	host := gogpu.NewApp(gogpu.DefaultConfig().WithTitle("PCD to PNG Converter").
		WithSize(820, 560).WithMinSize(650, 460))
	ui := app.New(app.WithWindowProvider(host), app.WithPlatformProvider(host),
		app.WithEventSource(host.EventSource()), app.WithTheme(fluent.NewTheme().AsTheme()))
	window := &desktopWindow{host: host, ui: ui, updates: make(chan func(), 128)}
	host.OnUpdate(func(float64) {
		for range cap(window.updates) {
			select {
			case update := <-window.updates:
				update()
			default:
				return
			}
		}
		host.RequestRedraw()
	})
	return window
}

func (w *desktopWindow) post(ctx context.Context, update func()) {
	select {
	case <-ctx.Done():
	case w.updates <- update:
		w.host.RequestRedraw()
	}
}

func (w *desktopWindow) run(content yui.Component, closeGuard func() bool, drops *dropTarget) error {
	root, err := nativeWidget(content)
	if err != nil {
		return err
	}
	w.ui.SetRoot(root)
	w.host.OnSurfaceAvailable(func() {
		w.host.PrimaryWindow().SetOnClose(closeGuard)
		// Install after desktop.Run sets its default drop handler.
		w.host.OnDragDrop(drops.drop)
	})
	return desktop.Run(w.host, w.ui)
}

func nativeWidget(content yui.Component) (widget.Widget, error) {
	node, err := content.Build()
	if err != nil {
		return nil, err
	}
	return node.Native(yui.Fluent)
}

type dropTarget struct {
	queue, destination widget.Widget
	scale              func() float64
	enabled            func() bool
	add, setOutput     func(string)
}

func (d *dropTarget) drop(paths []string, x, y float64) {
	if len(paths) != 1 || !d.enabled() {
		return
	}
	// Cocoa and Wayland report logical coordinates. Win32 and X11 report pixels.
	if runtime.GOOS == "windows" || (runtime.GOOS == "linux" && os.Getenv("WAYLAND_DISPLAY") == "") {
		scale := d.scale()
		x, y = x/scale, y/scale
	}
	point := geometry.Pt(float32(x), float32(y))
	for _, target := range []struct {
		widget widget.Widget
		apply  func(string)
	}{{d.destination, d.setOutput}, {d.queue, d.add}} {
		if bounds, ok := target.widget.(interface{ ScreenBounds() geometry.Rect }); ok && bounds.ScreenBounds().Contains(point) {
			target.apply(paths[0])
			return
		}
	}
}
