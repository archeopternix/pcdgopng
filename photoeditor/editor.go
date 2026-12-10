// SPDX-License-Identifier: GPL-2.0-only

// Package photoeditor provides a GoYUI editor for decoded sRGB photographs.
package photoeditor

import (
	"context"
	"fmt"
	"image"
	"slices"
	"strings"
	"time"

	yui "github.com/archeopternix/goyui"
	"github.com/archeopternix/goyui/media"
)

// Source contains decoded pixels and the scale relative to the full-resolution image.
// For full-resolution loads, Prepare and Export may be supplied by the host.
type Source struct {
	Image    image.Image
	Scale    float64
	Warnings []string
	Prepare  func(context.Context, image.Image) (image.Image, error)
	// Export writes the reviewed image using host-owned metadata and output settings.
	Export func(context.Context, Review) (string, error)
}

// Options supplies host operations. Post dispatches a callback on the UI thread.
type Options struct {
	Name     string
	Load     func(ctx context.Context, fullResolution bool) (Source, error)
	Post     func(func())
	OnSaved  func(string)
	OnCancel func()
	// Preset callbacks return an empty name when the user cancels the file picker.
	LoadPreset func() (name string, data []byte, err error)
	SavePreset func(data []byte) (name string, err error)
}

// PhotoEditor owns a single draft and its preview. Call its methods on the UI thread.
type PhotoEditor struct {
	ctx                          context.Context
	stop                         context.CancelFunc
	options                      Options
	editors                      []*FilterEditor
	order                        []int
	selected                     int
	original, output             yui.Value[image.Image]
	view                         yui.Value[media.ImageView]
	message                      yui.Value[string]
	pipeline                     yui.Value[string]
	reviewable, saveable, saving yui.Value[bool]
	controls                     *yui.Region
	queue                        chan struct{}
	cancelWork                   context.CancelFunc
	generation                   uint64
	preview, reviewed            Source
	result                       Review
}

// New creates an editor. Call Open after mounting its component.
func New(ctx context.Context, options Options) *PhotoEditor {
	ctx, stop := context.WithCancel(ctx)
	e := &PhotoEditor{
		ctx: ctx, stop: stop, options: options,
		original: yui.NewValue[image.Image](nil), output: yui.NewValue[image.Image](nil),
		view:       yui.NewValue(media.ImageView{Zoom: 1}),
		message:    yui.NewValue("Loading original image…"),
		pipeline:   yui.NewValue("No filters enabled"),
		reviewable: yui.NewValue(false), saveable: yui.NewValue(false), saving: yui.NewValue(false),
		queue:    make(chan struct{}, 1),
		controls: yui.NewRegion(yui.Text("")),
	}
	e.editors = FilterEditors(e.changed)
	for i := range e.editors {
		e.order = append(e.order, i)
	}
	return e
}

// Component lays out the original, preview and filter controls.
func (e *PhotoEditor) Component() yui.Component {
	showing := yui.NewValue(0)
	names := make([]string, len(e.editors))
	for i, filter := range e.editors {
		names[i] = filter.Name
	}
	e.showSettings()
	header := []yui.Component{yui.Expanded(yui.Text("Photo Editor · " + e.options.Name).Bold())}
	if e.options.LoadPreset != nil {
		header = append(header, yui.Button("Load preset").OnClick(e.loadPreset))
	}
	if e.options.SavePreset != nil {
		header = append(header, yui.Button("Save preset").OnClick(e.savePreset))
	}
	return yui.Column().Padding(12).Gap(8).Children(
		yui.Row().Gap(8).Align(yui.Center).Children(header...),
		yui.Expanded(yui.Row().Gap(12).Children(
			yui.Expanded(yui.Scroll().Gap(8).Children(
				yui.Grid(2).Gap(10).Children(
					media.ImageViewer(e.original, "Original", e.view, nil),
					media.ImageViewer(e.output, "Preview", e.view, nil),
				),
			)),
			yui.Box(yui.BoxStyle{Width: 240, Align: yui.Stretch},
				yui.Scroll().Gap(8).Children(
					yui.DropdownWith("Filter", "Filter", names, showing, func(i int, _ string) {
						if i >= 0 && i < len(e.editors) {
							e.selected = i
							e.showSettings()
						}
					}),
					e.controls,
					yui.Button("Reset all").OnClick(e.reset),
				),
			),
		)),
		yui.Box(yui.BoxStyle{Height: 44, Align: yui.Stretch}, yui.Scroll().Children(yui.BoundLabel(e.message))),
		yui.Row().Gap(8).Children(
			yui.Button("Review full resolution").EnabledWhen(e.reviewable).OnClick(func() { e.render(true) }),
			yui.Button("Save PNG").Primary().EnabledWhen(e.saveable).OnClick(e.save),
			yui.Button("Cancel").OnClick(e.Cancel),
		),
	)
}

func (e *PhotoEditor) showSettings() {
	filter := e.editors[e.selected]
	err := e.controls.Replace(yui.Column().Gap(6).Children(
		yui.CheckboxWith("Enable "+filter.Name, filter.enabled, yui.CheckboxOptions{OnChange: func(bool) { e.changed() }}),
		yui.Row().Gap(6).Children(
			yui.Button("Move up").Small().OnClick(func() { e.move(-1) }),
			yui.Button("Move down").Small().OnClick(func() { e.move(1) }),
		),
		yui.BoundLabel(e.pipeline),
		filter.Component(),
	))
	if err != nil {
		e.message.Set(err.Error())
	}
}

