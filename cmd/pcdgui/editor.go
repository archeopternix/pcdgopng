// SPDX-License-Identifier: GPL-2.0-only

package main

import (
	"context"
	"errors"
	"fmt"
	"image"
	"io"
	"os"
	"path/filepath"
	"strings"

	"github.com/archeopternix/pcd_decode_go"
	"github.com/archeopternix/pcdgopng/internal/convert"
	"github.com/archeopternix/pcdgopng/photoeditor"
	"github.com/gogpu/gogpu"
)

const maxPresetSize = 1 << 20

func (w *desktopWindow) loadPreset(ctx context.Context, directory string) (string, []byte, error) {
	paths, err := w.host.ShowOpenFileDialog(gogpu.FileDialogOptions{
		Title: "Load photo editor preset", InitialDirectory: directory,
		Filters: []gogpu.FileTypeFilter{{Name: "JSON preset", Extensions: []string{"*.json"}}},
	})
	if err != nil || len(paths) == 0 {
		return "", nil, err
	}
	if err := ctx.Err(); err != nil {
		return "", nil, err
	}
	file, err := os.Open(paths[0])
	if err != nil {
		return "", nil, err
	}
	data, readErr := io.ReadAll(io.LimitReader(file, maxPresetSize+1))
	if err := errors.Join(readErr, file.Close(), ctx.Err()); err != nil {
		return "", nil, err
	}
	if len(data) > maxPresetSize {
		return "", nil, errors.New("preset exceeds 1 MiB")
	}
	return filepath.Base(paths[0]), data, nil
}

func (w *desktopWindow) savePreset(ctx context.Context, directory string, data []byte) (string, error) {
	if len(data) > maxPresetSize {
		return "", errors.New("preset exceeds 1 MiB")
	}
	path, err := w.host.ShowSaveFileDialog(gogpu.FileDialogOptions{
		Title: "Save photo editor preset", InitialDirectory: directory, DefaultFilename: "Photo preset.json",
		Filters: []gogpu.FileTypeFilter{{Name: "JSON preset", Extensions: []string{"*.json"}}},
	})
	if err != nil || path == "" {
		return "", err
	}
	if !strings.EqualFold(filepath.Ext(path), ".json") {
		return "", errors.New("choose a preset filename ending in .json")
	}
	if err := ctx.Err(); err != nil {
		return "", err
	}
	file, err := os.CreateTemp(filepath.Dir(path), ".pcdgui-preset-*")
	if err != nil {
		return "", err
	}
	defer os.Remove(file.Name())
	_, writeErr := file.Write(data)
	if err := errors.Join(writeErr, file.Close(), ctx.Err()); err != nil {
		return "", err
	}
	// Use the exact path confirmed in the native save dialog.
	if err := os.Rename(file.Name(), path); err != nil {
		return "", err
	}
	return filepath.Base(path), nil
}

func loadEditorSource(ctx context.Context, row queueRow, opts convert.Options, full bool) (photoeditor.Source, error) {
	decode := opts
	decode.Depth = pcd.Depth16
	if !full && (opts.Resolution == pcd.Auto || opts.Resolution > pcd.Base) {
		decode.Resolution = pcd.Base
		decode.Strict = false
	}
	decoded, err := convert.Decode(ctx, row.source, decode)
	if err != nil {
		return photoeditor.Source{}, fmt.Errorf("decode image: %w", err)
	}
	src := photoeditor.Source{Image: decoded.Image, Scale: 1, Warnings: decoded.Warnings}
	if !full {
		target := opts.Resolution
		if target == pcd.Auto {
			target = decoded.Metadata.MaxResolution
			if decoded.Metadata.IPEAdvertised {
				target = pcd.SixtyFourBase
			}
		}
		// Native Photo CD levels double each linear dimension. Auto uses the
		// advertised level for preview; full review uses the resolved level.
		src.Scale = 1 / float64(int(1)<<max(0, int(target)-int(decoded.Resolution)))
		return src, nil
	}
	src.Prepare = func(ctx context.Context, img image.Image) (image.Image, error) {
		return convert.OutputImage(ctx, img, opts.Depth)
	}
	src.Export = func(ctx context.Context, review photoeditor.Review) (string, error) {
		destination, err := convert.ResolveDestination(opts.Destination)
		if err != nil {
			return "", err
		}
		items, err := convert.PlanBatch(ctx, []convert.Discovery{{Root: row.root, Files: []string{row.source}}},
			destination, opts.Metadata, opts.Overwrite)
		if err != nil {
			return "", err
		}
		if len(items) != 1 {
			return "", errors.New("no PNG output planned for this image")
		}
		result := convert.SaveEdited(ctx, items[0], opts, decoded, review.Image, review.Warnings)
		if err := errors.Join(result.Err, result.CleanupErr); err != nil {
			return "", err
		}
		_, detail := rowResult(result)
		return detail, nil
	}
	return src, nil
}
