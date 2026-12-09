# pcdgopng GoYUI desktop frontend

Version 1.3, revised 2026-12-09

## Scope

`pcdgui` is a single-window Photo CD to PNG converter for an individual Kodak PCD image, a directory tree, or files on an OS-mounted Photo CD. It supports the existing decoder's native resolutions, IPE companions, output depth, and metadata. The CLI and desktop app share the same conversion code. See [the converter concept](pcdgopng_concept_v1.1.md) for CLI and output requirements.

The desktop workflow covers source and destination selection, a dry run, conversion, cancellation, progress, and logs. Image previews, edits, other formats, and raw optical-sector access are outside the current scope.

## Command and package layout

| Path | Responsibility |
|---|---|
| `cmd/cli/main.go` | `pcdgopng` flags, exit codes, signals, metadata display, and console formatting |
| `cmd/pcdgui/main.go` | `pcdgui` window, bindings, input snapshot, log viewer, and close guard |
| `cmd/pcdgui/conversion.go` | Desktop job phases, worker progress, run log, and terminal messages |
| `internal/convert/` | Discovery, destination preflight, bounded workers, decoding, PNG and JSON output, and cleanup |
| `scripts/build.ps1` | Host builds for both commands, including the Windows GUI backend patch |

Both commands call `ResolveDestination`, `Discover`, `Plan`, and `Process` in order as applicable. The CLI's `-info` branch uses discovery and calls the decoder's metadata reader without pixel decoding. CLI flags, output naming, exit codes, and the default destination remain as documented. A blank CLI destination defaults to the source file's parent or the input directory. The GUI requires a destination.

`Discover` returns the source files and search root, recoverable walk errors, and a fatal error when discovery cannot proceed. `Plan` returns a `PlanItem` for each source containing its PNG and optional JSON paths plus any preflight error or existing-output skip. Both dry runs check paths and distinguish planned items, existing-output skips, and conflicts. The CLI writes nothing to the filesystem. The GUI can write a per-user log outside the destination. Conversion checks output writability and IPE integrity.

`Process` runs up to the smaller of the configured worker count and the number of items. Its callback runs serially on the coordinator and receives one `ItemResult` per completed worker item, with the cumulative `Summary`. Results carry dimensions, actual output resolution and depth, decoder warnings, and separate item and cleanup errors. The report follows each item's temporary-file cleanup. Rows that never reach a worker are counted in the final summary. Degraded results count once as converted and are also reported as a subset. Shared output code preserves sRGB, embedded metadata, optional sidecars, conflict checks, overwrite rules, and temporary-file publication.

## Window and controls

The Fluent window starts at 820 × 560 logical pixels. The settings wrap at narrow widths, and the window content scrolls when the available height is smaller.

| Control | Behavior |
|---|---|
| Source path | Editable. Choose File and Choose Folder share the same path value. The file picker accepts the `.pcd` extension case-insensitively. Picker cancellation preserves the current value. |
| Destination path | Editable and required. Choose Destination selects an existing directory. Type a path for a destination to be created during conversion. |
| Resolution | Maximum available (default), Base/16, Base/4, Base, 4Base, 16Base, 64Base |
| Depth | 16 bit (default) or 8 bit |
| Workers | 1–4, default 2. A single worker limits memory use and concurrent optical reads. |
| Compression | Default, fast, best, or none |
| Checkboxes | JSON sidecar, overwrite, and strict resolution. All start unchecked. |
| Convert to PNG, Dry run, Cancel | Start conversion, report the plan, or request cooperative cancellation. |
| Progress and status | Indeterminate while validating, discovering, and planning. Shows processed-item progress during conversion and plan reporting, followed by terminal counts. |
| Open log | See the five most recent lines, open the paged view, follow the tail, and copy log text. |

On Windows the GoYUI file-picker drop target accepts one PCD file anywhere in the window and rejects multiple paths without clearing the selection. Its registration binds to a single path kind, so folder selection uses the source field or folder picker. Native pickers are exposed on Windows and macOS. Editable paths are available on every build. Validate input type, explicit symlinks, and PCD content in the shared workflow after selection.

