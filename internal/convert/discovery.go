// SPDX-License-Identifier: GPL-2.0-only

package convert

import (
	"context"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"unicode"
)

// Discovery holds source files and the roots used to plan their output paths.
type Discovery struct {
	Root          string
	DefaultOutput string
	Files         []string
}

// Discover finds images, returning recoverable walk errors separately.
func Discover(ctx context.Context, input, output string) (Discovery, []error, error) {
	absolute, err := filepath.Abs(input)
	if err != nil {
		return Discovery{}, nil, fmt.Errorf("resolve input path: %w", err)
	}
	absolute = filepath.Clean(absolute)
	info, err := os.Lstat(absolute)
	if err != nil {
		return Discovery{}, nil, fmt.Errorf("stat input %q: %w", input, err)
	}
	if info.Mode()&os.ModeSymlink != 0 {
		return Discovery{}, nil, errors.New("symbolic-link input is not supported")
	}
	if info.Mode().IsRegular() {
		if !isPCD(absolute) {
			return Discovery{}, nil, fmt.Errorf("input is not a .pcd file: %s", absolute)
		}
		if isOverview(absolute) {
			return Discovery{}, nil, errors.New("OVERVIEW.PCD is not an individual image")
		}
		return Discovery{Root: filepath.Dir(absolute), DefaultOutput: filepath.Dir(absolute), Files: []string{absolute}}, nil, nil
	}
	if !info.IsDir() {
		return Discovery{}, nil, fmt.Errorf("unsupported input type: %s", absolute)
	}

	if !isProperDescendant(absolute, output) {
		output = ""
	}
	searchRoot, err := conventionalImageDirectory(absolute, output)
	if err != nil {
		return Discovery{}, nil, err
	}
	if searchRoot == "" {
		searchRoot = absolute
	}
	var files []string
	var walkErrors []error
	err = filepath.WalkDir(searchRoot, func(path string, entry fs.DirEntry, walkErr error) error {
		if err := ctx.Err(); err != nil {
			return err
		}
		if walkErr != nil {
			walkErrors = append(walkErrors, fmt.Errorf("%s: %w", path, walkErr))
			return nil
		}
		if path != searchRoot && entry.IsDir() {
			name := strings.ToUpper(entry.Name())
			if name == "IPE" || name == "RIGHTS" || excludedPath(output, path) {
				return filepath.SkipDir
			}
			return nil
		}
		if entry.Type().IsRegular() && isPCD(path) && !isOverview(path) {
			files = append(files, path)
		}
		return nil
	})
	if err != nil {
		return Discovery{}, walkErrors, fmt.Errorf("walk %s: %w", searchRoot, err)
	}
	sort.Slice(files, func(i, j int) bool {
		left, right := filepath.ToSlash(files[i]), filepath.ToSlash(files[j])
		foldedLeft, foldedRight := strings.ToLower(left), strings.ToLower(right)
		if foldedLeft == foldedRight {
			return left < right
		}
		return foldedLeft < foldedRight
	})
	return Discovery{Root: searchRoot, DefaultOutput: absolute, Files: files}, walkErrors, nil
}

func conventionalImageDirectory(root, excluded string) (string, error) {
	entries, err := os.ReadDir(root)
	if err != nil {
		return "", fmt.Errorf("read directory %s: %w", root, err)
	}
	photoCD, err := findChildDirectory(root, entries, "PHOTO_CD", excluded)
	if err != nil {
		return "", err
	}
	images, err := findChildDirectory(root, entries, "IMAGES", excluded)
	if err != nil {
		return "", err
	}
	var discImages string
	if photoCD != "" {
		discEntries, err := os.ReadDir(photoCD)
		if err != nil {
			// A recursive walk can report the unreadable directory and continue with other branches.
			return "", nil
		}
		discImages, err = findChildDirectory(photoCD, discEntries, "IMAGES", excluded)
		if err != nil {
			return "", err
		}
	}
	if discImages != "" && images != "" {
		return "", fmt.Errorf("ambiguous conventional image directories under %s", root)
	}
	if discImages != "" {
		return discImages, nil
	}
	return images, nil
}

func findChildDirectory(parent string, entries []fs.DirEntry, name, excluded string) (string, error) {
	var match string
	for _, entry := range entries {
		if !entry.IsDir() || !strings.EqualFold(entry.Name(), name) {
			continue
		}
		path := filepath.Join(parent, entry.Name())
		if excludedPath(excluded, path) {
			continue
		}
		if match != "" {
			return "", fmt.Errorf("ambiguous case-variant %s directories under %s", name, parent)
		}
		match = path
	}
	return match, nil
}

func excludedPath(excluded, path string) bool {
	if excluded == "" {
		return false
	}
	relative, err := filepath.Rel(excluded, path)
	return err == nil && relative == "."
}

func isPCD(path string) bool {
	return strings.EqualFold(filepath.Ext(path), ".PCD")
}

func isOverview(path string) bool {
	return strings.EqualFold(filepath.Base(path), "OVERVIEW.PCD")
}

func isProperDescendant(parent, child string) bool {
	relative, err := filepath.Rel(parent, child)
	return err == nil && relative != "." && relative != ".." &&
		!filepath.IsAbs(relative) && !strings.HasPrefix(relative, ".."+string(filepath.Separator))
}

// Plan checks output paths and existing files without writing to the destination.
func Plan(ctx context.Context, found Discovery, outputRoot string, withMetadata, overwrite bool) ([]PlanItem, error) {
	return PlanBatch(ctx, []Discovery{found}, outputRoot, withMetadata, overwrite)
}