func (e *PhotoEditor) pipelineLabel() string {
	var names []string
	for _, i := range e.order {
		if f := e.editors[i]; f.enabled.Get() {
			names = append(names, f.Name)
		}
	}
	if len(names) == 0 {
		return "No filters enabled"
	}
	return strings.Join(names, " → ")
}

func (e *PhotoEditor) move(delta int) {
	if e.saving.Get() || !e.editors[e.selected].enabled.Get() {
		return
	}
	from := slices.Index(e.order, e.selected)
	for to := from + delta; to >= 0 && to < len(e.order); to += delta {
		if e.editors[e.order[to]].enabled.Get() {
			e.order[from], e.order[to] = e.order[to], e.order[from]
			e.changed()
			return
		}
	}
}

func (e *PhotoEditor) reset() {
	if e.saving.Get() {
		return
	}
	for i, f := range e.editors {
		f.enabled.Set(false)
		f.reset()
		e.order[i] = i
	}
	e.changed()
}

// Open starts decoding the preview source.
func (e *PhotoEditor) Open() {
	e.launch(0, func(ctx context.Context) func() {
		src, err := e.options.Load(ctx, false)
		return func() {
			if err != nil {
				e.message.Set(err.Error())
				return
			}
			e.preview = src
			e.changed()
		}
	})
}

// Saving reports whether the editor is writing an export.
func (e *PhotoEditor) Saving() bool { return e.saving.Get() }

// Cancel discards the draft, or cancels an active export and keeps the editor open.
func (e *PhotoEditor) Cancel() {
	if e.saving.Get() {
		e.cancelWork()
		e.message.Set("Cancelling save…")
		return
	}
	e.stop()
	e.options.OnCancel()
}

func (e *PhotoEditor) changed() {
	e.pipeline.Set(e.pipelineLabel())
	if e.saving.Get() || e.preview.Image == nil || e.ctx.Err() != nil {
		return
	}
	e.reviewed, e.result = Source{}, Review{}
	e.saveable.Set(false)
	e.original.Set(e.preview.Image)
	e.output.Set(nil)
	e.render(false)
}

func (e *PhotoEditor) render(full bool) {
	if e.saving.Get() || e.preview.Image == nil || e.ctx.Err() != nil {
		return
	}
	var steps []operation
	for _, i := range e.order {
		if e.editors[i].enabled.Get() {
			steps = append(steps, e.editors[i].snapshot())
		}
	}
	e.reviewable.Set(!full)
	e.saveable.Set(false)
	e.message.Set("Updating preview…")
	delay := 160 * time.Millisecond
	if full {
		delay = 0
		e.message.Set("Rendering full resolution…")
	}
	src := e.preview
	e.launch(delay, func(ctx context.Context) func() {
		var err error
		if full {
			src, err = e.options.Load(ctx, true)
		}
		var review Review
		if err == nil {
			review, err = apply(ctx, src, steps)
		}
		if err == nil && full && src.Prepare != nil {
			review.Image, err = src.Prepare(ctx, review.Image)
		}
		return func() {
			if err != nil {
				e.reviewable.Set(true)
				e.message.Set(err.Error())
				return
			}
			e.original.Set(src.Image)
			e.output.Set(review.Image)
			label := "Preview"
			if full {
				e.reviewed, e.result = src, review
				e.saveable.Set(src.Export != nil)
				label = "Full-resolution review"
			}
			b := review.Image.Bounds()
			message := fmt.Sprintf("%s · %d × %d", label, b.Dx(), b.Dy())
			for _, warning := range append(slices.Clone(src.Warnings), review.Warnings...) {
				message += "\n" + warning
			}
			e.message.Set(message)
		}
	})
}

func (e *PhotoEditor) save() {
	if !e.saveable.Get() || e.result.Image == nil {
		return
	}
	src, review := e.reviewed, e.result
	e.saving.Set(true)
	e.controls.SetVisible(false)
	e.reviewable.Set(false)
	e.saveable.Set(false)
	e.message.Set("Saving PNG…")
	e.launch(0, func(ctx context.Context) func() {
		message, err := src.Export(ctx, review)
		return func() {
			e.saving.Set(false)
			if err != nil {
				e.controls.SetVisible(true)
				e.saveable.Set(true)
				e.message.Set(err.Error())
				return
			}
			e.stop()
			e.options.OnSaved(message)
		}
	})
}

// launch serializes image work and suppresses callbacks from superseded requests.
func (e *PhotoEditor) launch(delay time.Duration, work func(context.Context) func()) {
	if e.cancelWork != nil {
		e.cancelWork()
	}
	ctx, stop := context.WithCancel(e.ctx)
	e.cancelWork = stop
	e.generation++
	generation := e.generation
	saving := e.saving.Get()
	go func() {
		defer stop()
		if delay > 0 {
			timer := time.NewTimer(delay)
			defer timer.Stop()
			select {
			case <-ctx.Done():
				return
			case <-timer.C:
			}
		}
		if saving {
			e.queue <- struct{}{}
		} else {
			select {
			case <-ctx.Done():
				return
			case e.queue <- struct{}{}:
			}
		}
		finish := work(ctx)
		<-e.queue
		e.options.Post(func() {
			if generation == e.generation && e.ctx.Err() == nil {
				finish()
			}
		})
	}()
}
