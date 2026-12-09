// SPDX-License-Identifier: GPL-2.0-only

package main

import (
	"context"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"runtime/debug"
	"strings"
	"time"

	yui "github.com/archeopternix/goyui"
	"github.com/archeopternix/pcdgopng/internal/convert"
)

type runLog struct {
	reader *os.File
	writer *os.File
	err    error
	recent [5]string
	lines  int
}

type runDisplay struct {
	status, logStatus, failurePreview yui.Value[string]
	post                              func(func())
	mountLog                          func()
	setScanning                       func(bool)
}

func (l *runLog) open(destination string) error {
	root, err := os.UserConfigDir()
	if err != nil {
		return err
	}
	dir := filepath.Join(root, "pcdgui", "logs")
	rel, err := filepath.Rel(destination, dir)
	if err == nil && rel != ".." && !strings.HasPrefix(rel, ".."+string(filepath.Separator)) {
		return errors.New("the log directory is inside the conversion destination")
	}
	if err := os.MkdirAll(dir, 0700); err != nil {
		return err
	}
	l.writer, err = os.CreateTemp(dir, time.Now().Format("20060102-150405")+"-*.log")
	if err != nil {
		return err
	}
	l.reader, err = os.Open(l.writer.Name())
	return err
}

func (l *runLog) closeReader() {
	if l != nil && l.reader != nil {
		_ = l.reader.Close()
	}
}

func (l *runLog) line(format string, args ...any) {
	line := fmt.Sprintf(format, args...)
	l.recent[l.lines%len(l.recent)] = line
	l.lines++
	if l.writer != nil {
		if _, err := fmt.Fprintln(l.writer, line); l.err == nil {
			l.err = err
		}
	}
}

func (l *runLog) preview() string {
	var preview strings.Builder
	for i := max(0, l.lines-len(l.recent)); i < l.lines; i++ {
		fmt.Fprintln(&preview, l.recent[i%len(l.recent)])
	}
	return strings.TrimSuffix(preview.String(), "\n")
}