// PlanBatch checks outputs across discoveries while preserving each source root.
func PlanBatch(ctx context.Context, discoveries []Discovery, outputRoot string, withMetadata, overwrite bool) ([]PlanItem, error) {
	var count int
	for _, found := range discoveries {
		count += len(found.Files)
	}
	jobs := make([]PlanItem, 0, count)
	pathOwners := make(map[string][]int)
	for _, found := range discoveries {
		for _, source := range found.Files {
			if err := ctx.Err(); err != nil {
				return nil, err
			}
			relative, err := filepath.Rel(found.Root, source)
			item := PlanItem{Source: source}
			if err != nil {
				item.PreflightErr = fmt.Errorf("map source path: %w", err)
				jobs = append(jobs, item)
				continue
			}
			item.Destination = filepath.Join(outputRoot, strings.TrimSuffix(relative, filepath.Ext(relative))+".png")
			if withMetadata {
				item.Sidecar = strings.TrimSuffix(item.Destination, filepath.Ext(item.Destination)) + ".json"
			}
			if !pathWithin(outputRoot, item.Destination) || (item.Sidecar != "" && !pathWithin(outputRoot, item.Sidecar)) {
				jobs = append(jobs, PlanItem{Source: source, PreflightErr: errors.New("planned output escapes destination directory")})
				continue
			}
			for _, path := range item.outputs() {
				if path != "" {
					key := foldName(path)
					pathOwners[key] = append(pathOwners[key], len(jobs))
				}
			}
			jobs = append(jobs, item)
		}
	}
	for i, item := range jobs {
		if err := ctx.Err(); err != nil {
			return nil, err
		}
		for _, path := range item.outputs() {
			if path == "" {
				continue
			}
			if len(pathOwners[foldName(path)]) > 1 {
				jobs[i].PreflightErr = fmt.Errorf("case-insensitive output path collision: %s", path)
			}
			for parent := filepath.Dir(path); parent != outputRoot; parent = filepath.Dir(parent) {
				for _, owner := range pathOwners[foldName(parent)] {
					err := fmt.Errorf("planned output is also a destination directory: %s", parent)
					jobs[owner].PreflightErr = err
					jobs[i].PreflightErr = err
				}
			}
		}
	}
	directories := make(map[string]outputDirectory)
	for i := range jobs {
		if err := ctx.Err(); err != nil {
			return nil, err
		}
		if jobs[i].PreflightErr != nil {
			continue
		}
		for _, path := range jobs[i].outputs() {
			if path == "" {
				continue
			}
			parent := filepath.Dir(path)
			directory, ok := directories[parent]
			if !ok {
				directory = readOutputDirectory(parent)
				directories[parent] = directory
			}
			exists, err := directory.contains(path)
			if err != nil {
				jobs[i].PreflightErr = fmt.Errorf("check destination %s: %w", path, err)
				break
			}
			if exists && !overwrite && jobs[i].SkipPath == "" {
				jobs[i].SkipPath = path
			}
		}
	}
	return jobs, nil
}

type outputDirectory struct {
	entries map[string][]fs.DirEntry
	err     error
}

func readOutputDirectory(parent string) outputDirectory {
	exists, err := checkOutputDirectory(parent)
	if err != nil || !exists {
		return outputDirectory{err: err}
	}
	entries, err := os.ReadDir(parent)
	if err != nil {
		return outputDirectory{err: err}
	}
	names := make(map[string][]fs.DirEntry, len(entries))
	for _, entry := range entries {
		key := foldName(entry.Name())
		names[key] = append(names[key], entry)
	}
	return outputDirectory{entries: names}
}

func (d outputDirectory) contains(path string) (bool, error) {
	if d.err != nil {
		return false, d.err
	}
	base := filepath.Base(path)
	entries := d.entries[foldName(base)]
	for _, entry := range entries {
		if entry.Name() != base {
			return false, fmt.Errorf("case-insensitive destination collision with %s", filepath.Join(filepath.Dir(path), entry.Name()))
		}
		if !entry.Type().IsRegular() {
			return false, fmt.Errorf("destination is not a regular file: %s", path)
		}
	}
	return len(entries) != 0, nil
}

func foldName(name string) string {
	return strings.Map(func(r rune) rune {
		minimum := r
		for next := unicode.SimpleFold(r); next != r; next = unicode.SimpleFold(next) {
			minimum = min(minimum, next)
		}
		return minimum
	}, name)
}

func pathWithin(root, path string) bool {
	relative, err := filepath.Rel(root, path)
	return err == nil && relative != ".." && !filepath.IsAbs(relative) &&
		!strings.HasPrefix(relative, ".."+string(filepath.Separator))
}

func checkOutputDirectory(path string) (bool, error) {
	if parent := filepath.Dir(path); parent != path {
		exists, err := checkOutputDirectory(parent)
		if err != nil || !exists {
			return false, err
		}
	}
	info, err := os.Lstat(path)
	if errors.Is(err, os.ErrNotExist) {
		return false, nil
	}
	if err != nil {
		return false, fmt.Errorf("inspect output directory %s: %w", path, err)
	}
	if info.Mode()&os.ModeSymlink != 0 {
		return false, fmt.Errorf("output directory is a symbolic link: %s", path)
	}
	if !info.IsDir() {
		return false, fmt.Errorf("output path is not a directory: %s", path)
	}
	return true, nil
}
