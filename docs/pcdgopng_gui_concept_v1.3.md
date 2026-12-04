# pcdgopng — GoYUI desktop frontend
Version 1.3 | 2026-12-04 | Codex implementation specification

## 1. Purpose and scope

Replace the direct GoGPU frontend proposed in GUI concept v1.2 with GoYUI. Preserve the simple single-window workflow: select one Kodak PCD image or a directory (including an OS-mounted Photo CD), select a destination directory, convert to PNG, monitor progress, and inspect warnings and logs. Preserve the existing CLI and the independent decoder. This specification supplements docs/pcdgopng_concept_v1.1.md; its CLI and output requirements remain authoritative.

No image editing, previews, AI restoration, JPEG input, raw optical-sector reading, or additional conversion formats in this version. These may be separate future extensions; the lossless archival pipeline must remain independent of them.

## 2. Verified repository baseline

The main branch of archeopternix/pcdgopng currently contains main.go, discovery.go, convert.go, png.go, metadata.go, go.mod, go.sum, README.md, AGENTS.md, LICENSE and NOTICE. It has no GUI implementation. The module targets Go 1.27 and pins github.com/archeopternix/pcd_decode_go at v0.0.0-20261128134421-139d06b8a445. The current CLI already supports native resolution selection, IPE, metadata, output collision detection, safe temporary-file publication, cancellation and bounded parallelism. README reports manual Windows verification of 8-bit and 16-bit output including 64Base; physical optical media remains unverified.

GoYUI reference: https://github.com/archeopternix/goyui/blob/2aea4a24fb8440342ac842b044ec57381b2ae5bf/goyui-implementation-concept-v1.5.md (use repository main path if blob SHA is not a valid Git ref: https://github.com/archeopternix/goyui/blob/main/goyui-implementation-concept-v1.5.md). Reference document blob SHA: 2aea4a24fb8440342ac842b044ec57381b2ae5bf. Sections 7–12 and 15 describe fluent builders, typed observable values, job actions, pickers, log viewer and cancellation. Sections 25–41 describe extension and widget delivery. The repository currently contains documentation and license only. All GoYUI API examples below are target contracts, not verified executable APIs.

## 3. Architecture decisions

- Use native fluent GoYUI builders, not YAML, XML or generated runtime GUI descriptions.
- GoYUI owns widgets, layout, rendering, UI-thread dispatch and generic desktop job presentation; GoGPU is an implementation dependency of GoYUI, never directly imported by pcdgopng.
- The converter owns source discovery, output planning, decoder invocation, PNG encoding, metadata and publication.
- CLI and GUI invoke the same typed conversion service in-process; never invoke an external CLI or parse console output to infer job status.
- Keep pcd_decode_go unchanged. No PNG or GUI dependencies in that library.
- Go 1.27; CGO_ENABLED=0; no external executables, Python, shell commands or separately distributed native helper libraries. OS-provided graphics and windowing facilities used by GoYUI are permitted.
- Retain GPL-2.0-only licensing and notices. GoYUI is currently MIT licensed; verify all transitive dependency licenses before distributing combined executables.
- Pin real GoYUI revisions; no floating dependencies, runtime widget downloads or machine-specific replace directives in committed go.mod.

## 4. Target layout

~~~text
pcdgopng/
  main.go                     CLI entry point and flag mapping
  cmd/pcdgopng-gui/
    main.go                   GUI bootstrap and fluent view
    controller.go             application state, validation and job binding
  internal/convert/
    discovery.go              moved from root
    convert.go                moved from root
    png.go                    moved from root
    metadata.go               moved from root
    batch.go                  extracted from main.go
  docs/
    pcdgopng_concept_v1.1.md
    pcdgopng_gui_concept_v1.3.md
  go.mod
  go.sum
~~~

Prefer these three application packages; add files only for clear responsibilities. Keep root CLI build command unchanged. No service interfaces, dependency injection framework, global singleton or repository abstraction. A separate GUI executable prevents CLI runtime initialization of graphics.

## 5. Shared conversion contract

