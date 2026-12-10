// SPDX-License-Identifier: GPL-2.0-only

package convert

import (
	"context"
	"errors"
	"fmt"
	"image"
	"image/png"
	"io"
	"os"
	"path/filepath"

	"github.com/archeopternix/pcd_decode_go"
)

// PlanItem describes the outputs and preflight status of one source image.
type PlanItem struct {
	Source       string
	Destination  string
	Sidecar      string
	SkipPath     string
	PreflightErr error
}

func (j PlanItem) outputs() [2]string {
	return [2]string{j.Destination, j.Sidecar}
}

// Status describes the outcome of an attempted conversion.
type Status uint8

const (
	Converted Status = iota
	Degraded
	Skipped
	Failed
	Cancelled
)

// ItemResult records one conversion, including decoder and cleanup diagnostics.
type ItemResult struct {
	Item       PlanItem
	Status     Status
	Width      int
	Height     int
	Depth      pcd.BitDepth
	Resolution pcd.Resolution
	Warnings   []string
	Err        error
	CleanupErr error
}

func convertJob(ctx context.Context, item PlanItem, cfg Options) ItemResult {
	return writeJob(ctx, item, cfg, nil, nil, nil)
}

// SaveEdited writes an already reviewed image using the original decode metadata.
func SaveEdited(ctx context.Context, item PlanItem, cfg Options, decoded *pcd.Result, edited image.Image, warnings []string) ItemResult {
	if decoded == nil || !imageHasDepth(edited, cfg.Depth) || edited.Bounds().Empty() {
		return ItemResult{Item: item, Status: Failed, Err: errors.New("invalid reviewed image or output depth")}
	}
	return writeJob(ctx, item, cfg, decoded, edited, warnings)
}

