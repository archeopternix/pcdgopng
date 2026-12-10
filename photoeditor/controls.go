// SPDX-License-Identifier: GPL-2.0-only

package photoeditor

import (
	"encoding/json"
	"fmt"
	"image"
	"image/color"
	"strings"

	filters "github.com/archeopternix/go-photofilters"
	yui "github.com/archeopternix/goyui"
)

// FilterEditors builds independent controls in the default processing order.
// Change is called on the UI thread after a settings edit.
func FilterEditors(change func()) []*FilterEditor {
	if change == nil {
		change = func() {}
	}
	return []*FilterEditor{
		filterEditor("basic-adjustments", "Basic Adjustments", func() BasicAdjustmentsConfig { return BasicAdjustmentsConfig{} }, newBasicAdjustments,
			func(c *BasicAdjustmentsConfig, change, _ func()) []yui.Component {
				return []yui.Component{yui.Grid(3).Gap(8).Children(
					number("Brightness", &c.Brightness, -5, 5, 0.05, change),
					number("Contrast", &c.Contrast, -1, 1, 0.01, change),
					number("Color strength", &c.ColorStrength, -1, 1, 0.01, change),
				)}
			}, nil, change),
		filterEditor("vignette", "Vignette", defaultVignette, newVignette,
			func(c *vignetteSettings, change, refresh func()) []yui.Component {
				return append([]yui.Component{
					choice("Mode", &c.Mode, []string{"Auto", "Manual", "Calibrated"}, change),
					yui.Button("Standard manual preset").Small().OnClick(func() { c.VignetteConfig = filters.StandardVignetteConfig(); c.Grid = ""; refresh(); change() }),
					number("Strength", &c.Profile.Strength, 0, 4, 0.01, change),
					number("Center X", &c.Profile.CenterX, 0, 1, 0.01, change),
					number("Center Y", &c.Profile.CenterY, 0, 1, 0.01, change),
					number("Aspect", &c.Profile.Aspect, 0.1, 4, 0.01, change),
					number("Rotation (°)", &c.Profile.Rotation, -180, 180, 0.1, change),
					number("Exponent", &c.Profile.Exponent, 0.1, 8, 0.01, change),
					number("Maximum gain", &c.Profile.MaxGain, 1, 8, 0.01, change),
					toggle("Preserve highlights", &c.PreserveHighlights, change),
					number("Analysis sample size", &c.SampleSize, 32, 2048, 1, change),
					number("Minimum confidence", &c.MinConfidence, 0, 1, 0.01, change),
					yui.TextField("Calibrated gain grid (JSON)").Bind(yui.NewValue(c.Grid)).OnChange(func(s string) { c.Grid = s; change() }),
				}, insets(&c.AnalysisRegion, change)...)
			}, func(c *vignetteSettings, b image.Rectangle, _ float64) error {
				if c.AnalysisRegion == (image.Rectangle{}) {
					return nil
				}
				var err error
				c.AnalysisRegion, err = insetRect(c.AnalysisRegion, b)
				return err
			}, change),
		filterEditor("black-frame", "Black frame removal", filters.DefaultBlackFrameConfig, filters.NewBlackFrame,
			func(c *filters.BlackFrameConfig, change, _ func()) []yui.Component {
				return append([]yui.Component{
					choice("Mode", &c.Mode, []string{"Manual", "Auto"}, change),
					number("Dark threshold", &c.Threshold, 0, 0.25, 0.001, change),
					number("Edge coverage", &c.Coverage, 0.5, 1, 0.01, change),
					number("Maximum crop fraction", &c.MaxCrop, 0, 0.25, 0.01, change),
					number("Minimum confidence", &c.MinConfidence, 0, 1, 0.01, change),
					number("Minimum run (px)", &c.MinRun, 1, 30, 1, change),
					number("Safety margin (px)", &c.Safety, 0, 30, 1, change),
					toggle("Detect gray borders", &c.DetectGray, change),
					toggle("Detect white borders", &c.DetectWhite, change),
				}, insets(&c.Rect, change)...)
			}, func(c *filters.BlackFrameConfig, b image.Rectangle, scale float64) error {
				c.MinRun = max(1, scaledPixels(c.MinRun, scale))
				c.Safety = scaledPixels(c.Safety, scale)
				if c.Mode == filters.Auto {
					c.Rect = image.Rectangle{}
					return nil
				}
				var err error
				c.Rect, err = insetRect(c.Rect, b)
				return err
			}, change),
		filterEditor("crop", "Crop", filters.DefaultCropConfig, filters.NewCrop,
			func(c *filters.CropConfig, change, _ func()) []yui.Component {
				return append([]yui.Component{}, insets(&c.Rect, change)...)
			}, func(c *filters.CropConfig, b image.Rectangle, scale float64) error {
				var err error
				c.Rect, err = insetRect(c.Rect, b)
				return err
			}, change),
		filterEditor("rotate", "Rotate", filters.DefaultRotateConfig, filters.NewRotate,
			func(c *filters.RotateConfig, change, _ func()) []yui.Component {
				return append([]yui.Component{
					number("Angle (°)", &c.AngleDegrees, -180, 180, 0.1, change),
				}, geometryFields(&c.Canvas, &c.Interpolation, &c.Fill, change)...)
			}, nil, change),
		filterEditor("flip", "Flip", filters.DefaultFlipConfig, filters.NewFlip,
			func(c *filters.FlipConfig, change, _ func()) []yui.Component {
				return []yui.Component{
					toggle("Flip horizontally", &c.Horizontal, change),
					toggle("Flip vertically", &c.Vertical, change),
				}
			}, nil, change),
		filterEditor("straighten", "Straighten", filters.DefaultStraightenConfig, filters.NewStraighten,
			func(c *filters.StraightenConfig, change, _ func()) []yui.Component {
				return append([]yui.Component{
					choice("Mode", &c.Mode, []string{"Manual", "Auto"}, change),
					number("Manual angle (°)", &c.AngleDegrees, -45, 45, 0.05, change),
					number("Maximum automatic angle (°)", &c.MaxAngle, 0.01, 45, 0.01, change),
					number("Minimum confidence", &c.MinConfidence, 0, 1, 0.01, change),
				}, geometryFields(&c.Canvas, &c.Interpolation, &c.Fill, change)...)
			}, nil, change),
		filterEditor("film-fade", "Film fade", filters.DefaultFilmFadeConfig, filters.NewFilmFade,
			func(c *filters.FilmFadeConfig, change, _ func()) []yui.Component {
				return []yui.Component{
					choice("Mode", &c.Mode, []string{"Manual", "Auto"}, change),
					number("Blend", &c.Blend, 0, 1, 0.01, change),
					number("Low quantile", &c.LowQuantile, 0, 1, 0.001, change),
					number("High quantile", &c.HighQuantile, 0, 1, 0.001, change),
					number("Maximum automatic gain", &c.MaxGain, 1, 4, 0.01, change),
					number("Minimum confidence", &c.MinConfidence, 0, 1, 0.01, change),
					number("Red black point", &c.Black[0], 0, 1, 0.001, change),
					number("Green black point", &c.Black[1], 0, 1, 0.001, change),
					number("Blue black point", &c.Black[2], 0, 1, 0.001, change),
					number("Red white point", &c.White[0], 0, 1, 0.001, change),
					number("Green white point", &c.White[1], 0, 1, 0.001, change),
					number("Blue white point", &c.White[2], 0, 1, 0.001, change),
					choice("Gamut", &c.Protection, []string{"Protect color", "Clip channels"}, change),
				}
			}, nil, change),
		filterEditor("color-cast", "Color cast", filters.DefaultColorCastConfig, filters.NewColorCast,
			func(c *filters.ColorCastConfig, change, _ func()) []yui.Component {
				return []yui.Component{
					choice("Mode", &c.Mode, []string{"Manual", "Auto"}, change),
					number("Blend", &c.Blend, 0, 1, 0.01, change),
					number("Maximum automatic gain", &c.MaxGain, 1, 4, 0.01, change),
					number("Minimum confidence", &c.MinConfidence, 0, 1, 0.01, change),
					number("Red gain", &c.Gains[0], 0.25, 4, 0.01, change),
					number("Green gain", &c.Gains[1], 0.25, 4, 0.01, change),
					number("Blue gain", &c.Gains[2], 0.25, 4, 0.01, change),
					number("Red offset", &c.Offsets[0], -0.25, 0.25, 0.001, change),
					number("Green offset", &c.Offsets[1], -0.25, 0.25, 0.001, change),
					number("Blue offset", &c.Offsets[2], -0.25, 0.25, 0.001, change),
					choice("Gamut", &c.Protection, []string{"Protect color", "Clip channels"}, change),
				}
			}, nil, change),
		filterEditor("white-balance", "White balance", filters.DefaultWhiteBalanceConfig, filters.NewWhiteBalance,
			func(c *filters.WhiteBalanceConfig, change, _ func()) []yui.Component {
				return []yui.Component{
					choice("Mode", &c.Mode, []string{"Manual", "Auto"}, change),
					number("Blend", &c.Blend, 0, 1, 0.01, change),
					number("Maximum automatic gain", &c.MaxGain, 1, 4, 0.01, change),
					number("Minimum confidence", &c.MinConfidence, 0, 1, 0.01, change),
					number("Red gain", &c.Gains[0], 0.25, 4, 0.01, change),
					number("Green gain", &c.Gains[1], 0.25, 4, 0.01, change),
					number("Blue gain", &c.Gains[2], 0.25, 4, 0.01, change),
					choice("Gamut", &c.Protection, []string{"Protect color", "Clip channels"}, change),
				}
			}, nil, change),
		filterEditor("auto-levels", "Auto levels", filters.DefaultAutoLevelsConfig, filters.NewAutoLevels,
			func(c *filters.AutoLevelsConfig, change, _ func()) []yui.Component {
				return []yui.Component{
					choice("Mode", &c.Mode, []string{"Manual", "Auto"}, change),
					number("Blend", &c.Blend, 0, 1, 0.01, change),
					number("Black quantile", &c.BlackQuantile, 0, 1, 0.001, change),
					number("White quantile", &c.WhiteQuantile, 0, 1, 0.001, change),
					number("Minimum span", &c.MinSpan, 0.001, 1, 0.001, change),
					number("Manual black", &c.Black, 0, 1, 0.001, change),
					number("Manual white", &c.White, 0, 1, 0.001, change),
					choice("Gamut", &c.Protection, []string{"Protect color", "Clip channels"}, change),
				}
			}, nil, change),
		filterEditor("exposure", "Exposure", filters.DefaultExposureConfig, filters.NewExposure,
			func(c *filters.ExposureConfig, change, _ func()) []yui.Component {
				return []yui.Component{
					choice("Mode", &c.Mode, []string{"Manual", "Auto"}, change),
					number("Exposure (EV)", &c.EV, -5, 5, 0.05, change),
					number("Target midtone", &c.TargetMidtone, 0.01, 0.99, 0.01, change),
					number("Maximum automatic EV", &c.MaxAutoEV, 0.05, 5, 0.05, change),
					number("Minimum confidence", &c.MinConfidence, 0, 1, 0.01, change),
					choice("Gamut", &c.Protection, []string{"Protect color", "Clip channels"}, change),
				}
			}, nil, change),
		filterEditor("shadows", "Shadows", filters.DefaultShadowsConfig, filters.NewShadows,
			func(c *filters.ShadowsConfig, change, _ func()) []yui.Component {
				return []yui.Component{
					choice("Mode", &c.Mode, []string{"Manual", "Auto"}, change),
					number("Amount", &c.Amount, 0, 1, 0.01, change),
					number("Shadow threshold", &c.Threshold, 0.01, 0.99, 0.01, change),
					number("Maximum automatic amount", &c.MaxAutoAmount, 0, 1, 0.01, change),
					number("Minimum confidence", &c.MinConfidence, 0, 1, 0.01, change),
					choice("Gamut", &c.Protection, []string{"Protect color", "Clip channels"}, change),
				}
			}, nil, change),
		filterEditor("highlights", "Highlights", filters.DefaultHighlightsConfig, filters.NewHighlights,
			func(c *filters.HighlightsConfig, change, _ func()) []yui.Component {
				return []yui.Component{
					choice("Mode", &c.Mode, []string{"Manual", "Auto"}, change),
					number("Amount", &c.Amount, 0, 1, 0.01, change),
					number("Highlight threshold", &c.Threshold, 0.01, 0.99, 0.01, change),
					number("Maximum automatic amount", &c.MaxAutoAmount, 0, 1, 0.01, change),
					number("Minimum confidence", &c.MinConfidence, 0, 1, 0.01, change),
					choice("Gamut", &c.Protection, []string{"Protect color", "Clip channels"}, change),
				}
			}, nil, change),
		filterEditor("contrast", "Contrast", filters.DefaultContrastConfig, filters.NewContrast,
			func(c *filters.ContrastConfig, change, _ func()) []yui.Component {
				return []yui.Component{
					choice("Mode", &c.Mode, []string{"Manual", "Auto"}, change),
					number("Amount", &c.Amount, -1, 1, 0.01, change),
					number("Pivot", &c.Pivot, 0.01, 0.99, 0.01, change),
					number("Minimum confidence", &c.MinConfidence, 0, 1, 0.01, change),
					choice("Gamut", &c.Protection, []string{"Protect color", "Clip channels"}, change),
				}
			}, nil, change),
		filterEditor("gamma", "Gamma", filters.DefaultGammaConfig, filters.NewGamma,
			func(c *filters.GammaConfig, change, _ func()) []yui.Component {
				return []yui.Component{
					number("Gamma", &c.Gamma, 0.2, 5, 0.01, change),
					choice("Gamut", &c.Protection, []string{"Protect color", "Clip channels"}, change),
				}
			}, nil, change),
		filterEditor("saturation", "Saturation", filters.DefaultSaturationConfig, filters.NewSaturation,
			func(c *filters.SaturationConfig, change, _ func()) []yui.Component {
				return []yui.Component{
					number("Amount", &c.Amount, -1, 1, 0.01, change),
					choice("Gamut", &c.Protection, []string{"Protect color", "Clip channels"}, change),
				}
			}, nil, change),
		filterEditor("vibrance", "Vibrance", filters.DefaultVibranceConfig, filters.NewVibrance,
			func(c *filters.VibranceConfig, change, _ func()) []yui.Component {
				return []yui.Component{
					number("Amount", &c.Amount, -1, 1, 0.01, change),
					choice("Gamut", &c.Protection, []string{"Protect color", "Clip channels"}, change),
				}
			}, nil, change),
		filterEditor("sharpen", "Sharpen", filters.DefaultSharpenConfig, filters.NewSharpen,
			func(c *filters.SharpenConfig, change, _ func()) []yui.Component {
				return []yui.Component{
					choice("Mode", &c.Mode, []string{"Manual", "Auto"}, change),
					number("Radius (px)", &c.Radius, 0.11, 10, 0.01, change),
					number("Amount", &c.Amount, 0, 2, 0.01, change),
					number("Noise threshold", &c.Threshold, 0, 1, 0.001, change),
					number("Halo limit", &c.HaloLimit, 0, 1, 0.001, change),
					number("Minimum confidence", &c.MinConfidence, 0, 1, 0.01, change),
					choice("Gamut", &c.Protection, []string{"Protect color", "Clip channels"}, change),
				}
			}, func(c *filters.SharpenConfig, b image.Rectangle, scale float64) error {
				c.Radius = max(.11, c.Radius*scale)
				return nil
			}, change),
	}
}

