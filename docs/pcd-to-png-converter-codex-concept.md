# PCD to PNG Converter: Redesign Concept for Codex

## 1. Goal

Redesign the PCD to PNG Converter as a three-stage wizard. The user drops or adds Photo CD (PCD) files, configures the output, and converts them while watching per-file progress. Every stage uses the same bottom button bar with a status line.

**Assumed stack:** go with github.com/archeopternix/goyui

---

## 2. App Icon

- **Concept:** A Photo CD disc on the left, an arrow, and a PNG page on the right.
- **Style:** Flat, rounded-square background in Windows blue `#0078D4`, white and light-blue foreground, subtle depth. No text.
- **Sizes to export:** 16, 24, 32, 48, 64, 128, 256 px, plus a multi-size `.ico` for the executable and window title bar.
- **Legibility:** The disc and arrow must still read at 16 px.
- **Asset:** `img/pcd-to-png-app-icon.png` (master, 1024 px recommended for export).

---

## 3. Global Layout

Window: about 820 × 590 px, resizable, minimum 640 × 480.

```
┌──────────────────────────────────────────────────────────┐
│ PCD to PNG Converter                          [–][□][×]  │
├──────────────────────────────────────────────────────────┤
│  [ Stage content ]                                       │
│                                                          │
├──────────────────────────────────────────────────────────┤
│  Status text                                             │
│  [ left button ]                         [ right button ] │
└──────────────────────────────────────────────────────────┘
```

- **Stepper:** A small "1 Add · 2 Configure · 3 Convert" indicator sits at the top of the content area. The current step is highlighted.
- **Button bar:** Fixed at the bottom. It contains one status line and two buttons (left and right). Stage 1 has only a right button.
- **Status text:** Left-aligned above the buttons, 12 px, secondary color. It updates on every state change (see section 7).
- **Keyboard:** `Enter` triggers the primary (right) button when enabled. `Esc` triggers the left button (Back) or Exit in Stage 1 and 3. Tab order follows the visual order.

---

## 4. Stage 1: Add Files

**Purpose:** Collect the input. Accept drag-and-drop of PCD files, folders, or a mounted Photo CD. Allow manual adding.

**Content:**
- Large drop zone with the text "Drop PCD files, folders, or a mounted Photo CD here" and a dashed border. It highlights while a drag is over it.
- Toolbar above the list: **Add file** (opens a file picker filtered to `*.pcd`) and **Add folder** (optional, recommended).
- File list (table): columns **File**, **Size**, **Source** (dropped / added / folder), and a remove icon per row.
- Empty state: "No files added yet."
- Counter: "3 files · 48.2 MB" in the status line.

**Button bar:**
| Position | Label | Enabled when |
|---|---|---|
| Right | **Next** | At least one valid PCD file is in the list |

**Validation:**
- Ignore non-PCD files and show a count: "2 files skipped (not PCD)."
- Duplicates are removed automatically by full path.
- If a folder has no PCD files, show a status message: "No PCD files found in folder."

---

## 5. Stage 2: Destination and Configuration

**Purpose:** Choose where the PNG files go and set conversion options. This is the original Config popover, moved inline so it is visible at all times.

**Destination**
- Text field showing the destination path, plus a **Choose…** button.
- **Default:** the input directory. If the input is a mix of folders, use the folder of the first file. Show a hint: "Defaults to the source folder."
- Validate that the path exists and is writable. Show an inline error if not.

**Configuration (two-column grid, same options as the original Config popover):**

| Option | Control | Values | Default |
|---|---|---|---|
| Resolution | Dropdown | Maximum available, Base (768×512), Base/4, Base/16 | Maximum available |
| Depth | Dropdown | 8 bit, 16 bit | 16 bit |
| Workers | Dropdown | 1, 2, 4, 8 | 2 |
| Compression | Dropdown | default, none, fast, best | default |
| JSON metadata sidecar | Checkbox | on / off | off |
| Overwrite existing files | Checkbox | on / off | off |
| Strict resolution | Checkbox | on / off | off |

Add a short help tooltip for each option. Strict resolution: "Fail the file if the requested resolution is not available."

**Summary line:** "12 files → /photos/out · 16 bit · Maximum available · 2 workers"

