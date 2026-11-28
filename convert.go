// SPDX-License-Identifier: GPL-2.0-only

package main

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

type job struct {
	source       string
	destination  string
	sidecar      string
	skipPath     string
	preflightErr error
}

func (j job) outputs() [2]string {
	return [2]string{j.destination, j.sidecar}
}

type jobStatus uint8

const (
	statusConverted jobStatus = iota
	statusDegraded
	statusSkipped
	statusFailed
	statusCancelled
)

type outcome struct {
	job        job
	status     jobStatus
	width      int
	height     int
	depth      pcd.BitDepth
	resolution pcd.Resolution
	warnings   []string
	err        error
	cleanupErr error
}

func convertJob(ctx context.Context, item job, cfg config) (result outcome) {
	result.job = item
	if err := ctx.Err(); err != nil {
		result.status, result.err = statusCancelled, err
		return result
	}
	if item.preflightErr != nil {
		result.status, result.err = statusFailed, item.preflightErr
		return result
	}
	if item.skipPath != "" {
		result.status, result.err = statusSkipped, fmt.Errorf("destination already exists: %s", item.skipPath)
		return result
	}
	exists, err := outputExists(item)
	if err != nil {
		result.status, result.err = statusFailed, err
		return result
	}
	if exists != "" && !cfg.overwrite {
		result.status, result.err = statusSkipped, fmt.Errorf("destination already exists: %s", exists)
		return result
	}

	decoded, err := pcd.DecodeFile(ctx, item.source, pcd.Options{
		Resolution:   cfg.resolution,
		BitDepth:     cfg.depth,
		ColorSpace:   pcd.SRGB,
		WhiteBalance: pcd.D65,
		Strict:       cfg.strict,
	})
	if err != nil {
		result.err = err
		if errors.Is(err, context.Canceled) || errors.Is(err, context.DeadlineExceeded) {
			result.status = statusCancelled
		} else {
			result.status = statusFailed
		}
		return result
	}
	if decoded == nil || decoded.Image == nil {
		result.status, result.err = statusFailed, errors.New("decoder returned no image")
		return result
	}
	if decoded.ColorSpace != pcd.SRGB || decoded.WhiteBalance != pcd.D65 || decoded.BitDepth != cfg.depth {
		result.status, result.err = statusFailed, fmt.Errorf("decoder returned unexpected output options: color=%v white-balance=%v depth=%d",
			decoded.ColorSpace, decoded.WhiteBalance, decoded.BitDepth)
		return result
	}
	if !imageHasDepth(decoded.Image, cfg.depth) {
		result.status, result.err = statusFailed, fmt.Errorf("decoder returned an image type incompatible with %d-bit output", cfg.depth)
		return result
	}
	bounds := decoded.Image.Bounds()
	if bounds.Empty() || decoded.Resolution < pcd.Base16 || decoded.Resolution > pcd.SixtyFourBase {
		result.status, result.err = statusFailed, errors.New("decoder returned invalid image dimensions or unresolved resolution")
		return result
	}
	result.width, result.height = bounds.Dx(), bounds.Dy()
	result.depth = decoded.BitDepth
	result.resolution = decoded.Resolution
	result.warnings = decoded.Warnings

	if err := ctx.Err(); err != nil {
		result.status, result.err = statusCancelled, err
		return result
	}
	dir := filepath.Dir(item.destination)
	if _, err := checkOutputDirectory(dir); err != nil {
		result.status, result.err = statusFailed, err
		return result
	}
	if err := os.MkdirAll(dir, 0755); err != nil {
		result.status, result.err = statusFailed, fmt.Errorf("create output directory: %w", err)
		if cfg.output == "" {
			result.err = fmt.Errorf("%w (use -o to choose a writable output directory)", result.err)
		}
		return result
	}
	if _, err := checkOutputDirectory(dir); err != nil {
		result.status, result.err = statusFailed, err
		return result
	}
	pngTemp, err := createTemp(dir)
	if err != nil {
		if cfg.output == "" {
			err = fmt.Errorf("%w (use -o to choose a writable output directory)", err)
		}
		result.status, result.err = statusFailed, err
		return result
	}
	var jsonTemp *os.File
	defer func() {
		result.cleanupErr = errors.Join(removeTemp(pngTemp), removeTemp(jsonTemp))
	}()
	warnings := metadataWarnings(item.source, decoded.Warnings)
	if err := encodePNG(ctx, pngTemp, decoded.Image, filepath.Base(item.source), decoded.Metadata,
		decoded.Resolution, int(decoded.BitDepth), warnings, cfg.compression); err != nil {
		if errors.Is(err, context.Canceled) {
			result.status, result.err = statusCancelled, err
		} else {
			result.status, result.err = statusFailed, fmt.Errorf("encode PNG: %w", err)
		}
		return result
	}
	if err := finishTemp(pngTemp); err != nil {
		result.status, result.err = statusFailed, fmt.Errorf("finish PNG: %w", err)
		return result
	}

	if item.sidecar != "" {
		jsonTemp, err = createTemp(dir)
		if err != nil {
			result.status, result.err = statusFailed, err
			return result
		}
		if err := writeJSONMetadata(jsonTemp, filepath.Base(item.source), filepath.Base(item.destination),
			decoded.Metadata, decoded.Resolution, bounds.Dx(), bounds.Dy(), int(decoded.BitDepth), warnings); err != nil {
			result.status, result.err = statusFailed, fmt.Errorf("write metadata sidecar: %w", err)
			return result
		}
		if err := finishTemp(jsonTemp); err != nil {
			result.status, result.err = statusFailed, fmt.Errorf("finish metadata sidecar: %w", err)
			return result
		}
	}
	if err := ctx.Err(); err != nil {
		result.status, result.err = statusCancelled, err
		return result
	}
	exists, err = outputExists(item)
	if err != nil {
		result.status, result.err = statusFailed, err
		return result
	}
	if exists != "" && !cfg.overwrite {
		result.status, result.err = statusSkipped, fmt.Errorf("destination appeared during conversion: %s", exists)
		return result
	}
	if err := ctx.Err(); err != nil {
		result.status, result.err = statusCancelled, err
		return result
	}
	if err := publishTemp(pngTemp.Name(), item.destination, cfg.overwrite); err != nil {
		if errors.Is(err, os.ErrExist) && !cfg.overwrite {
			result.status, result.err = statusSkipped, errors.New("destination appeared during conversion")
		} else {
			result.status, result.err = statusFailed, fmt.Errorf("publish PNG %s: %w", item.destination, err)
		}
		return result
	}
	if jsonTemp != nil {
		if err := publishTemp(jsonTemp.Name(), item.sidecar, cfg.overwrite); err != nil {
			result.status = statusFailed
			result.err = fmt.Errorf("PNG published at %s, but metadata sidecar publication failed: %w", item.destination, err)
			return result
		}
	}
	if len(result.warnings) > 0 {
		result.status = statusDegraded
	} else {
		result.status = statusConverted
	}
	return result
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

func outputExists(item job) (string, error) {
	dirExists, err := checkOutputDirectory(filepath.Dir(item.destination))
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

func formatOutcome(item outcome, verbose bool) string {
	source, destination := filepath.Base(item.job.source), filepath.Base(item.job.destination)
	if verbose {
		source, destination = item.job.source, item.job.destination
	}
	switch item.status {
	case statusConverted, statusDegraded:
		marker := "OK"
		if item.status == statusDegraded {
			marker = "WARN"
		}
		return fmt.Sprintf("%s %s -> %s %dx%d %s, %d-bit", marker, source, destination,
			item.width, item.height, item.resolution, item.depth)
	case statusSkipped:
		return fmt.Sprintf("SKIP %s -> %s: %v", source, destination, item.err)
	case statusCancelled:
		return fmt.Sprintf("CANCELLED %s: %v", source, item.err)
	default:
		return fmt.Sprintf("FAIL %s: %v", source, item.err)
	}
}

func printPlan(ctx context.Context, jobs []job, cfg config, stdout, stderr io.Writer) bool {
	failures := false
	for _, item := range jobs {
		if ctx.Err() != nil {
			break
		}
		switch {
		case item.preflightErr != nil:
			fmt.Fprintf(stderr, "FAIL %s: %v\n", item.source, item.preflightErr)
			failures = true
		case item.skipPath != "":
			fmt.Fprintf(stdout, "SKIP %s -> %s: destination exists: %s\n", item.source, item.destination, item.skipPath)
		default:
			fmt.Fprintf(stdout, "%s -> %s (PNG %d-bit, %s, %s)",
				item.source, item.destination, cfg.depth, cfg.resolution, cfg.compression)
			if item.sidecar != "" {
				fmt.Fprintf(stdout, "; sidecar %s", item.sidecar)
			}
			fmt.Fprintln(stdout)
		}
	}
	return failures
}