func writeJob(ctx context.Context, item PlanItem, cfg Options, decoded *pcd.Result, img image.Image, filterWarnings []string) (result ItemResult) {
	result.Item = item
	if err := ctx.Err(); err != nil {
		result.Status, result.Err = Cancelled, err
		return result
	}
	if item.PreflightErr != nil {
		result.Status, result.Err = Failed, item.PreflightErr
		return result
	}
	if item.SkipPath != "" {
		result.Status, result.Err = Skipped, fmt.Errorf("destination already exists: %s", item.SkipPath)
		return result
	}
	exists, err := outputExists(item)
	if err != nil {
		result.Status, result.Err = Failed, err
		return result
	}
	if exists != "" && !cfg.Overwrite {
		result.Status, result.Err = Skipped, fmt.Errorf("destination already exists: %s", exists)
		return result
	}

	edited := img != nil
	if !edited {
		decoded, err = Decode(ctx, item.Source, cfg)
		if err != nil {
			result.Status, result.Err = Failed, err
			if errors.Is(err, context.Canceled) || errors.Is(err, context.DeadlineExceeded) {
				result.Status = Cancelled
			}
			return result
		}
		img = decoded.Image
	}
	bounds := img.Bounds()
	result.Width, result.Height = bounds.Dx(), bounds.Dy()
	result.Depth = cfg.Depth
	result.Resolution = decoded.Resolution
	result.Warnings = append(append([]string(nil), decoded.Warnings...), filterWarnings...)

	if err := ctx.Err(); err != nil {
		result.Status, result.Err = Cancelled, err
		return result
	}
	dir := filepath.Dir(item.Destination)
	if _, err := checkOutputDirectory(dir); err != nil {
		result.Status, result.Err = Failed, err
		return result
	}
	if err := os.MkdirAll(dir, 0755); err != nil {
		result.Status, result.Err = Failed, fmt.Errorf("create output directory: %w", err)
		if cfg.Destination == "" {
			result.Err = fmt.Errorf("%w (use -o to choose a writable output directory)", result.Err)
		}
		return result
	}
	if _, err := checkOutputDirectory(dir); err != nil {
		result.Status, result.Err = Failed, err
		return result
	}
	pngTemp, err := createTemp(dir)
	if err != nil {
		if cfg.Destination == "" {
			err = fmt.Errorf("%w (use -o to choose a writable output directory)", err)
		}
		result.Status, result.Err = Failed, err
		return result
	}
	var jsonTemp *os.File
	defer func() {
		result.CleanupErr = errors.Join(removeTemp(pngTemp), removeTemp(jsonTemp))
	}()
	warnings := metadataWarnings(item.Source, decoded.Warnings)
	if err := encodePNG(ctx, pngTemp, img, filepath.Base(item.Source), decoded.Metadata,
		decoded.Resolution, int(cfg.Depth), warnings, cfg.Compression, edited); err != nil {
		if errors.Is(err, context.Canceled) {
			result.Status, result.Err = Cancelled, err
		} else {
			result.Status, result.Err = Failed, fmt.Errorf("encode PNG: %w", err)
		}
		return result
	}
	if err := finishTemp(pngTemp); err != nil {
		result.Status, result.Err = Failed, fmt.Errorf("finish PNG: %w", err)
		return result
	}

	if item.Sidecar != "" {
		jsonTemp, err = createTemp(dir)
		if err != nil {
			result.Status, result.Err = Failed, err
			return result
		}
		if err := writeJSONMetadata(jsonTemp, filepath.Base(item.Source), filepath.Base(item.Destination),
			decoded.Metadata, decoded.Resolution, bounds.Dx(), bounds.Dy(), int(cfg.Depth), warnings); err != nil {
			result.Status, result.Err = Failed, fmt.Errorf("write metadata sidecar: %w", err)
			return result
		}
		if err := finishTemp(jsonTemp); err != nil {
			result.Status, result.Err = Failed, fmt.Errorf("finish metadata sidecar: %w", err)
			return result
		}
	}
	if err := ctx.Err(); err != nil {
		result.Status, result.Err = Cancelled, err
		return result
	}
	exists, err = outputExists(item)
	if err != nil {
		result.Status, result.Err = Failed, err
		return result
	}
	if exists != "" && !cfg.Overwrite {
		result.Status, result.Err = Skipped, fmt.Errorf("destination appeared during conversion: %s", exists)
		return result
	}
	if err := ctx.Err(); err != nil {
		result.Status, result.Err = Cancelled, err
		return result
	}
	if err := publishTemp(pngTemp.Name(), item.Destination, cfg.Overwrite); err != nil {
		if errors.Is(err, os.ErrExist) && !cfg.Overwrite {
			result.Status, result.Err = Skipped, errors.New("destination appeared during conversion")
		} else {
			result.Status, result.Err = Failed, fmt.Errorf("publish PNG %s: %w", item.Destination, err)
		}
		return result
	}
	if jsonTemp != nil {
		if err := publishTemp(jsonTemp.Name(), item.Sidecar, cfg.Overwrite); err != nil {
			result.Status = Failed
			result.Err = fmt.Errorf("PNG published at %s, but metadata sidecar publication failed: %w", item.Destination, err)
			return result
		}
	}
	if len(result.Warnings) > 0 {
		result.Status = Degraded
	} else {
		result.Status = Converted
	}
	return result
}

// Decode returns validated sRGB/D65 pixels and the source metadata.
func Decode(ctx context.Context, source string, cfg Options) (*pcd.Result, error) {
	decoded, err := pcd.DecodeFile(ctx, source, pcd.Options{
		Resolution: cfg.Resolution, BitDepth: cfg.Depth, Strict: cfg.Strict,
		ColorSpace: pcd.SRGB, WhiteBalance: pcd.D65,
	})
	if err != nil {
		return nil, err
	}
	if decoded == nil || decoded.Image == nil {
		return nil, errors.New("decoder returned no image")
	}
	if decoded.ColorSpace != pcd.SRGB || decoded.WhiteBalance != pcd.D65 || decoded.BitDepth != cfg.Depth {
		return nil, fmt.Errorf("decoder returned unexpected output options: color=%v white-balance=%v depth=%d",
			decoded.ColorSpace, decoded.WhiteBalance, decoded.BitDepth)
	}
	if !imageHasDepth(decoded.Image, cfg.Depth) {
		return nil, fmt.Errorf("decoder returned an image type incompatible with %d-bit output", cfg.Depth)
	}
	if decoded.Image.Bounds().Empty() || decoded.Resolution < pcd.Base16 || decoded.Resolution > pcd.SixtyFourBase {
		return nil, errors.New("decoder returned invalid image dimensions or unresolved resolution")
	}
	return decoded, nil
}