## GoYUI integration and lifecycle

The dependency is [GoYUI commit c8aaeed68544](https://github.com/archeopternix/goyui/tree/c8aaeed68544a92cb20e76c37eac8c560e0b957c), pinned in `go.mod`. The app uses the root package's `New`, `Window`, `NewValue`, `FilePicker`, `DirectoryPicker`, `NewJob`, `JobProgress`, `LogViewer`, and `App.Confirm`. Widget composition and rendering stay in GoYUI. Both commands depend on the pinned decoder.

1. On the UI thread, validate that source and destination are supplied and the option selections are valid. Capture the selected values in a local snapshot before calling `Job.Start`.
2. While the job is active, disable path editing, pickers, and start actions, and hide settings. Once the worker returns and GoYUI signals readiness, restore the controls with their previous values.
3. The worker validates the destination, discovers sources, and plans output paths. Recoverable discovery errors are logged and surviving images can still be processed. An empty plan fails with an actionable diagnostic.
4. During conversion, report the number of terminal items divided by the planned total through `JobRun.ReportProgress`. GoYUI coalesces progress updates. The dry run reports the same fraction as it visits the plan. Desktop dry runs never count items as converted.
5. The Cancel action signals the worker context. The coordinator stops dispatching work and waits for in-flight workers to finish. After cleanup, the job reports the final processed fraction using the window lifetime context. This includes items cancelled in flight and excludes unstarted items. A concurrent conversion or cleanup failure remains visible even when the user requests cancellation.
6. On close during an active run, show a cancellation confirmation and veto immediate closure. If confirmed, keep the window open through cleanup and let the user close it after the job finishes. When the graphics loop exits, cancel the parent context and wait for any active worker before releasing the log handle.
7. Post UI changes through `App.Post`. Terminal UI updates use the window lifetime context so that cancelling a run still delivers its summary. The worker closes the log writer before returning. GoYUI then publishes the terminal job state.

## Logs

Each valid run attempts to create a uniquely named UTF-8 log under `pcdgui/logs` in the user's configuration directory. The log includes the timestamp, mode, source and destination, selected settings, decoder version, paths and outcomes, warnings, and final counts. If that location is inside the chosen destination, the run uses the bounded visible fallback.

A separate reader remains open while the GoYUI viewer is mounted. Starting a new run clears the viewer, closes the previous reader, and retains the previous file on disk. A log failure is reported in the window with the most recent five entries available in memory. The viewer can copy a page or copy a whole log up to GoYUI's 4 MiB limit.

## Building and verification

Requires Go 1.27.3 or later and PowerShell. Windows builds also require Git. From the repository root:

~~~powershell
powershell -NoProfile -ExecutionPolicy Bypass -File ./scripts/build.ps1
~~~

Both outputs go to `dist/`. The names are `pcdgopng.exe` and `pcdgui.exe` on Windows and omit the suffix elsewhere. The script sets `CGO_ENABLED=0` and builds for the host. On Windows, it takes GoYUI's version-matched close-veto patch from the pinned module, patches a temporary GoGPU copy, and uses a temporary module file for the GUI build. This leaves the repository module files and cached backend source intact. See [GoYUI's backend notes](https://github.com/archeopternix/goyui/blob/c8aaeed68544a92cb20e76c37eac8c560e0b957c/docs/backend-capabilities.md). The CLI can also be built on its own with `go build -o pcdgopng.exe ./cmd/cli`.

Use `gofmt`, `go vet ./...`, and `go mod verify` for build checks. Use genuine PCD files to compare CLI and GUI PNG and sidecar outputs with the same settings. The manual acceptance matrix includes 8-bit and 16-bit output, 64Base with IPE, strict fallback, mounted media, Unicode paths, and folder trees. Exercise existing-output skips, conflicts, dry runs to missing destinations, cancellation, and busy-window closure on a native desktop. Runtime behavior on Linux and macOS and conversion from physical optical media require separate verification.

See [NOTICE](../NOTICE) for dependency licenses and the Windows patch.
