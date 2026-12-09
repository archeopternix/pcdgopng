# pcdgopng open points

Follow-up to the [converter concept](pcdgopng_concept_v1.1.md) and [desktop concept](pcdgopng_gui_concept_v1.3.md). The [README validation record](../README.md#validation) documents the checks already completed.

## 1. Archive validation

The CLI has recorded 64Base/IPE checks. The Windows GUI and CLI produced identical PNG and JSON files from one genuine 16Base, 16-bit sample.

- [ ] Compare GUI and CLI PNG and sidecar outputs with the same settings at 8 and 16 bits, including a genuine 64Base source with complete IPE companions.
- [ ] Exercise missing and damaged IPE in permissive and strict modes. Verify that the result reports the actual resolution and any fallback warnings, or reports a strict failure where the requested level cannot be decoded.
- [ ] Convert from a physical, OS-mounted Photo CD to a separate writable destination. Record the platform, fixture, settings, and result for each case in the manual acceptance matrix.

## 2. Desktop support

Windows has runtime evidence for conversion, dry run, and busy-window closure. Linux amd64 and macOS arm64 have cross-build evidence.

- [ ] Run the GUI on Linux and macOS and record the results. Verify keyboard navigation, high-DPI layout, Unicode paths, and picker cancellation on the supported desktop platforms where each feature is available.
- [ ] Decide whether editable paths satisfy the Linux release requirements. If browsing is required, define a shared GoYUI picker fallback.

## 3. Folder drag-and-drop

The original GUI concept called for dropping one PCD file or directory. The pinned GoYUI drop target binds one path kind. On Windows, the app accepts a single PCD file drop. Folder sources use the picker or path field.

- [ ] Decide whether folder drops are a release requirement. If required, add a mixed file-or-directory drop target to GoYUI and use it in the GUI. Verify that a single folder is accepted, invalid and multiple paths preserve the current selection, and drop and picker selections share validation.

## 4. Progress during cancellation

The final summary reports cancelled and unstarted items separately. After worker cleanup, the desktop job publishes the final processed fraction using the window lifetime context. [Desktop job implementation](../cmd/pcdgui/conversion.go)

- [x] Publish the final processed-item fraction after worker cleanup.
- [ ] On Windows, cancel a one-worker batch with an image in flight and others queued. Verify that the bar agrees with the terminal counts, including items cancelled in flight, and excludes unstarted items. Check normal completion and cancellation through the close confirmation.

## 5. Concept consistency

- [x] Update the CLI concept to reflect the current command layout, shared conversion package, Go version, and pinned dependencies.
- [x] Document that the CLI dry run writes nothing and that the GUI dry run can write a per-user log outside the destination. Both modes check paths and conflicts. Output writability and IPE integrity are established during conversion.

Archive and platform acceptance remain open. Folder drops and Linux browsing depend on the chosen release requirements. GoYUI's YAML/JSON tooling, code generation, and widget package manager are part of its broader framework roadmap.