// OutputImage converts filtered pixels to the selected PNG depth for review and export.
func OutputImage(ctx context.Context, src image.Image, depth pcd.BitDepth) (image.Image, error) {
	if imageHasDepth(src, depth) {
		return src, ctx.Err()
	}
	full, ok := src.(*image.NRGBA64)
	if !ok || full == nil || depth != pcd.Depth8 {
		return nil, errors.New("unsupported reviewed image or output depth")
	}
	b := src.Bounds()
	dst := image.NewNRGBA(b)
	for y := b.Min.Y; y < b.Max.Y; y++ {
		if err := ctx.Err(); err != nil {
			return nil, err
		}
		input := full.Pix[full.PixOffset(b.Min.X, y):]
		row := dst.Pix[dst.PixOffset(b.Min.X, y):][:b.Dx()*4]
		for i := range row {
			row[i] = input[i*2]
		}
	}
	return dst, ctx.Err()
}

func imageHasDepth(img image.Image, depth pcd.BitDepth) bool {
	switch depth {
	case pcd.Depth8:
		rgba, ok := img.(*image.NRGBA)
		return ok && rgba != nil
	case pcd.Depth16:
		rgba, ok := img.(*image.NRGBA64)
		return ok && rgba != nil
	default:
		return false
	}
}

func outputExists(item PlanItem) (string, error) {
	dirExists, err := checkOutputDirectory(filepath.Dir(item.Destination))
	if err != nil || !dirExists {
		return "", err
	}
	var existingPath string
	for _, path := range item.outputs() {
		if path == "" {
			continue
		}
		info, err := os.Lstat(path)
		if errors.Is(err, os.ErrNotExist) {
			continue
		}
		if err != nil {
			return "", fmt.Errorf("check destination %s: %w", path, err)
		}
		if !info.Mode().IsRegular() {
			return "", fmt.Errorf("destination is not a regular file: %s", path)
		}
		if existingPath == "" {
			existingPath = path
		}
	}
	return existingPath, nil
}

func createTemp(dir string) (*os.File, error) {
	file, err := os.CreateTemp(dir, ".pcdgopng-*")
	if err != nil {
		return nil, fmt.Errorf("create temporary output in %s: %w", dir, err)
	}
	return file, nil
}

func finishTemp(file *os.File) error {
	return errors.Join(file.Sync(), file.Close())
}

func removeTemp(file *os.File) error {
	if file == nil {
		return nil
	}
	_ = file.Close()
	if err := os.Remove(file.Name()); err != nil && !errors.Is(err, os.ErrNotExist) {
		return fmt.Errorf("remove temporary file %s: %w", file.Name(), err)
	}
	return nil
}

func publishTemp(tempPath, finalPath string, overwrite bool) error {
	if overwrite {
		if err := os.Rename(tempPath, finalPath); err != nil {
			return fmt.Errorf("rename into place: %w", err)
		}
		return nil
	}
	if err := os.Link(tempPath, finalPath); err == nil || errors.Is(err, os.ErrExist) {
		return err
	}
	source, err := os.Open(tempPath)
	if err != nil {
		return fmt.Errorf("open temporary output: %w", err)
	}
	destination, err := os.OpenFile(finalPath, os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0600)
	if err != nil {
		closeErr := source.Close()
		if closeErr != nil {
			return errors.Join(err, closeErr)
		}
		return err
	}
	_, copyErr := io.Copy(destination, source)
	sourceCloseErr := source.Close()
	destinationCloseErr := destination.Close()
	if err := errors.Join(copyErr, sourceCloseErr, destinationCloseErr); err != nil {
		removeErr := os.Remove(finalPath)
		if removeErr != nil && !errors.Is(removeErr, os.ErrNotExist) {
			return errors.Join(err, fmt.Errorf("remove incomplete output: %w", removeErr))
		}
		return err
	}
	return nil
}

func compressionLevel(mode string) png.CompressionLevel {
	switch mode {
	case "fast":
		return png.BestSpeed
	case "best":
		return png.BestCompression
	case "none":
		return png.NoCompression
	default:
		return png.DefaultCompression
	}
}
