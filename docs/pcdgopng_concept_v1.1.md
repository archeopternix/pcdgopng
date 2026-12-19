# pcdgopng — implementation specification

Version 1.1 | Pure Go Kodak Photo CD to PNG command-line application

## 1. Objective

Build a small, reliable command-line application for archiving Kodak Photo CDs at their highest genuinely available native resolution. Accept an individual PCD file, directory tree or OS-mounted optical disc and export lossless PNG images. Preserve image orientation, precision and available scanner/film metadata. The CLI and shared conversion package depend on the Go standard library and the independently maintained `pcd_decode_go` decoder. This application must not implement any PCD-specific binary parsing, Huffman decoding, interpolation or color conversion itself.

The [Photo CD decoder](https://github.com/archeopternix/pcd_decode_go) derives from the pcdDecode v1.0.17 C++ reference. The Go converter uses the decoder’s public API.

### Product requirements

- Go 1.27.3 or later, pure Go, CGO disabled, no subprocesses, native DLLs or external image converters in the CLI.
- Single executable for Windows, Linux and macOS; use OS-provided filesystem access.
- Native Base/16 through 64Base through the decoder, automatically selecting highest usable resolution.
- PNG 16-bit per channel by default; explicit 8-bit option; conventional sRGB D65 by default and exclusively in v1.1 CLI.
- Never artificially upscale, sharpen, restore or modify the decoded image.
- Recursive batch processing, bounded workers, clear progress and warning/error reporting.
- Preserve original source files. Do not silently replace an existing destination.
- Embed sRGB declaration and selected source metadata in PNG; optional full JSON sidecar.
- Support info and dry-run without creating output files. The [desktop frontend](pcd-to-png-converter-codex-concept.md) has its own specification. Database, cloud service, configuration framework, raw optical-sector access and ISO mounting are outside the CLI scope.

## 2. Repository, dependency and license

```text
pcdgopng/
  cmd/cli/
  cmd/pcdgui/
  internal/convert/
  scripts/build.ps1
  go.mod
  go.sum
  README.md
  AGENTS.md
  LICENSE
  .gitignore
```

`cmd/cli` builds `pcdgopng` and handles flags, signals, console output and exit codes. `cmd/pcdgui` builds the GoYUI desktop app. Both use `internal/convert` for discovery, output planning, workers, decoding and publication. Keep the CLI independent of the desktop dependencies.

The [module file](../go.mod) pins the direct dependencies and records the desktop app's indirect dependencies.

The Go CLI is licensed under GPL-2.0-only, aligned with the decoder. Distribution of the combined executable requires corresponding source and license notices for both repositories. See [NOTICE](../NOTICE) for attribution. The Go CLI uses the standard PNG sRGB chunk.

## 3. Responsibilities and integration contract

| Capability | Decoder | CLI |
|---|---|---|
| Single PCD file and associated IPE resolution | Yes | Calls API |
| PCD metadata, header and compression interpretation | Yes | Consumes typed result |
| Native reconstruction, color, orientation | Yes | No |
| Directory tree and disc image discovery | No | Yes |
| Output paths, overwrite policy | No | Yes |
| PNG encoding and metadata chunks | No | Yes |
| JSON sidecar | No | Yes |
| Parallelism, logs, progress and cancellation | Caller controlled | Yes |

Only these public library calls are needed: `pcd.DecodeFile(ctx,path,opts)`, `pcd.Decode(ctx,source,opts)` if an explicit IPE filesystem is later supported, `pcd.ReadMetadata(readerAt)` and optionally `pcd.DecodeConfig(readerAt)`. Use `pcd.Options` with resolution, bit depth, SRGB and D65. Use result.Image.Bounds() and result.Resolution as actual geometry and level; header metadata can describe a higher advertised level. Do not derive actual level from file size or independently read header offsets. Handle warnings as returned by library. A non-nil error is a failed conversion and must not produce a new final file. A successful result with warnings is degraded output and must be identified as such.

```go
result, err := pcd.DecodeFile(ctx, sourcePath, pcd.Options{
    Resolution: resolution,
    BitDepth: depth,
    ColorSpace: pcd.SRGB,
    WhiteBalance: pcd.D65,
    Strict: strict,
})
// Handle error and warnings; validate result; encode result.Image directly.
```

No forced monochrome CLI option in initial scope; decoder detects media. No RawRGB, LinearRGB or D50 CLI output because the application guarantees conventional sRGB tagging. Adding them later requires separate accurate color management, not merely exposing every decoder flag.

## 4. CLI interface

Use standard `flag.FlagSet` with ContinueOnError. Exactly one positional input is required for conversion, info or dry-run. Flags precede positional input (standard Go flag behavior); document this rather than implementing a custom parser. `-h`/`-help` prints usage, `-version` prints app/dependency version if available without requiring a source. Reject conflicting modes and invalid values before filesystem work.

| Flag | Default | Semantics |
|---|---|---|
| `-o <dir>` | source directory/root | Destination root directory, never a file |
| `-resolution <level>` | auto | auto, base/16, base/4, base, 4base, 16base, 64base; case-insensitive |
| `-depth <bits>` | 16 | 8 or 16 only |
| `-workers <n>` | 2 | Positive integer, bounded to practical cap (32) |
| `-metadata` | false | Additional JSON sidecar; PNG metadata always embedded |
| `-info` | false | Header-only information, no image decode or writes |
| `-strict` | false | Decoder strict behavior; explicit missing requested level fails |
| `-overwrite` | false | Permit replacement of existing destination files |
| `-dry-run` | false | Discover and plan paths; no pixel decoding or writes |
| `-verbose` | false | Additional progress and warning details |
| `-compression <mode>` | default | default, fast, best, none |
| `-version` | false | Print version and exit |

For a directory or read-only disc, recommend explicit writable `-o`; no automatic change to current directory on failure. For single-file input default output is alongside input. Reject directory output path if it points to an existing regular file. If directory input has no `-o`, the source root is also output root; source images remain untouched. Directory creation only during real conversion. Output path is always based on source basename without PCD extension, with lowercase `.png`. Optional sidecar uses same stem `.json`.

```sh
pcdgopng IMG0001.PCD
pcdgopng -o D:/Fotos/CD001 E:/
pcdgopng -o ~/photos/cd001 /media/cdrom
pcdgopng -depth 16 -metadata -compression best -o D:/Archiv E:/
pcdgopng -resolution 16base -workers 1 -strict IMG0001.PCD
pcdgopng -dry-run -o D:/Archiv E:/
pcdgopng -info IMG0001.PCD
```

Shell quoting required for paths containing spaces. `E:/` means Windows drive root; `E:` alone may refer to drive-relative working directory. Use native filepath operations, never manual separators. No assumptions about drive letters or user home paths.

### Exit codes (application contract)

| Code | Meaning |
|---|---|
| 0 | All planned conversions completed or deliberately skipped; warnings may exist; info/dry-run successful |
| 1 | At least one processing, discovery, output or metadata write failure; other jobs may have succeeded |
| 2 | Usage or invalid arguments |
| 130 | Interrupted/cancelled via signal |

No images found is a discovery failure (1), not a successful empty conversion. Help/version return 0. Skips are reported separately, not counted as converted. A warning-only fallback does not set exit 1 in permissive mode. Strict behavior is enforced by decoder; CLI must not downgrade strict errors. Keep machine-readable summary optional for future versions; no extra output mode in initial release.

## 5. Discovery and input validation

Typical Kodak filesystem layout (case may vary):

```text
PHOTO_CD/
  IMAGES/
    IMG0001.PCD
    IMG0002.PCD
  IPE/
    IMG0001/
      64BASE/
        INFO.IC
        ... companion files ...
  OVERVIEW.PCD
```

Pass the original PCD path to the decoder so it can locate companion IPE files in the surrounding directory tree. Copying an isolated PCD to a temporary directory loses this context.

### Algorithm

1. Resolve input to a cleaned absolute path, stat it, reject unsupported types. A regular file must have case-insensitive `.pcd` extension and not be OVERVIEW.PCD. Explicit OVERVIEW.PCD reports unsupported overview input.
2. For a directory, prefer locating a conventional `PHOTO_CD/IMAGES` or `IMAGES` child using case-insensitive directory lookup, when unique. If found, enumerate regular `.pcd` files inside that image tree; if not, recursively search the supplied root. Reject ambiguous case-variant conventional directories rather than silently choosing. Do not recurse into IPE or RIGHTS when walking a disc tree; exclude OVERVIEW.PCD case-insensitively. Do not traverse symlink directories, device files or named pipes. Skip symlink files during recursive discovery; document explicit symlink policy (reject by default).
3. If `-o` is a proper descendant of input, exclude that output subtree from traversal; do not exclude the entire input when output equals input. Discovery is finished before conversion begins, so generated files cannot introduce work.
4. Gather path strings only, not images. Sort deterministically by normalized relative path. Report inaccessible directory entries and continue other branches if possible, recording discovery failure for final exit status.
5. Map paths to output root. For directory input preserve relative subdirectories from chosen image-search root (thus a normal disc outputs IMG0001.png directly under requested destination). For generic recursive input preserve relative directory hierarchy. Never use PCD metadata as part of a filename.
6. Preflight case-insensitive output path collisions, including extension case variants and planned sidecars, even on case-sensitive filesystems, for portable archives. Reject colliding jobs with diagnostic; never silently append suffix or replace one source with another. Check directory/file conflicts, existing outputs and destination path containment. Do not write outside output root; reject symlinked destination ancestors where feasible and document limitations against hostile concurrent filesystem modification.

### Physical media boundary

The application reads files exposed by the operating system. It does not implement ISO9660, multisession track selection, CD-ROM device IOCTLs, sector recovery, CD ripping, or mounting image files. If a drive exposes only one session or reports read errors, clearly state that limitation. Users may first copy the complete Photo CD tree including IPE to a local disk, then use this CLI. A disc's source tree is always read-only from this program's perspective. The program cannot recover image detail that is absent or unreadable.

## 6. Execution modes

### Normal conversion

Discover, plan, preflight, then convert eligible jobs with bounded concurrency. Log each outcome. Continue after individual failures unless cancellation is requested. At completion, summarize converted, degraded (subset of converted), skipped, failed and not-started/cancelled counts. Use actual image dimensions and depth. No success message before output is finalized.

### Dry run

Report source-to-destination mappings, existing-file skips, conflicts and anticipated sidecars. The CLI dry run checks paths and conflicts without decoding pixels or writing files. Conversion checks output writability and IPE integrity.

### Info

Call library ReadMetadata on each discovered file using an OS handle, close immediately. Print original orientation, advertised internal dimensions and level, scan time, film and scanner data, compression class and available metadata. This is header-only; cannot confirm IPE integrity or actual reconstructed size. Do not implement extra header parsing or falsely call it an integrity scan. `-info` and `-dry-run` mutually exclusive. Output path/compression options do not affect info; reject or clearly document ignored values rather than changing modes implicitly.

## 7. Job model and concurrency

The [shared engine](../internal/convert/batch.go) dispatches planned files to a bounded pool of workers. It reports starts and results serially. Each completed job yields an `ItemResult` without retaining the decoded image. The cumulative `Summary` counts degraded conversions as a subset of converted files.

A CLI interruption or confirmed desktop cancellation stops dispatch. Active workers finish their files and clean up before the coordinator returns. The final summary counts jobs that never reached a worker as not started.

### Per-file processing

1. Check the existing-output policy.
2. Decode with public library API and options. Release input resources via decoder ownership contract.
3. Validate result non-nil, image non-nil, positive bounds, resolved bit depth and SRGB/D65. Do not alter pixels or quantize again.
4. Encode into a temporary file in destination directory; optionally generate sidecar into separate temporary file. Check close/write errors.
5. Publish according to overwrite policy; handle concurrent destination creation without silently replacing existing files.
6. Clean up temporary files on failure. Report actual output status. Release image reference before taking another job.

Optical drives are often seek-limited: `-workers 1` can improve reading behavior; default two workers is a proposed compromise, not benchmarked. For 64Base 16-bit images decoder estimate is 250–450 MiB peak per image plus encoder overhead. Two workers can exceed 500–900 MiB; document memory guidance. Do not launch one goroutine per image or hold all decoded images in memory. Optional adaptive memory scheduler is out of scope.

## 8. PNG output contract

Use standard library `image/png.Encoder` with compression mapping:

| User option | Go compression |
|---|---|
| default | png.DefaultCompression |
| fast | png.BestSpeed |
| best | png.BestCompression |
| none | png.NoCompression |

Compression affects size and CPU only, never sample quality. Use decoder Image directly. Expected color image is opaque NRGBA (8-bit) or NRGBA64 (16-bit); standard encoder can omit opaque alpha. Verify generated IHDR bit depth and expected color type in acceptance. For v1.1 PNG must retain RGB samples, even on monochrome film; no implicit palette or grayscale conversion. Do not use JPEG as intermediate. Sixteen-bit PNG does not recover new source detail and sRGB output is not a reversible representation of the entire PhotoYCC source; keep original PCD/IPE archive if possible.

### Additional PNG chunks

`image/png` does not expose a public metadata/profile API. Implement a small streaming io.Writer wrapper around the standard encoder, not a second PNG encoder. It validates/copies the eight-byte PNG signature, recognizes and copies the complete IHDR chunk, then injects sRGB and iTXt chunks before IDAT. It must correctly handle arbitrary boundaries between Write calls: accumulate only the small signature/IHDR prefix, then pass through remaining bytes. Validate expected first chunk length/type; do not assume the encoder writes a full chunk in a single call. No full PNG buffering, no decoding/re-encoding IDAT. Handle partial writes and propagate errors. Finalization checks that required injection happened and encoder completed successfully.

PNG chunk structure: big-endian u32 data length, four ASCII type bytes, data, big-endian CRC32 IEEE over type+data. Bound metadata chunk size (e.g. 1 MiB per chunk). Use `encoding/binary`, `hash/crc32`, `io`. Standard sRGB chunk payload is one rendering-intent byte; choose 0 (perceptual), document policy. This is an explicit CLI decision; no ICC color transformation is performed by the encoder. Do not emit iCCP together with sRGB. Optional standalone ICC embedding is deferred because standard sRGB marker suffices and avoids profile licensing. No duplicate sRGB, no misleading D50 or raw RGB tag; fail if decoder unexpectedly returns unsupported output space.

Use uncompressed UTF-8 iTXt for metadata: keyword (1–79 valid Latin-1 keyword bytes), NUL, compression flag 0, compression method 0, empty language tag NUL, empty translated keyword NUL, UTF-8 text. Use stable ASCII keywords such as `PCD.Source`, `PCD.ScanTime`, `PCD.Film`, `PCD.Scanner`, `PCD.OriginalOrientation`, `PCD.Resolution`, `PCD.Warnings`. Validate/normalize UTF-8 and avoid embedded NUL. Use source filename rather than full personal path inside PNG by default. Do not encode scan date as PNG tIME (that chunk describes image modification time) or invent capture date. Do not set EXIF orientation to original rotated state; pixels already oriented. Keep original orientation as descriptive metadata only.

## 9. JSON metadata sidecar

With `-metadata`, create one `<stem>.json` per successfully converted image. Use a CLI-owned stable, explicitly tagged JSON DTO rather than relying on Go struct field names or integer enum values from library. UTF-8, indented, schema version, stable field names; omit absent data or use null for unknown where appropriate. Serialize scan and modification times as UTC RFC3339 only if available. Include actual output characteristics separately from advertised source information.

Illustrative example (not extracted from a real photograph):

```json
{
  "schema_version": 1,
  "source": {
    "file": "IMG0001.PCD",
    "advertised_internal_resolution": "16Base",
    "original_orientation": 1,
    "scan_time": "1995-07-15T10:30:00Z",
    "medium": "color negative",
    "film": "Kodak Gold 200",
    "film_term_number": 72,
    "scanner": {"vendor": "Kodak"}
  },
  "output": {
    "file": "IMG0001.png",
    "resolution": "16Base",
    "width": 2048,
    "height": 3072,
    "bit_depth": 16,
    "color_space": "sRGB",
    "white_balance": "D65"
  },
  "warnings": []
}
```

Map every public decoder metadata field, including specification/authoring version, scanner serial/firmware/pixel size, film codes, photo finisher, copyright and compression class where available. Warnings preserve decoder wording and identify fallback. Do not infer missing values or overwrite original scan metadata with conversion time. If recording conversion time use a separate `converted_at` field. Keep metadata schema independent of decoder releases; additive fields are acceptable and breaking changes require schema version update. No absolute source path in embedded metadata by default; console may show full path for diagnostics.

## 10. Output reliability and overwrite policy

Create destination parent with `os.MkdirAll` during normal mode only. Create unique temporary files using `os.CreateTemp` within final directory. Encode/write, close and check errors before publication; optional file.Sync may be used for archival durability, but no claim of power-loss-proof transactions. Clean temp files on every normal error path. Do not remove source. Avoid chmod changes to existing files. Use native filepath operations; reject path traversal and collision against input files.

Without overwrite: if either planned PNG or requested sidecar exists, skip entire job; do not backfill a missing sidecar implicitly. Recheck at publication; a mere stat followed by rename is insufficient because POSIX rename can overwrite a concurrently created target. Prefer same-directory hard-link publication (`os.Link(temp, final)`, then remove temp) where filesystem supports it. If unsupported, use an exclusive-create fallback with explicit cleanup on failed copy; document that fallback publication is not atomic and a crash can leave an incomplete file. Never fall back to unconditional rename when no-overwrite is required. An alternative verified platform-specific no-replace primitive is allowed only if needed and kept minimal/pure Go.

With overwrite: publish temporary file via rename on platforms/filesystems where supported. Do not delete the old output before a new complete file is ready; handle platform limitations explicitly rather than claiming universally atomic replacement. If safe replacement is unavailable, fail with existing file intact. PNG and JSON form two files, not a filesystem transaction. Prepare both temporary files before publishing; publish PNG then sidecar. If sidecar publication fails after PNG success, report partial output as failed, retain valid PNG, and explain in log; do not delete an existing overwritten archive as rollback. No promise of atomic pair replacement. Unrequested existing JSON sidecars are not modified. Document that kill/power loss can leave temp files, which can be manually removed; no broad wildcard cleanup that might delete unrelated files.

## 11. Logging and user experience

Use standard `log/slog` or minimal fmt output; no terminal UI framework. stdout for info/dry-run/result summary, stderr for progress/warnings/errors. Coordinator serializes lines to avoid interleaving. Include source file name, actual level, oriented dimensions, depth and destination. Default shows one concise result line per job; verbose adds decoder warnings and stages as available (never require internal decoder logging).

Illustrative output:

```text
pcdgopng v1.0.0
Source: E:/PHOTO_CD/IMAGES
Target: D:/Fotos/CD001
Format: PNG 16-bit sRGB, resolution auto, workers 2
Found: 98 images
[1/98] OK   IMG0001.PCD -> IMG0001.png 3072x2048 16Base
[2/98] WARN IMG0002.PCD -> IMG0002.png 1536x1024 4Base
        16Base delta stream truncated; using last valid level
[3/98] SKIP IMG0003.PCD: destination exists
[4/98] FAIL IMG0004.PCD: no valid base image
...
Converted: 96 (degraded: 1)
Skipped: 1
Failed: 1
Cancelled/not started: 0
```

Counts illustrative. Summary invariants: converted + skipped + failed + cancelled/not started equals total planned jobs, degraded <= converted. Discovery errors reported separately. Use deterministic order for planning; completion order may differ across workers. Do not promise output size or duration before encoding. Print explicit read-only source/output diagnostic when user omits writable destination for disc. Signal cancellation stops accepting new jobs and waits for active workers to return; no assumption that blocking optical I/O can be instantly interrupted.

## 12. Standard library dependencies

`flag`, `os`, `os/signal`, `path/filepath`, `io`, `io/fs`, `context`, `sync`, `image/png`, `encoding/binary`, `encoding/json`, `hash/crc32`, `strings`, `sort` or `slices`, `fmt`, `errors`, `time`, `unicode/utf8`, and optionally `log/slog`, `runtime/debug` for build version. Only import what implementation actually uses. All image decoding goes through `pcd_decode_go`. Do not introduce a generic image conversion framework or register PCD globally.

See the [README validation record](../README.md#validation) for completed checks.
