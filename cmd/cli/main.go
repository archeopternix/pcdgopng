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
	"syscall"

	"github.com/archeopternix/pcd_decode_go"
	"github.com/archeopternix/pcdgopng/internal/convert"
)

var version = "dev"

type config struct {
	convert.Options
	info, dryRun, verbose, showVersion bool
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
	if !cfg.info && cfg.Destination != "" {
		outputRoot, err = convert.ResolveDestination(cfg.Destination)
		if err != nil {
			fmt.Fprintf(stderr, "pcdgopng: %v\n", err)
			return 1
		}
	}
	discovered, discoveryErrors, err := convert.Discover(ctx, input, outputRoot)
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
	if len(discovered.Files) == 0 {
		fmt.Fprintln(stderr, "pcdgopng: no PCD images found")
		return 1
	}

	if cfg.info {
		failures := printInfo(ctx, discovered.Files, stdout, stderr)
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
		outputRoot = discovered.DefaultOutput
	}
	jobs, err := convert.Plan(ctx, discovered, outputRoot, cfg.Metadata, cfg.Overwrite)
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
		fmt.Fprintf(stderr, "Found %d image(s) in %s\nOutput directory: %s\n", len(jobs), discovered.Root, outputRoot)
	}
	summary := convert.Process(ctx, jobs, cfg.Options, func(result convert.ItemResult, _ convert.Summary) {
		printOutcome(result, cfg.verbose, stdout, stderr)
	})
	fmt.Fprintf(stdout, "Converted: %d (degraded: %d)\nSkipped: %d\nFailed: %d\nCancelled/not started: %d\n",
		summary.Converted, summary.Degraded, summary.Skipped, summary.Failed, summary.Cancelled+summary.NotStarted)
	if ctx.Err() != nil {
		return 130
	}
	if summary.Failed != 0 || len(discoveryErrors) != 0 || summary.CleanupFailed != 0 {
		return 1
	}
	return 0
}

func parseFlags(args []string, stderr io.Writer) (config, string, error) {
	var cfg config
	fs := flag.NewFlagSet("pcdgopng", flag.ContinueOnError)
	fs.SetOutput(io.Discard)
	fs.StringVar(&cfg.Destination, "o", "", "destination directory")
	resolution := fs.String("resolution", "auto", "auto, base/16, base/4, base, 4base, 16base, or 64base")
	depth := fs.Int("depth", 16, "PNG bit depth: 8 or 16")
	fs.IntVar(&cfg.Workers, "workers", 2, "parallel workers (1-32)")
	fs.BoolVar(&cfg.Metadata, "metadata", false, "write a JSON metadata sidecar")
	fs.BoolVar(&cfg.info, "info", false, "show header metadata without decoding pixels")
	fs.BoolVar(&cfg.Strict, "strict", false, "fail instead of using incomplete/fallback data")
	fs.BoolVar(&cfg.Overwrite, "overwrite", false, "replace existing destination files")
	fs.BoolVar(&cfg.dryRun, "dry-run", false, "show planned paths without decoding or writing")
	fs.BoolVar(&cfg.verbose, "verbose", false, "show full paths and batch details")
	fs.StringVar(&cfg.Compression, "compression", "default", "PNG compression: default, fast, best, or none")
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
	cfg.Resolution, ok = resolutions[strings.ToLower(*resolution)]
	if !ok {
		return cfg, "", fmt.Errorf("invalid resolution %q", *resolution)
	}
	if *depth != 8 && *depth != 16 {
		return cfg, "", fmt.Errorf("invalid depth %d: use 8 or 16", *depth)
	}
	cfg.Depth = pcd.BitDepth(*depth)
	if cfg.Workers < 1 || cfg.Workers > 32 {
		return cfg, "", errors.New("workers must be between 1 and 32")
	}
	switch cfg.Compression {
	case "default", "fast", "best", "none":
	default:
		return cfg, "", fmt.Errorf("invalid compression %q", cfg.Compression)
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
	writeMetadataLine(w, "Scan time", convert.FormatTime(m.ScanTime))
	writeMetadataLine(w, "Modification time", convert.FormatTime(m.ModificationTime))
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

func formatOutcome(item convert.ItemResult, verbose bool) string {
	source, destination := filepath.Base(item.Item.Source), filepath.Base(item.Item.Destination)
	if verbose {
		source, destination = item.Item.Source, item.Item.Destination
	}
	switch item.Status {
	case convert.Converted, convert.Degraded:
		marker := "OK"
		if item.Status == convert.Degraded {
			marker = "WARN"
		}
		return fmt.Sprintf("%s %s -> %s %dx%d %s, %d-bit", marker, source, destination,
			item.Width, item.Height, item.Resolution, item.Depth)
	case convert.Skipped:
		return fmt.Sprintf("SKIP %s -> %s: %v", source, destination, item.Err)
	case convert.Cancelled:
		return fmt.Sprintf("CANCELLED %s: %v", source, item.Err)
	default:
		return fmt.Sprintf("FAIL %s: %v", source, item.Err)
	}
}

func printPlan(ctx context.Context, jobs []convert.PlanItem, cfg config, stdout, stderr io.Writer) bool {
	failures := false
	for _, item := range jobs {
		if ctx.Err() != nil {
			break
		}
		switch {
		case item.PreflightErr != nil:
			fmt.Fprintf(stderr, "FAIL %s: %v\n", item.Source, item.PreflightErr)
			failures = true
		case item.SkipPath != "":
			fmt.Fprintf(stdout, "SKIP %s -> %s: destination exists: %s\n", item.Source, item.Destination, item.SkipPath)
		default:
			fmt.Fprintf(stdout, "%s -> %s (PNG %d-bit, %s, %s)",
				item.Source, item.Destination, cfg.Depth, cfg.Resolution, cfg.Compression)
			if item.Sidecar != "" {
				fmt.Fprintf(stdout, "; sidecar %s", item.Sidecar)
			}
			fmt.Fprintln(stdout)
		}
	}
	return failures
}

func printOutcome(result convert.ItemResult, verbose bool, stdout, stderr io.Writer) {
	line := formatOutcome(result, verbose)
	if result.Status == convert.Failed || result.Status == convert.Cancelled {
		fmt.Fprintln(stderr, line)
	} else {
		fmt.Fprintln(stdout, line)
	}
	for _, warning := range result.Warnings {
		fmt.Fprintf(stderr, "pcdgopng: warning %s: %s\n", result.Item.Source, warning)
	}
	if result.CleanupErr != nil {
		fmt.Fprintf(stderr, "pcdgopng: cleanup %s: %v\n", result.Item.Source, result.CleanupErr)
	}
}
