// SPDX-License-Identifier: GPL-2.0-only

package main

import (
	"context"
	"errors"
	"flag"
	"fmt"
	"io"
	"os"
	"os/signal"
	"path/filepath"
	"runtime/debug"
	"strings"
	"sync"
	"syscall"
	"time"

	"github.com/archeopternix/pcd_decode_go"
)

var version = "dev"

type config struct {
	output      string
	resolution  pcd.Resolution
	depth       pcd.BitDepth
	workers     int
	metadata    bool
	info        bool
	strict      bool
	overwrite   bool
	dryRun      bool
	verbose     bool
	compression string
	showVersion bool
}

func main() {
	os.Exit(run(os.Args[1:], os.Stdout, os.Stderr))
}

func run(args []string, stdout, stderr io.Writer) int {
	cfg, input, err := parseFlags(args, stderr)
	if errors.Is(err, flag.ErrHelp) {
		return 0
	}
	if err != nil {
		fmt.Fprintln(stderr, err)
		return 2
	}
	if cfg.showVersion {
		appVersion, decoderVersion := version, ""
		if info, ok := debug.ReadBuildInfo(); ok {
			if appVersion == "dev" && info.Main.Version != "" && info.Main.Version != "(devel)" {
				appVersion = info.Main.Version
			}
			for _, dep := range info.Deps {
				if dep.Path == "github.com/archeopternix/pcd_decode_go" {
					decoderVersion = dep.Version
					break
				}
			}
		}
		fmt.Fprintf(stdout, "pcdgopng %s", appVersion)
		if decoderVersion != "" {
			fmt.Fprintf(stdout, " (pcd_decode_go %s)", decoderVersion)
		}
		fmt.Fprintln(stdout)
		return 0
	}

	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()
	outputRoot := ""
	if !cfg.info && cfg.output != "" {
		outputRoot, err = filepath.Abs(cfg.output)
		if err != nil {
			fmt.Fprintf(stderr, "pcdgopng: resolve output directory: %v\n", err)
			return 1
		}
		if _, err := checkOutputDirectory(outputRoot); err != nil {
			fmt.Fprintf(stderr, "pcdgopng: output: %v\n", err)
			return 1
		}
	}
	discovered, discoveryErrors, err := discover(ctx, input, outputRoot)
	if ctx.Err() != nil {
		fmt.Fprintln(stderr, "pcdgopng: interrupted during discovery")
		return 130
	}
	if err != nil {
		fmt.Fprintf(stderr, "pcdgopng: %v\n", err)
		return 1
	}
	for _, err := range discoveryErrors {
		fmt.Fprintf(stderr, "pcdgopng: discovery: %v\n", err)
	}
	if len(discovered.files) == 0 {
		fmt.Fprintln(stderr, "pcdgopng: no PCD images found")
		return 1
	}

	if cfg.info {
		failures := printInfo(ctx, discovered.files, stdout, stderr)
		if ctx.Err() != nil {
			fmt.Fprintln(stderr, "pcdgopng: interrupted while reading metadata")
			return 130
		}
		if failures || len(discoveryErrors) != 0 {
			return 1
		}
		return 0
	}

	if outputRoot == "" {
		outputRoot = discovered.defaultOutput
	}
	jobs, err := planJobs(ctx, discovered, outputRoot, cfg.metadata, cfg.overwrite)
	if err != nil {
		fmt.Fprintln(stderr, "pcdgopng: interrupted during output planning")
		return 130
	}
	if cfg.dryRun {
		failures := printPlan(ctx, jobs, cfg, stdout, stderr)
		if ctx.Err() != nil {
			fmt.Fprintln(stderr, "pcdgopng: interrupted while printing the plan")
			return 130
		}
		if failures || len(discoveryErrors) != 0 {
			return 1
		}
		return 0
	}

	if cfg.verbose {
		fmt.Fprintf(stderr, "Found %d image(s) in %s\nOutput directory: %s\n", len(jobs), discovered.root, outputRoot)
	}
	return processJobs(ctx, jobs, cfg, stdout, stderr, len(discoveryErrors) != 0)
}

