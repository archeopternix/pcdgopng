# PCD to PNG Converter — desktop wizard

The [GoYUI desktop app](../cmd/pcdgui/) and CLI use [the same conversion engine](../internal/convert/) for discovery, option defaults and validation, output planning, worker scheduling and PNG export. The [converter specification](pcdgopng_concept_v1.1.md) defines the shared output rules. The desktop app owns navigation, preferences, dialogs and progress display.

The resizable window opens at 820 × 590 logical pixels with a minimum size of 640 × 480. The top row highlights the current stage. A fixed bottom bar shows status above the navigation buttons.

| Stage or batch state | Left | Right |
| --- | --- | --- |
| Add Files | — | Next |
| Configure | Back | Convert |
| Running | Cancel | Exit |
| Cancelling | Cancel (disabled) | Exit |
| Cancelled or completed with errors | Back | Exit |
| Completed successfully | NEW | Exit |

## 1. Add Files

The file table accepts drops even when it already contains files. When empty, it displays this prompt in the table body.

> Drop PCD files, folders, or a mounted Photo CD

**Add file** supports multiple selections. **Add folder** uses the same recursive discovery as a folder drop. The table shows file name, size, source and a remove action. Click **×** or press **Delete** to remove a row without changing the source file.

The app ignores duplicate paths. The status line reports the file count and total size, scanning progress, skipped inputs or discovery problems. **Next** is enabled when discovery finishes with at least one queued file.

Double-click a row or press **F2** to open the [Photo Editor](../README.md#desktop-usage) for that image. Edits apply only to the individual export.

## 2. Configure

The destination follows the first queued file’s directory until the user edits it, drops a folder onto the field or selects **Choose…**. For read-only media, choose a writable output folder. **Convert** stays disabled while the app checks the folder and whenever the folder is missing or unwritable.

| Option | Choices | Initial default |
| --- | --- | --- |
| Resolution | Maximum available, Base/16, Base/4, Base, 4Base, 16Base, 64Base | Maximum available |
| Depth | 16 bit, 8 bit | 16 bit |
| Workers | 1, 2, 4, 8 | 2 |
| Compression | default, none, fast, best | default |
| JSON metadata sidecar | On or off | Off |
| Overwrite existing files | On or off | Off |
| Strict resolution | On or off | Off |

The inline summary shows the file count, destination, depth, resolution and worker count. The status line reports destination validity. **Back** preserves the queue and settings. **Convert** starts the entire batch and saves the seven options in the user’s settings directory. The file list and destination are session-specific.

## 3. Progress

The progress bar shows the fraction of files processed. The table shows status, input file, output file and progress for each row. Select a row to inspect its path, warnings or errors. A failed file does not stop the remaining jobs.

**Cancel** asks for confirmation, stops scheduling new files and lets active conversions finish. Remaining rows show **Not started**. **Exit** also asks for confirmation during active work and waits for cleanup.

The final status summarizes conversions, skips, failures and any warnings or unstarted files. **Open folder** opens the destination. After cancellation or errors, **Back** returns to Configure with the queue and settings intact. A retry applies the normal overwrite and skip rules to the full queue. After success, **NEW** clears the queue and returns to Add Files.

## Application icon

The [master image](../img/pcd-to-png-app-icon.png) supplies the [PNG and Windows icon assets](../cmd/pcdgui/icons/) at 16, 24, 32, 48, 64, 128 and 256 pixels. The Windows executable includes the multi-size icon for Explorer, the taskbar and the title bar.

