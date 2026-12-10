// SPDX-License-Identifier: GPL-2.0-only

package photoeditor

import (
	"context"
	"fmt"
	"image"

	filters "github.com/archeopternix/go-photofilters"
)

// BasicAdjustmentsConfig controls exposure in EV, contrast, and saturation.
// Zero is neutral for each adjustment.
type BasicAdjustmentsConfig struct {
	Brightness, Contrast, ColorStrength float64
}

// BasicAdjustments applies the configured adjustments as one editor filter.
type BasicAdjustments struct {
	config   BasicAdjustmentsConfig
	pipeline filters.Pipeline
}

func newBasicAdjustments(values ...BasicAdjustmentsConfig) (BasicAdjustments, error) {
	c := values[0]
	brightness := filters.DefaultExposureConfig()
	brightness.EV = c.Brightness
	exposure, err := filters.NewExposure(brightness)
	if err != nil {
		return BasicAdjustments{}, fmt.Errorf("brightness: %w", err)
	}
	contrast := filters.DefaultContrastConfig()
	contrast.Amount = c.Contrast
	tone, err := filters.NewContrast(contrast)
	if err != nil {
		return BasicAdjustments{}, fmt.Errorf("contrast: %w", err)
	}
	saturation := filters.DefaultSaturationConfig()
	saturation.Amount = c.ColorStrength
	color, err := filters.NewSaturation(saturation)
	if err != nil {
		return BasicAdjustments{}, fmt.Errorf("color strength: %w", err)
	}
	var steps []filters.Filter
	if c.Brightness != 0 {
		steps = append(steps, exposure)
	}
	if c.Contrast != 0 {
		steps = append(steps, tone)
	}
	if c.ColorStrength != 0 {
		steps = append(steps, color)
	}
	pipeline, err := filters.NewPipeline(steps...)
	return BasicAdjustments{config: c, pipeline: pipeline}, err
}

// Config returns the settings used for the rendered image.
func (f BasicAdjustments) Config() BasicAdjustmentsConfig { return f.config }

// Apply runs brightness, contrast, then color strength.
func (f BasicAdjustments) Apply(ctx context.Context, src image.Image) (filters.Result, error) {
	result, err := f.pipeline.Apply(ctx, src)
	if err != nil {
		return filters.Result{}, err
	}
	diagnostics := filters.Diagnostics{Filter: "Basic Adjustments"}
	for _, step := range result.Steps {
		diagnostics.Applied = diagnostics.Applied || step.Applied
		diagnostics.Warnings = append(diagnostics.Warnings, step.Warnings...)
	}
	return filters.Result{Image: result.Image, Diagnostics: diagnostics}, nil
}