Extract existing config, job, outcome, discovery and processJobs behavior incrementally. Keep CLI flags, formatting, exit codes and signal handling in main. Move only shared conversion concerns into internal/convert. Existing private helpers remain private. Export a small typed boundary such as the following (proposed, reconcile with actual code before implementation).

~~~go
type Options struct {
    Source, Destination string
    Resolution pcd.Resolution
    Depth pcd.BitDepth
    Workers int
    Metadata, Strict, Overwrite bool
    Compression string
}
type Mode uint8
const (
    Execute Mode = iota
    Simulate
)
type Status uint8
const (
    Converted Status = iota
    Degraded
    Skipped
    Failed
    Cancelled
)
type ItemResult struct {
    Source, Destination, Sidecar string
    Status Status
    Width, Height int
    Resolution pcd.Resolution
    Depth pcd.BitDepth
    Warnings []string
    Err, CleanupErr error
}
type Summary struct {
    Total, Converted, Degraded, Skipped, Failed int
    CancelledOrNotStarted int
    DiscoveryErrors []error
    CleanupErrors []error
}
type Event struct {
    Phase string
    Total, Completed int
    Item *ItemResult
    Message string
}
func Run(ctx context.Context, opts Options, mode Mode,
    report func(Event)) (Summary, error)
~~~

Run is synchronous for the caller; GUI calls it from a GoYUI job. Existing bounded workers remain internal. Serialize reports in the coordinator, never concurrently invoke the callback. Events contain immutable values and no image buffers. A nil callback is valid. Separate simulated item events from real conversion outcomes (simulation must never increment Converted). The simulation summary may use explicit planned/skipped/invalid counters or a separate PlanSummary. The public boundary must represent all warnings, cleanup errors, and partial success. An error is returned for fatal discovery, failed items, cleanup errors or cancellation; retain a summary for partial work. CLI maps cancellation to 130, invalid flags to 2, processing failures to 1, otherwise 0, preserving current precedence. GUI reports cleanup failure even if CLI cancellation exit code is 130.

Do not change PCD options, file naming, compression or output format as a side effect of moving code. Preserve current info mode via shared metadata-reading/discovery helpers. No new GUI info mode is required.

## 6. Window and widgets

Initial size approximately 820 x 560 logical pixels; resizable, DPI-aware, keyboard navigable. Use GoYUI Fluent theme, 16 px padding and 8–12 px gaps. Adapt to narrow windows using columns and scrolling; no absolute positioning.

~~~text
PCD to PNG Converter
------------------------------------------------------------
Source file or folder
[ selected path                              ] [File] [Folder]
Drop a PCD image or directory here
Destination directory
[ selected path                                      ] [...]
Resolution [Maximum available v]   Depth [16 bit v]
[ ] JSON metadata sidecar           [ ] Overwrite existing
[ ] Strict resolution              Workers [2 v]
Compression [Default v]
[ Convert to PNG ] [ Dry run ] [ Cancel ]
Converting IMG0042.PCD          42 / 98
[=====================------------------------]
Recent log messages (five lines)                 [View log]
------------------------------------------------------------
Converted 41 | Warnings 1 | Skipped 0 | Failed 0
~~~

| Component | Binding / action | Requirement |
|---|---|---|
| Source picker | string path | File and folder selection; case-insensitive PCD filter |
| DirectoryPicker | destination string | Existing or creatable writable directory |
| FileDropZone or picker DragDrop | source path | Exactly one file or directory; reject ambiguous multi-drop |
| ComboBox | resolution key | auto, base/16, base/4, base, 4base, 16base, 64base |
| ComboBox | depth key | 16 default, 8 optional |
| CheckBox | sidecar bool | Off by default; embedded PNG metadata always preserved |
| CheckBox | overwrite bool | Off by default |
| CheckBox | strict bool | Off by default |
| ComboBox | workers key | Default 2; 1 for optical media or low memory |
| ComboBox | compression key | Existing CLI compression choices |
| JobActions | shared Job | Execute, simulate, cancel |
| JobProgress | shared Job | Indeterminate discovery, normalized conversion progress |
| LogPreview | shared Job | Five lines, bounded memory |
| LogViewer | shared Job | Scrollable, paged, copyable full log |
| StatusBar | shared Job | Counts and terminal result |
| Window OnClose | Job.CanClose | Prevent premature destruction |

