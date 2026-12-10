// SPDX-License-Identifier: GPL-2.0-only

package main

import (
	"context"
	"errors"
	"fmt"
	"image"

	"github.com/archeopternix/pcd_decode_go"
	"github.com/archeopternix/pcdgopng/internal/convert"
	"github.com/archeopternix/pcdgopng/photoeditor"
)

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