func parseFlags(args []string, stderr io.Writer) (config, string, error) {
	var cfg config
	fs := flag.NewFlagSet("pcdgopng", flag.ContinueOnError)
	fs.SetOutput(io.Discard)
	fs.StringVar(&cfg.output, "o", "", "destination directory")
	resolution := fs.String("resolution", "auto", "auto, base/16, base/4, base, 4base, 16base, or 64base")
	depth := fs.Int("depth", 16, "PNG bit depth: 8 or 16")
	fs.IntVar(&cfg.workers, "workers", 2, "parallel workers (1-32)")
	fs.BoolVar(&cfg.metadata, "metadata", false, "write a JSON metadata sidecar")
	fs.BoolVar(&cfg.info, "info", false, "show header metadata without decoding pixels")
	fs.BoolVar(&cfg.strict, "strict", false, "fail instead of using incomplete/fallback data")
	fs.BoolVar(&cfg.overwrite, "overwrite", false, "replace existing destination files")
	fs.BoolVar(&cfg.dryRun, "dry-run", false, "show planned paths without decoding or writing")
	fs.BoolVar(&cfg.verbose, "verbose", false, "show full paths and batch details")
	fs.StringVar(&cfg.compression, "compression", "default", "PNG compression: default, fast, best, or none")
	fs.BoolVar(&cfg.showVersion, "version", false, "print version and exit")
	fs.Usage = func() {
		fs.SetOutput(stderr)
		fmt.Fprintln(stderr, "Usage: pcdgopng [options] input")
		fs.PrintDefaults()
		fmt.Fprintln(stderr, "Flags must precede the positional input. -info and -dry-run are mutually exclusive.")
		fmt.Fprintln(stderr, "Info mode ignores output and conversion settings.")
	}
	if err := fs.Parse(args); err != nil {
		return cfg, "", err
	}
	resolutions := map[string]pcd.Resolution{
		"auto": pcd.Auto, "base/16": pcd.Base16, "base/4": pcd.Base4,
		"base": pcd.Base, "4base": pcd.FourBase, "16base": pcd.SixteenBase,
		"64base": pcd.SixtyFourBase,
	}
	var ok bool
	cfg.resolution, ok = resolutions[strings.ToLower(*resolution)]
	if !ok {
		return cfg, "", fmt.Errorf("invalid resolution %q", *resolution)
	}
	if *depth != 8 && *depth != 16 {
		return cfg, "", fmt.Errorf("invalid depth %d: use 8 or 16", *depth)
	}
	cfg.depth = pcd.BitDepth(*depth)
	if cfg.workers < 1 || cfg.workers > 32 {
		return cfg, "", errors.New("workers must be between 1 and 32")
	}
	switch cfg.compression {
	case "default", "fast", "best", "none":
	default:
		return cfg, "", fmt.Errorf("invalid compression %q", cfg.compression)
	}
	if cfg.showVersion {
		if fs.NArg() != 0 || cfg.info || cfg.dryRun {
			return cfg, "", errors.New("-version cannot be combined with an input, -info, or -dry-run")
		}
		return cfg, "", nil
	}
	if fs.NArg() != 1 || fs.Arg(0) == "" {
		return cfg, "", errors.New("exactly one input path is required (use -h for help)")
	}
	if cfg.info && cfg.dryRun {
		return cfg, "", errors.New("-info and -dry-run cannot be combined")
	}
	return cfg, fs.Arg(0), nil
}

func printInfo(ctx context.Context, files []string, stdout, stderr io.Writer) bool {
	failed := false
	for _, path := range files {
		if ctx.Err() != nil {
			break
		}
		file, err := os.Open(path)
		if err == nil {
			var metadata pcd.Metadata
			metadata, err = pcd.ReadMetadata(file)
			closeErr := file.Close()
			if err == nil {
				err = closeErr
			}
			if err == nil {
				fmt.Fprintf(stdout, "%s\n", path)
				printMetadata(stdout, metadata)
				continue
			}
		}
		failed = true
		fmt.Fprintf(stderr, "pcdgopng: info %s: %v\n", path, err)
	}
	return failed
}