Use only the required GoYUI components. If a mixed file/folder picker is not available, compose separate FilePicker and DirectoryPicker controls that update the same source value; ensure both present the same selected path. If native dialogs are not implemented, use GoYUI's shared filesystem picker fallback, not an application-specific toolkit. Drag/drop is a framework dependency, not an excuse to add direct GoGPU calls. Clearly identify unavailable functions at the feasibility gate.

## 7. Fluent integration sketch

This is illustrative code using the proposed GoYUI v1.5 vocabulary, not a compilable example against an existing release. Resolve exact names and signatures against the pinned implementation. Do not invent framework methods merely to make this example compile.

~~~go
import (
    "context"
    yui "github.com/archeopternix/goyui"
    "github.com/archeopternix/goyui/components"
)

func run() error {
    source := yui.NewValue("")
    destination := yui.NewValue("")
    job := components.NewJob("Convert to PNG",
        func(ctx context.Context, j *components.Job) error {
            // Use one immutable options snapshot captured before dispatch.
            return executeConversion(ctx, j)
        })
    return yui.Window("PCD to PNG Converter").
        Size(820, 560).Theme(yui.Fluent).
        Padding(16).Gap(12).OnClose(job.CanClose).Children(
            components.FilePicker("Source file").Bind(source).
                Accept("pcd").DragDrop(true).EnabledWhen(job.Idle()),
            components.DirectoryPicker("Source folder").Bind(source).
                EnabledWhen(job.Idle()),
            components.DirectoryPicker("Destination").Bind(destination).
                EnabledWhen(job.Idle()),
            // Compose typed resolution/depth/metadata/worker controls.
            components.JobActions(job).Simulation(true).Cancel(true),
            components.JobProgress(job),
            components.LogPreview(job).Lines(5).Viewer(true).Grow(1),
            components.StatusBar(job),
        ).Run()
}
~~~

Implement the omitted controller and options controls before calling the GUI complete. The default framework JobActions start path must offer a synchronous pre-dispatch validation and snapshot hook or equivalent application-controlled start mechanism. If unavailable, extend the generic GoYUI job contract upstream before integration. Do not read multiple mutable UI values in a worker and pretend they form an atomic snapshot.

## 8. State and lifecycle

One controller instance owns typed GoYUI Value bindings, active immutable Options and the Job. No global mutable state. UI callbacks are short; filesystem discovery and conversion run off the UI thread. Disable source, destination and options while running/cancelling. Validate required fields and enum selections synchronously; perform expensive validation in the worker. Prevent duplicate starts including keyboard and programmatic events. Snapshot before dispatch and reject stale callbacks from previous runs.

State transitions: idle -> validating -> discovering -> planning -> converting -> completed/failed; active -> cancelling -> cancelled/failed. Validation failure returns to editable state with actionable message. Dry run ends after planning and reporting. Terminal updates must be delivered exactly once and only after workers and cleanup finish. The next run resets counts and progress, not the selected paths. Closing during work prompts to cancel or keep running, never blocks UI waiting for workers. If the framework cannot implement asynchronous confirmation, refuse closure until cancellation completes.

Use GoYUI Value updates and dispatcher contract. Coalesce routine progress updates; never drop result or error events. Dispose subscriptions and log viewer reads on close. No polling loop that rebuilds the entire window. Avoid retaining image buffers or per-pixel events in the UI.

## 9. Discovery, validation and output

Reuse discover and planJobs rather than reproducing format logic. Preserve current unique PHOTO_CD/IMAGES or IMAGES preference, recursive fallback, exclusion of IPE, RIGHTS, symlinks, OVERVIEW.PCD and destination subtree. Preserve relative directories and original filename stems. Reject explicit symlinks and unsafe destination paths. Do not copy IPE companions to output or strip them from the source; decoder locates them. Treat PCD extension as a selection filter, not proof of valid image data.

