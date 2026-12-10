// SPDX-License-Identifier: GPL-2.0-only

package photoeditor

import (
	"image"

	yui "github.com/archeopternix/goyui"
	"github.com/gogpu/ui/geometry"
	"github.com/gogpu/ui/gesture"
	"github.com/gogpu/ui/primitives"
	"github.com/gogpu/ui/widget"
	"golang.org/x/image/draw"
)

type previewView struct {
	zoom, panX, panY yui.Value[float32]
}

func previewControls(view previewView) yui.Component {
	return yui.Row().Gap(8).Align(yui.Center).Children(
		yui.Expanded(yui.Grid(3).Gap(8).Children(
			yui.Column().Children(yui.Text("Zoom"), yui.Slider("Zoom", 1, 8, .05, view.zoom, nil)),
			yui.Column().Children(yui.Text("Pan X"), yui.Slider("Horizontal pan", -1, 1, .05, view.panX, nil)),
			yui.Column().Children(yui.Text("Pan Y"), yui.Slider("Vertical pan", -1, 1, .05, view.panY, nil)),
		)),
		yui.Button("Fit").Small().OnClick(func() {
			view.zoom.Set(1)
			view.panX.Set(0)
			view.panY.Set(0)
		}),
	)
}

func previewPanel(source yui.Value[image.Image], label string, view previewView) yui.Component {
	return yui.Column().Gap(4).Children(yui.Text(label).Bold(), yui.Expanded(yui.Native(func() widget.Widget {
		p := &previewRaster{ImageWidget: primitives.Image(nil).Alt(label), source: source, view: view}
		var start, end geometry.Point
		p.drag = gesture.NewDragRecognizer(gesture.DragConfig{
			OnDragStart:  func(event gesture.DragStartDetails) { start = event.GlobalPosition; end = start },
			OnDragUpdate: func(event gesture.DragUpdateDetails) { end = event.GlobalPosition },
			OnDragEnd: func(gesture.DragEndDetails) {
				bounds := p.Bounds()
				if view.zoom.Get() > 1 && !bounds.IsEmpty() {
					delta := end.Sub(start)
					view.panX.Set(min(1, max(-1, view.panX.Get()-2*delta.X/bounds.Width())))
					view.panY.Set(min(1, max(-1, view.panY.Get()-2*delta.Y/bounds.Height())))
				}
			},
		})
		return p
	})))
}

// The preview raster fills the available pane and limits the image uploaded
// to the renderer even when viewing a full-resolution decode.
type previewRaster struct {
	*primitives.ImageWidget
	source yui.Value[image.Image]
	view   previewView
	drag   *gesture.DragRecognizer
	stop   []func()
	size   image.Point
	pixels *image.RGBA
}

func (p *previewRaster) Mount(ctx widget.Context) {
	redraw := func() {
		p.pixels = nil
		p.SetNeedsRedraw(true)
		ctx.Invalidate()
	}
	p.stop = []func(){
		p.source.SubscribeForever(func(image.Image) { redraw() }),
		p.view.zoom.SubscribeForever(func(float32) { redraw() }),
		p.view.panX.SubscribeForever(func(float32) { redraw() }),
		p.view.panY.SubscribeForever(func(float32) { redraw() }),
	}
}

func (p *previewRaster) Unmount() {
	for _, stop := range p.stop {
		stop()
	}
	p.stop = nil
	p.drag.Dispose()
}

func (p *previewRaster) GestureHitTest(geometry.Point) []gesture.Recognizer {
	return []gesture.Recognizer{p.drag}
}

func (p *previewRaster) Layout(_ widget.Context, c geometry.Constraints) geometry.Size {
	size := c.Constrain(geometry.Sz(min(1920, c.MaxWidth), min(1080, c.MaxHeight)))
	p.SetBounds(geometry.FromPointSize(p.Bounds().Min, size))
	return size
}

func (p *previewRaster) Draw(_ widget.Context, canvas widget.Canvas) {
	bounds := p.Bounds()
	size := image.Pt(min(1920, int(bounds.Width())), min(1080, int(bounds.Height())))
	src := p.source.Get()
	if size.X < 1 || size.Y < 1 || src == nil || src.Bounds().Empty() {
		return
	}
	if p.pixels == nil || size != p.size {
		region := src.Bounds()
		zoom := float64(p.view.zoom.Get())
		width, height := max(1, int(float64(region.Dx())/zoom)), max(1, int(float64(region.Dy())/zoom))
		x := region.Min.X + int(float64(region.Dx()-width)*float64(p.view.panX.Get()+1)/2)
		y := region.Min.Y + int(float64(region.Dy()-height)*float64(p.view.panY.Get()+1)/2)
		region = image.Rect(x, y, x+width, y+height)
		scale := min(float64(size.X)/float64(width), float64(size.Y)/float64(height))
		p.pixels = image.NewRGBA(image.Rect(0, 0, max(1, int(float64(width)*scale)), max(1, int(float64(height)*scale))))
		draw.ApproxBiLinear.Scale(p.pixels, p.pixels.Bounds(), src, region, draw.Src, nil)
		p.size = size
	}
	imageSize := p.pixels.Bounds().Size()
	canvas.DrawImage(p.pixels, bounds.Center().Sub(geometry.Pt(float32(imageSize.X)/2, float32(imageSize.Y)/2)))
}
