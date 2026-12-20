// SPDX-License-Identifier: GPL-2.0-only

package main

import (
	"bytes"
	"context"
	_ "embed"
	"image/png"
	"log"
	"net/url"
	"os"
	"path/filepath"
	"runtime"
	"strings"

	yui "github.com/archeopternix/goyui"
	"github.com/gogpu/gogpu"
	"github.com/gogpu/gpucontext"
	"github.com/gogpu/ui/app"
	"github.com/gogpu/ui/core/datatable"
	"github.com/gogpu/ui/core/scrollview"
	"github.com/gogpu/ui/desktop"
	"github.com/gogpu/ui/event"
	"github.com/gogpu/ui/geometry"
	"github.com/gogpu/ui/primitives"
	"github.com/gogpu/ui/theme/fluent"
	"github.com/gogpu/ui/widget"
)

// GoYUI's picker registers a window-wide file target. Build its components
// against the desktop host directly so the GUI can route drops by widget bounds.
type desktopWindow struct {
	host    *gogpu.App
	ui      *app.App
	updates chan func()
	root    widget.Widget
	events  *wizardEvents
	styles  *yui.App
}

const wizardAccent = 0x60cdff

//go:embed icons/256.png
var iconPNG []byte

type wizardEvents struct {
	gpucontext.EventSource
	handle func(gpucontext.Key) bool
	hover  func(geometry.Point)
}

func (k *wizardEvents) OnMouseMove(next func(float64, float64)) {
	k.EventSource.OnMouseMove(func(x, y float64) {
		next(x, y)
		if k.hover != nil {
			k.hover(geometry.Pt(float32(x), float32(y)))
		}
	})
}

func (k *wizardEvents) OnKeyPress(next func(gpucontext.KeyEvent)) {
	k.EventSource.OnKeyPress(func(e gpucontext.KeyEvent) {
		if k.handle == nil || e.Mods != 0 || !k.handle(e.Key) {
			next(e)
		}
	})
}

func (a *wizard) key(key gpucontext.Key) bool {
	win := a.window.ui.Window()
	if win.HasOverlays() {
		return false
	}
	switch key {
	case gpucontext.KeyEscape:
		if a.stage == configure {
			a.show(addFiles)
		} else {
			a.exit()
		}
	case gpucontext.KeyEnter:
		if win.Context().FocusedWidget() != nil {
			return false
		}
		if a.canAdvance.Get() {
			a.primary()
		}
	case gpucontext.KeyDelete:
		if a.stage != addFiles {
			return false
		}
		a.remove(a.selected.Get())
	default:
		return false
	}
	return true
}

func newDesktopWindow() *desktopWindow {
	icon, err := png.Decode(bytes.NewReader(iconPNG))
	if err != nil {
		log.Fatal(err)
	}
	host := gogpu.NewApp(gogpu.DefaultConfig().WithTitle("PCD to PNG Converter").
		WithSize(820, 590).WithMinSize(640, 480).WithIcon(icon))
	events := &wizardEvents{EventSource: host.EventSource()}
	ui := app.New(app.WithWindowProvider(host), app.WithPlatformProvider(host),
		app.WithEventSource(events), app.WithTheme(fluent.NewDarkTheme(fluent.WithAccentColor(widget.Hex(wizardAccent))).AsTheme()))
	styles := yui.New()
	if err := styles.UseTheme(yui.Windows11, true, wizardAccent); err != nil {
		log.Fatal(err)
	}
	window := &desktopWindow{styles: styles, events: events, host: host, ui: ui, updates: make(chan func(), 128)}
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

func (w *desktopWindow) run(closeGuard func() bool, drops *dropTarget) error {
	w.host.OnSurfaceAvailable(func() {
		w.host.PrimaryWindow().SetOnClose(closeGuard)
		styleWindow()
		// Install after desktop.Run sets its default drop handler.
		w.host.OnDragDrop(drops.drop)
		w.host.OnDragEnter(func(_ []string, x, y float64) { drops.move(x, y) })
		w.host.OnDragMove(drops.move)
		w.host.OnDragLeave(drops.leave)
	})
	return desktop.Run(w.host, w.ui)
}

type queueTable struct {
	*datatable.Widget
	selected yui.Value[int]
	remove   func(int)
}

func (t *queueTable) Event(ctx widget.Context, e event.Event) bool {
	handled := t.Widget.Event(ctx, e)
	mouse, ok := e.(*event.MouseEvent)
	if !ok || (mouse.MouseType != event.MousePress && mouse.MouseType != event.MouseDoubleClick) {
		return handled
	}
	scroll := t.Children()[0].(*scrollview.Widget)
	bounds := scroll.ScreenBounds()
	bounds.Max.X -= scroll.ScrollbarInset()
	row := t.selected.Get()
	if mouse.Button != event.ButtonLeft || !bounds.Contains(mouse.GlobalPosition) || row < 0 ||
		(!handled && mouse.MouseType != event.MouseDoubleClick) {
		return handled
	}
	if mouse.GlobalPosition.X >= t.ScreenBounds().Max.X-removeWidth {
		t.remove(row)
		return true
	}
	return handled
}

// Node.Native only accepts a theme profile. Build through SetContent so
// controls inherit dark mode, then mount them only on the drop-aware host.
func (w *desktopWindow) nativeWidget(content yui.Component) (widget.Widget, error) {
	var root widget.Widget
	err := w.styles.SetContent(yui.WrapNative(content, func(child widget.Widget) widget.Widget {
		root = child
		return primitives.Text("")
	}))
	return root, err
}

type dropTarget struct {
	queue, destination widget.Widget
	scale              func() float64
	enabled            func() bool
	add                func([]string)
	setOutput          func(string)
	highlight          *yui.Region
}

func (d *dropTarget) hit(target widget.Widget, x, y float64) bool {
	if target == nil || !d.enabled() {
		return false
	}
	// Cocoa and Wayland report logical coordinates. Win32 and X11 report pixels.
	if runtime.GOOS == "windows" || (runtime.GOOS == "linux" && os.Getenv("WAYLAND_DISPLAY") == "") {
		scale := d.scale()
		x, y = x/scale, y/scale
	}
	point := geometry.Pt(float32(x), float32(y))
	bounds, ok := target.(interface{ ScreenBounds() geometry.Rect })
	return ok && bounds.ScreenBounds().Contains(point)
}

func (d *dropTarget) move(x, y float64) {
	if d.highlight != nil {
		d.highlight.SetVisible(d.hit(d.queue, x, y))
	}
}
func (d *dropTarget) leave() {
	if d.highlight != nil {
		d.highlight.SetVisible(false)
	}
}

func (d *dropTarget) drop(paths []string, x, y float64) {
	d.leave()
	if len(paths) == 0 {
		return
	}
	for i, path := range paths {
		if strings.HasPrefix(path, "file://") {
			if u, err := url.Parse(path); err == nil {
				path = u.Path
				if u.Host != "" && u.Host != "localhost" {
					path = "//" + u.Host + path
				} else if runtime.GOOS == "windows" {
					path = strings.TrimPrefix(path, "/")
				}
				paths[i] = filepath.FromSlash(path)
			}
		}
	}
	if d.hit(d.queue, x, y) {
		d.add(paths)
	} else if len(paths) == 1 && d.hit(d.destination, x, y) {
		d.setOutput(paths[0])
	}
}