**Button bar:**
| Position | Label | Action |
|---|---|---|
| Left | **Back** | Return to Stage 1, keep the file list |
| Right | **Convert** | Validate the destination and start Stage 3. Disabled if the destination is invalid. |

---

## 6. Stage 3: Conversion Progress

**Purpose:** Show overall and per-file progress.

**Content:**
- Overall progress bar with percentage, for example "5 / 12 files · 42%".
- Table with columns **Status**, **File**, **Output**, **Progress** (per-file bar or status). Status icons: queued (grey), converting (blue spinner), done (green check), failed (red x), skipped (amber).
- Failed rows show the error message on hover or in a detail line. Do not stop the batch for one failed file.
- Worker count is respected: at most N files show "converting" at the same time.

**Status text examples:**
- "Converting 3 of 12 · 2 workers"
- "Done. 11 converted, 1 failed."
- "Cancelled. 4 converted, 8 not started."

**Button bar:**
| Position | Label | Behavior |
|---|---|---|
| Left | **NEW** | Clears the list and returns to Stage 1. While running, this button is replaced by **Cancel** (asks for confirmation). |
| Right | **Exit** | Closes the app. While running, ask for confirmation first. |

When the batch finishes, add a **Open folder** link in the status text.

---

## 7. State and Status Text Reference

| Stage | State | Status text |
|---|---|---|
| 1 | No files | "Drop PCD files or click Add file to start." |
| 1 | Files added | "3 files · 48.2 MB" |
| 1 | Files skipped | "3 files added, 2 skipped (not PCD)." |
| 2 | Ready | "Destination: /photos/out. Settings are applied to all files." |
| 2 | Invalid destination | "Destination not writable. Choose another folder." |
| 3 | Running | "Converting 3 of 12 · 2 workers" |
| 3 | Done | "Done. 12 converted, 0 failed." |
| 3 | Cancelled | "Cancelled. 4 converted, 8 not started." |

---

## 8. Visual Design

- **Font:** Segoe UI Variable (Windows 11), 13 px body, 16 px stage titles.
- **Colors:** Accent `#0078D4`, background `#FFFFFF`, table header `#E5E5E5`, secondary text `#605E5C`, success `#107C10`, error `#D13438`, warning `#CA5010`.
- **Buttons:** Primary (accent fill, white text) for Next and Convert. Secondary (outlined) for Back, NEW, and Exit.
- **Spacing:** 16 px outer margin, 12 px between sections, 8 px in toolbars.
- **Dark mode:** Follow the system setting.
- **Animation:** Stage transitions use a 150 ms slide or fade. Respect the reduced-motion setting.

---

## 9. Accessibility

- All controls have accessible names. Status text is announced when it changes.
- Contrast meets WCAG AA (4.5:1 for body text).
- Full keyboard operation. No action requires a mouse.
- Scaling: works at 100–200% DPI.

---

## 10. Technical Notes for Implementation

- **Architecture:** `ui/` (widgets per stage), `core/` (conversion engine, no Qt imports), `state/` (wizard state machine: `ADD → CONFIGURE → CONVERT`).
- **Conversion:** Run in a `QThreadPool` or process pool sized by the Workers option. Emit progress signals per file.
- **Cancel:** Finish the current file, skip the rest, and mark them "not started."
- **Config:** Store the last used options in the user settings file. Do not store the file list.
- **Drag and drop:** Accept `file://` URLs from Explorer and mounted volumes. Scan folders recursively.
- **Errors:** Log to a file in the app data folder. Show a short message in the UI.
- **Tests:** Unit tests for the state machine and option validation. Golden-file tests for PNG output (size, bit depth).

---

## 11. Acceptance Criteria

1. Stage 1 shows only **Next** on the right. It is disabled until a valid PCD file is in the list.
2. Stage 2 shows the destination (defaulting to the input folder) and all seven config options inline, with **Back** left and **Convert** right.
3. Stage 3 shows per-file status and progress, with **NEW** left and **Exit** right.
4. The status line updates in every stage, as listed in section 7.
5. Cancelling a batch leaves completed PNG files in place and does not corrupt partially written files.
6. The app icon appears in the title bar, taskbar, and Explorer at all listed sizes.

---

