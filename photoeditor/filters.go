// SPDX-License-Identifier: GPL-2.0-only

package photoeditor

import (
	"context"
	"encoding/json"
	"fmt"
	"image"
	"math"

	filters "github.com/archeopternix/go-photofilters"
	yui "github.com/archeopternix/goyui"
)

type operation struct {
	name  string
	build func(image.Rectangle, float64) (filters.Filter, error)
}

// Review is the rendered image, the configured filters in processing order,
// and any filter warnings. Hosts can inspect the filters' typed Config methods.
type Review struct {
	Image    image.Image
	Filters  []filters.Filter
	Warnings []string
}

// FilterEditor exposes the settings for an individual filter as a GoYUI component.
type FilterEditor struct {
	Name     string
	id       string
	enabled  yui.Value[bool]
	form     *yui.Region
	reset    func()
	snapshot func() operation
	settings func() (json.RawMessage, error)
	restore  func(json.RawMessage) (func(), error)
}

// Component returns the filter settings and reset control.
func (f *FilterEditor) Component() yui.Component { return f.form }

// Filter builds a filter from the current settings for the given stage input.
// Scale is the preview-to-export pixel ratio. Use 1 at export resolution.
func (f *FilterEditor) Filter(bounds image.Rectangle, scale float64) (filters.Filter, error) {
	return f.snapshot().build(bounds, scale)
}

func filterEditor[C any, F filters.Filter](id, name string, defaults func() C, constructor func(...C) (F, error),
	bind func(*C, func(), func()) []yui.Component, mapConfig func(*C, image.Rectangle, float64) error, change func()) *FilterEditor {
	config := defaults()
	f := &FilterEditor{Name: name, id: id, enabled: yui.NewValue(false), form: yui.NewRegion(yui.Text(""))}
	operationFor := func(snapshot C) operation {
		return operation{name, func(b image.Rectangle, scale float64) (filters.Filter, error) {
			cfg := snapshot
			if mapConfig != nil {
				if err := mapConfig(&cfg, b, scale); err != nil {
					return nil, err
				}
			}
			return constructor(cfg)
		}}
	}
	f.snapshot = func() operation { return operationFor(config) }
	var refresh func()
	f.settings = func() (json.RawMessage, error) { return json.Marshal(config) }
	f.restore = func(data json.RawMessage) (func(), error) {
		cfg := defaults()
		if err := decodePreset(data, &cfg); err != nil {
			return nil, err
		}
		// Presets store insets as percentages. Validate them in a 100-pixel
		// reference frame so validation doesn't depend on the open image.
		if _, err := operationFor(cfg).build(image.Rect(0, 0, 100, 100), 1); err != nil {
			return nil, err
		}
		return func() {
			config = cfg
			refresh()
		}, nil
	}
	f.reset = func() {
		config = defaults()
		refresh()
	}
	refresh = func() {
		fields := bind(&config, change, refresh)
		fields = append(fields, yui.Button("Reset filter").Small().OnClick(func() {
			f.reset()
			change()
		}))
		// The controls are built from the same supported GoYUI components as the initial form.
		_ = f.form.Replace(yui.Column().Gap(6).Children(fields...))
	}
	refresh()
	return f
}

func apply(ctx context.Context, src Source, steps []operation) (Review, error) {
	if src.Image == nil || src.Image.Bounds().Empty() {
		return Review{}, fmt.Errorf("no decoded image")
	}
	review := Review{Image: src.Image}
	scale := src.Scale
	if scale <= 0 {
		scale = 1
	}
	for _, step := range steps {
		if err := ctx.Err(); err != nil {
			return Review{}, err
		}
		filter, err := step.build(review.Image.Bounds(), scale)
		if err != nil {
			return Review{}, fmt.Errorf("%s: %w", step.name, err)
		}
		result, err := filter.Apply(ctx, review.Image)
		if err != nil {
			return Review{}, fmt.Errorf("%s: %w", step.name, err)
		}
		for _, warning := range result.Diagnostics.Warnings {
			review.Warnings = append(review.Warnings, step.name+": "+warning)
		}
		review.Filters = append(review.Filters, filter)
		review.Image = result.Image
	}
	return review, ctx.Err()
}

func number[T ~float64 | ~int | ~uint16](label string, target *T, low, high, step float32, change func()) yui.Component {
	value := yui.NewValue(float32(*target))
	return yui.Column().Gap(2).Children(
		yui.TextFunc(func() string { return fmt.Sprintf("%s  %.5g", label, value.Get()) }, yui.Observe(value)),
		yui.Slider(label, low, high, step, value, func(v float32) {
			*target = T(math.Round(float64(v)*1e6) / 1e6)
			change()
		}),
	)
}

func toggle(label string, target *bool, change func()) yui.Component {
	return yui.CheckboxWith(label, yui.NewValue(*target),
		yui.CheckboxOptions{OnChange: func(v bool) { *target = v; change() }})
}

func choice[T ~uint8](label string, target *T, items []string, change func()) yui.Component {
	return yui.Column().Gap(2).Children(yui.Text(label),
		yui.DropdownWith(label, label, items, yui.NewValue(int(*target)), func(i int, _ string) {
			if i >= 0 && i < len(items) {
				*target = T(i)
				change()
			}
		}),
	)
}

func insets(rect *image.Rectangle, change func()) []yui.Component {
	return []yui.Component{
		number("Left inset (%)", &rect.Min.X, 0, 99, 1, change),
		number("Top inset (%)", &rect.Min.Y, 0, 99, 1, change),
		number("Right inset (%)", &rect.Max.X, 0, 99, 1, change),
		number("Bottom inset (%)", &rect.Max.Y, 0, 99, 1, change),
	}
}

func insetRect(inset, b image.Rectangle) (image.Rectangle, error) {
	for _, edge := range []int{inset.Min.X, inset.Min.Y, inset.Max.X, inset.Max.Y} {
		if edge < 0 || edge >= 100 {
			return image.Rectangle{}, fmt.Errorf("insets must be between 0 and 99%%")
		}
	}
	if inset.Min.X+inset.Max.X >= 100 || inset.Min.Y+inset.Max.Y >= 100 {
		return image.Rectangle{}, fmt.Errorf("opposite insets must total less than 100%%")
	}
	// Round each boundary toward the outside so a narrow crop survives preview scaling.
	width, height := b.Dx(), b.Dy()
	b.Min.X += width * inset.Min.X / 100
	b.Max.X -= width * inset.Max.X / 100
	b.Min.Y += height * inset.Min.Y / 100
	b.Max.Y -= height * inset.Max.Y / 100
	return b, nil
}

func scaledPixels(pixels int, scale float64) int {
	return int(math.Round(float64(pixels) * scale))
}
