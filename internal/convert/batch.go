// SPDX-License-Identifier: GPL-2.0-only

// Package convert discovers Photo CD images, plans their outputs, and converts them to PNG.
package convert

import (
	"context"
	"errors"
	"fmt"
	"path/filepath"
	"strings"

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

// DefaultOptions returns the initial settings for both front ends.
func DefaultOptions() Options {
	return Options{Resolution: pcd.Auto, Depth: pcd.Depth16, Workers: 2, Compression: "default"}
}

// Validate checks conversion settings independently of the destination.
func (o Options) Validate() error {
	if o.Resolution > pcd.SixtyFourBase {
		return fmt.Errorf("invalid resolution %v", o.Resolution)
	}
	if o.Depth != pcd.Depth8 && o.Depth != pcd.Depth16 {
		return fmt.Errorf("invalid depth %d: use 8 or 16", o.Depth)
	}
	if o.Workers < 1 || o.Workers > 32 {
		return errors.New("workers must be between 1 and 32")
	}
	switch o.Compression {
	case "default", "fast", "best", "none":
		return nil
	default:
		return fmt.Errorf("invalid compression %q", o.Compression)
	}
}

// WritableDestination checks an existing directory using the same temporary
// file operation as conversion. Dry runs use ResolveDestination alone.
func WritableDestination(path string) (string, error) {
	if strings.TrimSpace(path) == "" {
		return "", errors.New("choose a destination directory")
	}
	root, err := ResolveDestination(path)
	if err != nil {
		return "", err
	}
	f, err := createTemp(root)
	if err != nil {
		return "", err
	}
	return root, removeTemp(f)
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

// ProcessWithStart reports starts and results serially. Cancellation stops
// dispatch while files already assigned to workers finish normally.
func ProcessWithStart(ctx context.Context, jobs []PlanItem, opts Options, started func(PlanItem), report func(ItemResult, Summary)) Summary {
	work := make(chan PlanItem)
	defer close(work)
	results := make(chan ItemResult)
	activeCtx := context.WithoutCancel(ctx)
	for range min(max(1, opts.Workers), len(jobs)) {
		go func() {
			for item := range work {
				results <- convertJob(activeCtx, item, opts)
			}
		}()
	}
	summary := Summary{NotStarted: len(jobs)}
	active := 0
	for len(jobs) > 0 || active > 0 {
		var send chan PlanItem
		var next PlanItem
		var stop <-chan struct{}
		if len(jobs) > 0 && ctx.Err() == nil {
			send, next, stop = work, jobs[0], ctx.Done()
		} else if active == 0 {
			break
		}
		var result ItemResult
		select {
		case <-stop:
			continue
		case send <- next:
			jobs = jobs[1:]
			active++
			if started != nil {
				started(next)
			}
			continue
		case result = <-results:
			active--
		}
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
