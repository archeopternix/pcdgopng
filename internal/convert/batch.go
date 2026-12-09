// SPDX-License-Identifier: GPL-2.0-only

// Package convert discovers Photo CD images, plans their outputs, and converts them to PNG.
package convert

import (
	"context"
	"fmt"
	"path/filepath"
	"sync"

	"github.com/archeopternix/pcd_decode_go"
)

// Options controls the output and concurrency of a conversion.
type Options struct {
	Destination                 string
	Resolution                  pcd.Resolution
	Depth                       pcd.BitDepth
	Workers                     int
	Metadata, Strict, Overwrite bool
	Compression                 string
}

// Summary counts outcomes. Degraded is included in Converted.
type Summary struct {
	Converted, Degraded, Skipped, Failed int
	Cancelled, NotStarted, CleanupFailed int
}

// ResolveDestination resolves and checks a user-selected output directory without creating it.
func ResolveDestination(path string) (string, error) {
	root, err := filepath.Abs(path)
	if err != nil {
		return "", fmt.Errorf("resolve output directory: %w", err)
	}
	if _, err := checkOutputDirectory(root); err != nil {
		return "", fmt.Errorf("output: %w", err)
	}
	return root, nil
}

// Process converts planned items and reports completed results serially until all workers finish.
func Process(ctx context.Context, jobs []PlanItem, opts Options, report func(ItemResult, Summary)) Summary {
	return ProcessWithStart(ctx, jobs, opts, nil, report)
}

// ProcessWithStart also calls started from each worker before processing an item.
func ProcessWithStart(ctx context.Context, jobs []PlanItem, opts Options, started func(PlanItem), report func(ItemResult, Summary)) Summary {
	work := make(chan PlanItem)
	workers := min(max(1, opts.Workers), len(jobs))
	results := make(chan ItemResult, workers)
	var wg sync.WaitGroup
	for range workers {
		wg.Go(func() {
			for item := range work {
				if started != nil && ctx.Err() == nil {
					started(item)
				}
				results <- convertJob(ctx, item, opts)
			}
		})
	}
	go func() {
		defer close(work)
		for _, item := range jobs {
			if ctx.Err() != nil {
				return
			}
			select {
			case work <- item:
			case <-ctx.Done():
				return
			}
		}
	}()
	go func() {
		wg.Wait()
		close(results)
	}()

	summary := Summary{NotStarted: len(jobs)}
	for result := range results {
		summary.NotStarted--
		switch result.Status {
		case Converted:
			summary.Converted++
		case Degraded:
			summary.Converted++
			summary.Degraded++
		case Skipped:
			summary.Skipped++
		case Failed:
			summary.Failed++
		case Cancelled:
			summary.Cancelled++
		}
		if result.CleanupErr != nil {
			summary.CleanupFailed++
		}
		if report != nil {
			report(result, summary)
		}
	}
	return summary
}