Require explicit destination in GUI to avoid writing to a read-only disc by default; CLI default behavior stays unchanged. Source selection can suggest a writable destination but never create it. Picker cancel leaves existing state intact. Dry run performs discovery and collision planning without creating output directories, PNGs or sidecars. Show planned paths, existing-output skips and conflicts. Logs are allowed only outside the output tree in application log storage.

Preserve case-insensitive output collision detection and directory/file conflicts. With sidecars enabled, an existing PNG or JSON skips the entire item unless overwrite is explicitly selected. Overwrite requires user confirmation before actual conversion; do not silently change the checkbox. No per-file dialogs from worker threads. Keep source files read-only. Report partial discovery failures and continue with valid inputs where existing CLI does.

## 10. PNG fidelity and publication

Call pcd.DecodeFile with selected native resolution, depth, Strict, SRGB and D65. Preserve orientation and actual dimensions. Validate returned image depth, color space and resolution. No resizing, filtering, color correction or recompression via GUI rendering. Default 16-bit, highest usable native resolution; 8-bit is explicit. Include sRGB and existing selected metadata chunks, optional JSON. Keep PNG compression lossless; it affects size/time only.

Reuse existing temporary-file lifecycle and publication behavior. Check cancellation before publication, finish cleanup, report sidecar errors even when PNG has already been published. Do not claim PNG and JSON publication is atomic as a pair. Preserve no-overwrite checks and exclusive creation fallback; document existing race limitations and potential partial copies after forced shutdown. Completed files remain after cancellation. Do not delete a user-owned destination to roll back a batch.

## 11. Parallelism and progress

Existing processJobs uses bounded workers and a result channel. Extract the coordinator with typed results instead of stdout/stderr. At most min(workers, job count) conversions run simultaneously. Default two; advise one for large 64Base files or optical drives. Validate positive worker count and use a conservative GUI range (1–4 initially). Do not increase decoder-internal concurrency in this task.

Indeterminate progress during discovery; after planning set total to all planned jobs. Progress equals terminal item count divided by total, where each converted/degraded/skipped/failed/cancelled item counts once. Degraded is a subset of converted, not an extra completed item. Cancellation may leave unstarted jobs; report their count separately and do not display 100% success. A zero-job plan is an informative failure, not division by zero. No fake per-image percentage without a real decoder API. Log actual resolution and warnings.

## 12. Logging and errors

Use GoYUI generic log preview/viewer; application owns file naming and structured conversion events. Store logs in a writable per-user application directory, not the disc or conversion destination. One uniquely named UTF-8 log per run with timestamp, mode, source, destination, selected options, decoder version, item outcomes and final summary. Logs contain local paths; no telemetry or network submission. If log creation fails, notify the user and retain a bounded visible summary; do not silently claim a complete log exists.

Use bounded preview (five lines), paged full viewer and copy support per GoYUI specification. Serialize writes, preserve UTF-8 and flush/close at terminal state. Errors should distinguish missing source, unreadable disc, no images, invalid destination, collisions, decode failure, degraded resolution, publication/cleanup failure and cancellation. Never display success for a failed sidecar or cleanup. Preserve diagnostic details in log and provide concise UI message.

## 13. Dependencies and readiness gate

GoYUI main currently contains only the v1.5 specification. Implement and publish its minimum native core and desktop components first. Required: window, fluent layout, typed values, text fields, buttons, combobox, checkbox, file/directory selection, drag/drop, Job, JobActions, JobProgress, LogPreview, LogViewer, status bar, confirmation dialog and close guard. Verify dispatcher behavior and build with CGO_ENABLED=0 on target platforms. No YAML loader, schema generator, widget registry or remote widget installer is necessary for this native application.

If a required component is absent, implement it generically in GoYUI or explicitly document the blocked integration; do not replace GoYUI with direct GoGPU code in pcdgopng. Pin the verified module revision and run go mod tidy and go mod verify. Verify that every linked dependency is compatible with GPL-2.0-only. Preserve decoder pin unless a separate justified upgrade is needed.

## 14. Build and delivery