func runConversion(ctx, windowCtx context.Context, task *yui.JobRun, input string, opts convert.Options, log *runLog, view runDisplay) (runErr error) {
	mode := "Convert"
	if task.Mode() == yui.Simulate {
		mode = "Dry run"
	}
	summary := ""
	defer func() {
		if summary == "" {
			summary = mode + " stopped before processing the planned items."
		}
		if runErr != nil {
			log.line("Result: %v", runErr)
		}
		if log.writer != nil {
			log.err = errors.Join(log.err, log.writer.Close())
		}
		view.post(func() {
			view.setScanning(false)
			view.status.Set(summary)
			if log.err != nil {
				view.logStatus.Set(fmt.Sprintf("Log unavailable or incomplete: %v", log.err))
				view.failurePreview.Set(log.preview())
			}
		})
	}()

	destination, err := convert.ResolveDestination(opts.Destination)
	if err != nil {
		log.err = errors.New("destination validation failed before the log was opened")
		return err
	}
	log.err = log.open(destination)
	if log.err == nil {
		view.post(func() {
			view.logStatus.Set(log.reader.Name())
			view.mountLog()
		})
	} else {
		message := fmt.Sprintf("Log unavailable: %v", log.err)
		view.post(func() { view.logStatus.Set(message) })
	}
	log.line("%s — %s", mode, time.Now().Format(time.RFC3339))
	log.line("Source: %s", input)
	log.line("Destination: %s", destination)
	log.line("Resolution: %s | Depth: %d | Workers: %d | Compression: %s | Sidecar: %t | Strict: %t | Overwrite: %t",
		opts.Resolution, opts.Depth, opts.Workers, opts.Compression, opts.Metadata, opts.Strict, opts.Overwrite)
	if build, ok := debug.ReadBuildInfo(); ok {
		for _, dep := range build.Deps {
			if dep.Path == "github.com/archeopternix/pcd_decode_go" {
				log.line("Decoder: %s", dep.Version)
				break
			}
		}
	}

	view.post(func() { view.status.Set("Discovering PCD images…") })
	found, walkErrors, err := convert.Discover(ctx, input, destination)
	for _, issue := range walkErrors {
		log.line("Discovery: %v", issue)
	}
	if ctx.Err() != nil {
		return ctx.Err()
	}
	if err != nil {
		return err
	}
	if len(found.Files) == 0 {
		return errors.New("no PCD images found")
	}

	view.post(func() { view.status.Set("Planning output paths…") })
	items, err := convert.Plan(ctx, found, destination, opts.Metadata, opts.Overwrite)
	if err != nil {
		return err
	}
	total := len(items)
	view.post(func() {
		view.setScanning(false)
		if task.Mode() == yui.Simulate {
			view.status.Set(fmt.Sprintf("Reporting %d planned paths…", total))
		} else {
			view.status.Set(fmt.Sprintf("Converting %d images…", total))
		}
	})
	if task.Mode() == yui.Simulate {
		planned, skipped, conflicts := 0, 0, 0
		for i, item := range items {
			if ctx.Err() != nil {
				break
			}
			switch {
			case item.PreflightErr != nil:
				conflicts++
				log.line("FAIL %s: %v", item.Source, item.PreflightErr)
			case item.SkipPath != "":
				skipped++
				log.line("SKIP %s → %s: destination exists: %s", item.Source, item.Destination, item.SkipPath)
			default:
				planned++
				log.line("PLAN %s → %s", item.Source, item.Destination)
				if item.Sidecar != "" {
					log.line("     Sidecar: %s", item.Sidecar)
				}
			}
			_ = task.ReportProgress(ctx, float64(i+1)/float64(total))
		}
		summary = fmt.Sprintf("Planned %d | Skipped %d | Conflicts %d | Not reported %d | Discovery errors %d",
			planned, skipped, conflicts, total-planned-skipped-conflicts, len(walkErrors))
		if conflicts != 0 {
			runErr = errors.New("output planning found conflicts")
		}
	} else {
		counts := convert.Process(ctx, items, opts, func(result convert.ItemResult, counts convert.Summary) {
			switch result.Status {
			case convert.Converted, convert.Degraded:
				marker := "OK"
				if result.Status == convert.Degraded {
					marker = "WARN"
				}
				log.line("%s %s → %s (%d×%d, %s, %d-bit)", marker, result.Item.Source, result.Item.Destination,
					result.Width, result.Height, result.Resolution, result.Depth)
			case convert.Skipped:
				log.line("SKIP %s → %s: %v", result.Item.Source, result.Item.Destination, result.Err)
			case convert.Cancelled:
				log.line("CANCELLED %s: %v", result.Item.Source, result.Err)
			case convert.Failed:
				log.line("FAIL %s: %v", result.Item.Source, result.Err)
			}
			for _, warning := range result.Warnings {
				log.line("Warning %s: %s", result.Item.Source, warning)
			}
			if result.CleanupErr != nil {
				log.line("Cleanup %s: %v", result.Item.Source, result.CleanupErr)
			}
			_ = task.ReportProgress(ctx, float64(total-counts.NotStarted)/float64(total))
		})
		// Publish the final count even if cancellation stopped live updates.
		_ = task.ReportProgress(windowCtx, float64(total-counts.NotStarted)/float64(total))
		summary = fmt.Sprintf("Converted %d (warnings %d) | Skipped %d | Failed %d | Cancelled %d | Not started %d | Cleanup errors %d | Discovery errors %d",
			counts.Converted, counts.Degraded, counts.Skipped, counts.Failed, counts.Cancelled, counts.NotStarted, counts.CleanupFailed, len(walkErrors))
		if counts.Failed != 0 || counts.CleanupFailed != 0 {
			runErr = errors.New("conversion or cleanup failed")
		}
	}
	log.line("%s", summary)
	if len(walkErrors) != 0 {
		runErr = errors.Join(runErr, errors.New("some source paths could not be read"))
	}
	return errors.Join(runErr, ctx.Err())
}