func printMetadata(w io.Writer, m pcd.Metadata) {
	fmt.Fprintf(w, "  Advertised internal resolution: %s (%dx%d)\n", m.MaxResolution, m.Width, m.Height)
	fmt.Fprintf(w, "  Original orientation: %d\n", m.Orientation)
	writeMetadataLine(w, "Scan time", formatTime(m.ScanTime))
	writeMetadataLine(w, "Modification time", formatTime(m.ModificationTime))
	writeMetadataLine(w, "Medium", m.Medium)
	writeMetadataLine(w, "Product identity", m.ProductIdentity)
	writeMetadataLine(w, "Film", m.Film)
	if m.FilmTermNumber != 0 {
		fmt.Fprintf(w, "  Film codes: term %d, product %d, generation %d\n", m.FilmTermNumber, m.ProductCode, m.GenerationCode)
	}
	writeMetadataLine(w, "Scanner", strings.TrimSpace(m.ScannerVendor+" "+m.ScannerProduct))
	writeMetadataLine(w, "Scanner serial", m.ScannerSerial)
	writeMetadataLine(w, "Scanner firmware", m.ScannerFirmware)
	writeMetadataLine(w, "Scanner firmware date", m.ScannerFirmwareDate)
	if m.ScannerPixelSize > 0 {
		fmt.Fprintf(w, "  Scanner pixel size: %g um\n", m.ScannerPixelSize)
	}
	writeMetadataLine(w, "Workstation vendor", m.WorkstationVendor)
	writeMetadataLine(w, "Photo finisher", m.PhotoFinisher)
	writeMetadataLine(w, "SBA", strings.TrimSpace(m.SBASignature+" "+m.SBARevision+" "+m.SBACommand))
	if m.CopyrightStatus != 0 {
		fmt.Fprintf(w, "  Copyright status: %d\n", m.CopyrightStatus)
	}
	writeMetadataLine(w, "Copyright file", m.CopyrightFile)
	if m.IPEAdvertised {
		writeMetadataLine(w, "IPE advertised", "yes (not verified by header read)")
	}
	writeMetadataLine(w, "Specification version", m.SpecificationVersion)
	writeMetadataLine(w, "Authoring version", m.AuthoringVersion)
	if m.CompressionClass != 0 {
		fmt.Fprintf(w, "  Compression class: %d\n", m.CompressionClass)
	}
}

func writeMetadataLine(w io.Writer, name, value string) {
	if value != "" {
		fmt.Fprintf(w, "  %s: %s\n", name, value)
	}
}

func formatTime(value time.Time) string {
	if value.IsZero() {
		return ""
	}
	return value.UTC().Format(time.RFC3339)
}

func processJobs(ctx context.Context, jobs []job, cfg config, stdout, stderr io.Writer, discoveryFailed bool) int {
	work := make(chan job)
	workers := min(cfg.workers, len(jobs))
	results := make(chan outcome, workers)
	var wg sync.WaitGroup
	for i := 0; i < workers; i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			for item := range work {
				results <- convertJob(ctx, item, cfg)
			}
		}()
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

	converted, degraded, skipped, failed := 0, 0, 0, 0
	cleanupFailed := false
	for result := range results {
		switch result.status {
		case statusConverted:
			converted++
		case statusDegraded:
			converted++
			degraded++
		case statusSkipped:
			skipped++
		case statusFailed:
			failed++
		}
		line := formatOutcome(result, cfg.verbose)
		if result.status == statusFailed || result.status == statusCancelled {
			fmt.Fprintln(stderr, line)
		} else {
			fmt.Fprintln(stdout, line)
		}
		for _, warning := range result.warnings {
			fmt.Fprintf(stderr, "pcdgopng: warning %s: %s\n", result.job.source, warning)
		}
		if result.cleanupErr != nil {
			cleanupFailed = true
			fmt.Fprintf(stderr, "pcdgopng: cleanup %s: %v\n", result.job.source, result.cleanupErr)
		}
	}
	cancelled := len(jobs) - converted - skipped - failed
	fmt.Fprintf(stdout, "Converted: %d (degraded: %d)\nSkipped: %d\nFailed: %d\nCancelled/not started: %d\n",
		converted, degraded, skipped, failed, cancelled)
	if ctx.Err() != nil {
		return 130
	}
	if failed != 0 || discoveryFailed || cleanupFailed {
		return 1
	}
	return 0
}