Windows (PowerShell):
~~~powershell
$env:CGO_ENABLED = "0"
go build -o pcdgopng.exe .
go build -o pcdgopng-gui.exe ./cmd/pcdgopng-gui
~~~

Linux/macOS:
~~~sh
CGO_ENABLED=0 go build -o pcdgopng .
CGO_ENABLED=0 go build -o pcdgopng-gui ./cmd/pcdgopng-gui
~~~

Use Go 1.27 as repository target. Cross-build only platforms supported by the pinned GoYUI backend. A successful cross-build is not runtime verification. Prioritize native Windows validation; check Linux and macOS separately. Keep executables out of Git. Optional Windows GUI subsystem linker flags only after verifying error reporting without a console. Document both executables and dependency license notices. Preserve existing CLI usage and installation.

## 15. Implementation sequence

1. Confirm baseline and exact GoYUI revision; record required component availability and blockers. Do not start frontend code against documentation alone.
2. Extract internal/convert without behavior changes. Separate console formatting from job coordination. Rebuild CLI and compare documented outputs.
3. Implement immutable options snapshot, typed events, simulation result reporting and cancellation contract. Verify CLI exit code parity.
4. Compose GoYUI window with typed bindings, source/destination selectors and option controls. Use common widgets and no direct backend imports.
5. Connect generic jobs, progress, logging and close handling. Ensure controller state remains responsive with bounded resources.
6. Verify output and behavior parity on real PCD files, including 64Base and IPE. Exercise errors and interruption.
7. Update README, dependency versions and notices, build instructions and limitations. Report changed files and code size.

Estimated application effort after GoYUI readiness: 2–3 hours extraction, 2–4 hours controller and events, 2–4 hours fluent GUI, 2–4 hours manual verification and documentation (8–15 hours total). Framework development is excluded and is a separate dependency; estimate is not measured.

## 16. Acceptance checklist

- Existing CLI options, info, dry-run, exit codes and output naming unchanged.
- Single PCD, folder tree and mounted Photo CD selectable; Unicode paths and picker cancel supported.
- Drag/drop uses same validation as picker; rejects multiple paths without losing prior selection.
- 8-bit and 16-bit PNG pixels match CLI for same source/options; native orientation, sRGB and metadata preserved.
- 64Base with IPE works; missing or damaged extensions follow decoder strict/permissive behavior.
- Output collision, existing PNG/JSON, overwrite and read-only disc scenarios retain CLI semantics.
- Dry run creates no conversion outputs or destination folders.
- Conversion does not block UI; cancel stops scheduling and waits for cleanup; no double start.
- Progress and terminal counts reconcile, degraded subset not double counted; failed cleanup visible.
- Full log remains accessible and bounded preview does not retain large logs.
- Window close while busy is guarded; completed outputs preserved.
- Both executables build with CGO_ENABLED=0; no direct GoGPU imports in application code.
- No new automated unit or integration tests unless explicitly requested, per AGENTS.md. Perform gofmt, go build, go vet and go mod verify; report manual checks actually performed, not assumed.
- No application implementation or dependency change is authorized by the documentation-only commit itself.

## 17. Open decisions and risks

GoYUI is not implemented at the inspected revision; exact API, picker and drag/drop support, UI dispatcher behavior and runtime platform compatibility remain open. The proposed shared converter signatures are design contracts, not existing code. A full mixed-file selection widget, generic pre-dispatch snapshot hook and terminal partial-success presentation may require upstream additions. The original CLI validation claims are from its README, not independently repeated during this documentation revision. Physical optical drive verification remains necessary. The default explicit destination, optional dry-run button, worker range and 820 x 560 window are design choices for this version; adjust only without weakening safety or existing CLI behavior.

## 18. References

- https://github.com/archeopternix/pcdgopng/tree/main
- https://github.com/archeopternix/pcdgopng/blob/main/docs/pcdgopng_concept_v1.1.md
- https://github.com/archeopternix/goyui/blob/main/goyui-implementation-concept-v1.5.md
- https://github.com/archeopternix/pcd_decode_go

End of specification.
