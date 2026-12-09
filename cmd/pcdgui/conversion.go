// SPDX-License-Identifier: GPL-2.0-only

package main

import (
	"context"
	"errors"
	"fmt"
	"strings"

	"github.com/archeopternix/pcdgopng/internal/convert"
)

type queueRow struct {
	source, root   string
	status, detail string
}

func runConversion(ctx context.Context, discoveries []convert.Discovery, opts convert.Options, started func(convert.PlanItem), report func(convert.ItemResult, convert.Summary), updateStatus func(string)) (string, error) {
	destination, err := convert.ResolveDestination(opts.Destination)
	if err != nil {
		return "", err
	}
	items, err := convert.PlanBatch(ctx, discoveries, destination, opts.Metadata, opts.Overwrite)
	if err != nil {
		return "", err
	}
	updateStatus(fmt.Sprintf("Converting %d images…", len(items)))
	counts := convert.ProcessWithStart(ctx, items, opts, started, report)
	return fmt.Sprintf("Converted %d (warnings %d) | Skipped %d | Failed %d | Cancelled %d | Not started %d | Cleanup errors %d",
		counts.Converted, counts.Degraded, counts.Skipped, counts.Failed, counts.Cancelled, counts.NotStarted, counts.CleanupFailed), nil
}

func rowResult(result convert.ItemResult) (string, string) {
	status := "ok"
	switch {
	case result.CleanupErr != nil || result.Status == convert.Failed:
		status = "failed"
	case result.Status == convert.Cancelled:
		status = "-"
	}
	var details []string
	if err := errors.Join(result.Err, result.CleanupErr); err != nil {
		details = append(details, err.Error())
	} else if result.Item.Destination != "" {
		details = append(details, result.Item.Destination)
	}
	details = append(details, result.Warnings...)
	return status, strings.Join(details, " | ")
}
