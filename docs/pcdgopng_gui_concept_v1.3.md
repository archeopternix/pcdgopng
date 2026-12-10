# pcdgopng GoYUI desktop frontend

Version 1.3, revised 2026-12-10

## Scope

`pcdgui` is a single-window Photo CD to PNG converter for an individual Kodak PCD image, a directory tree, or files on an OS-mounted Photo CD. It supports the existing decoder's native resolutions, IPE companions, output depth, and metadata. The CLI and desktop app share the same conversion code. See [the converter concept](pcdgopng_concept_v1.1.md) for CLI and output requirements.

The desktop workflow covers a conversion queue, destination selection, batch conversion, and a single-image Photo Editor. The editor previews filters, saves and loads reusable presets, and exports reviewed PNGs.

## Command and package layout

| Path | Responsibility |
|---|---|
| `cmd/cli/main.go` | `pcdgopng` flags, exit codes, signals, metadata display, and console formatting |
| `cmd/pcdgui/main.go` | Queue, window bindings, option snapshots, and close guard |
| `cmd/pcdgui/conversion.go` | Batch conversion progress and results |
| `cmd/pcdgui/editor.go` | PCD preview and review decoding, preset file dialogs, and PNG export |
| `photoeditor/` | GoYUI filter controls, image comparison, and preset JSON |
| `internal/convert/` | Discovery, destination preflight, bounded workers, decoding, PNG and JSON output, and cleanup |
| `scripts/build.ps1` | Host builds for both commands, including the Windows GUI backend patch |

Both commands share source discovery, destination planning, conversion, and PNG output. The CLI's `-info` branch reads metadata without pixel decoding. The GUI defaults the destination to the first queued file's directory.

`Discover` returns the source files and search root, recoverable walk errors, and a fatal error when discovery cannot proceed. `PlanBatch` returns a `PlanItem` for each source containing PNG and optional JSON paths, preflight errors, and existing-output skips. The CLI dry run reports this plan. Conversion checks output writability and IPE integrity.

`Process` runs up to the smaller of the configured worker count and the number of items. Its callback runs serially on the coordinator and receives one `ItemResult` per completed worker item, with the cumulative `Summary`. Results carry dimensions, actual output resolution and depth, decoder warnings, and separate item and cleanup errors. The report follows each item's temporary-file cleanup. Rows that never reach a worker are counted in the final summary. Degraded results count once as converted and are also reported as a subset. Shared output code preserves sRGB, embedded metadata, optional sidecars, conflict checks, overwrite rules, and temporary-file publication.

## Window and controls

The Fluent window starts at 820 × 560 logical pixels. The settings wrap at narrow widths, and the window content scrolls when the available height is smaller.

| Control | Behavior |
|---|---|
| File queue | Add a PCD through the file picker or drop one file, folder, or mounted disc onto the list. Double-click a row to edit it. Delete removes the selected row from the queue. |
| Destination path | Choose or drop an existing directory, or type the path. Conversion can create a missing directory. |
| Resolution | Maximum available (default), Base/16, Base/4, Base, 4Base, 16Base, 64Base |
| Depth | 16 bit (default) or 8 bit |
| Workers | 1–4, default 2. A single worker limits memory use and concurrent optical reads. |
| Compression | Default, fast, best, or none |
| Checkboxes | JSON sidecar, overwrite, and strict resolution. All start unchecked. |
| Convert | Convert the queue, or choose between the selected file and the queue when a row is selected. |
| Progress and status | Shows processed-item progress, terminal counts, and details for the selected row. |

## Photo Editor and presets

Double-click a queued PCD to open the editor. **Add filter** appends a filter to the list on the right. The selected filter's controls appear below **Original** and **Preview**. Change list order with **Up** and **Down**, clear **Enabled** to bypass a filter, or use **Remove**. **Basic Adjustments** applies brightness in EV, contrast, and color strength in that order. The panes share zoom and pan. The preview starts from a smaller decode for high-resolution images, debounces edits, and displays the newest completed result.

**Save preset** stores the complete filter draft in a named JSON file. **Load preset** validates the file before replacing the draft. Version 2 records which filters are on the list, their order, enabled flags, and typed settings. A version 1 preset adds its enabled filters in their saved order and retains the other settings for later use. Crop insets are stored as percentages, and sharpening radius is stored in export pixels. The desktop host reads and writes the file selected through its native dialogs.

**Review full resolution** decodes the source at the configured export resolution and renders the current filters. Loading a preset or editing a setting requires a new review. **Save PNG** writes the reviewed image with the configured bit depth, destination, compression, metadata, and overwrite policy. **Cancel** discards the editor draft. When a PNG save is in progress, Cancel requests cancellation of that save.

## GoYUI integration and lifecycle

The app composes the queue and editor with the pinned GoYUI dependency. Discovery, conversion, and image rendering run off the UI thread. The desktop host posts results back to the window. Opening the editor captures the current export options and returns to the same queue on save or cancel.

Closing the window during batch work prompts for cancellation and waits for cleanup if confirmed. Closing during an editor export requests cancellation and gives the export time to finish cleanup.

## Building and verification

Requires Go 1.27.3 or later and PowerShell. Windows builds also require Git. From the repository root:

~~~powershell
powershell -NoProfile -ExecutionPolicy Bypass -File ./scripts/build.ps1
~~~

Both outputs go to `dist/`. The names are `pcdgopng.exe` and `pcdgui.exe` on Windows and omit the suffix elsewhere. The script sets `CGO_ENABLED=0` and builds for the host. On Windows, it takes GoYUI's version-matched close-veto patch from the pinned module, patches a temporary GoGPU copy, and uses a temporary module file for the GUI build. This leaves the repository module files and cached backend source intact. See [GoYUI's backend notes](https://github.com/archeopternix/goyui/blob/c8aaeed68544a92cb20e76c37eac8c560e0b957c/docs/backend-capabilities.md). The CLI can also be built on its own with `go build -o pcdgopng.exe ./cmd/cli`.

Use `gofmt`, `go vet ./...`, and `go mod verify` for build checks. Use genuine PCD files to compare CLI and GUI PNG and sidecar outputs with the same settings. For presets, save a draft with reordered filters and reload it on another image. Check that bad JSON leaves the current draft intact and that loading requires a new full-resolution review. See the [open validation checklist](pcdgopng_open_points.md) for platform and archive checks.

See [NOTICE](../NOTICE) for dependency licenses and the Windows patch.