func geometryFields(canvas *filters.CanvasPolicy, interpolation *filters.Interpolation, fill *color.NRGBA64, change func()) []yui.Component {
	return []yui.Component{
		choice("Canvas", canvas, []string{"Keep size", "Crop to image", "Expand"}, change),
		choice("Interpolation", interpolation, []string{"Bilinear", "Nearest neighbor"}, change),
		number("Fill opacity", &fill.A, 0, 65535, 1, change),
		number("Fill red", &fill.R, 0, 65535, 1, change),
		number("Fill green", &fill.G, 0, 65535, 1, change),
		number("Fill blue", &fill.B, 0, 65535, 1, change),
	}
}

type vignetteSettings struct {
	filters.VignetteConfig
	Grid string
}

func defaultVignette() vignetteSettings {
	return vignetteSettings{VignetteConfig: filters.DefaultVignetteConfig()}
}

func newVignette(config ...vignetteSettings) (filters.Vignette, error) {
	c := config[0]
	if c.Mode == filters.VignetteCalibrated && strings.TrimSpace(c.Grid) != "" {
		var grid filters.GainGrid
		if err := json.Unmarshal([]byte(c.Grid), &grid); err != nil {
			return filters.Vignette{}, fmt.Errorf("read calibrated gain grid: %w", err)
		}
		c.Profile.Grid = &grid
	}
	return filters.NewVignette(c.VignetteConfig)
}
