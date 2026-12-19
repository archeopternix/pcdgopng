# pcdgopng

`pcdgopng` converts Kodak Photo CD (`.PCD`) images to lossless PNG using the
[`pcd_decode_go`](https://github.com/archeopternix/pcd_decode_go) decoder. It
accepts an individual image, a directory tree, or a mounted Photo CD. The
decoder handles PCD interpretation, color conversion, orientation, native
resolution selection, and associated IPE files; this program handles discovery
and output.

The command-line executable is `pcdgopng`. The desktop executable is
`pcdgui`. Both use the same conversion code.

## Usage

```text
pcdgopng [options] input
```

Examples:

```text
pcdgopng IMG0001.PCD
pcdgopng -o D:/Fotos/CD001 E:/
pcdgopng -depth 16 -metadata -compression best -o D:/Archiv E:/
pcdgopng -resolution 16base -workers 1 -strict IMG0001.PCD
pcdgopng -dry-run -o D:/Archiv E:/
pcdgopng -info IMG0001.PCD
```

Options must precede the positional input, as with Go's standard `flag`
package. The default output is alongside a single input file, or under the
input directory when processing a tree. For a read-only disc, use `-o` to
choose a writable destination. With `-metadata`, either an existing PNG or
an existing JSON sidecar causes the whole job to be skipped unless
`-overwrite` is specified. PNG files always include an sRGB marker
(perceptual intent) and selected source metadata. `-info` reads headers and
shows the advertised internal resolution. `-dry-run` shows planned paths,
skips, and collisions without decoding pixels or writing to the filesystem.

The default is 16-bit sRGB/D65 and automatic highest usable native resolution.
Use `-depth 8` for 8-bit output. `-resolution` accepts `auto`, `base/16`,
`base/4`, `base`, `4base`, `16base`, and `64base`. An explicit level caps
the decode. `-strict` requires that level and fails if the decoder cannot use
it. A successful decode that produces warnings is marked `WARN`. Details go
to stderr.
Exit status is 0 for success or skips, 1 for processing/discovery failures,
2 for invalid arguments, and 130 for interruption.

Directory discovery prefers a unique `PHOTO_CD/IMAGES` or `IMAGES` directory.
Otherwise it recursively searches the input, excluding `IPE`, `RIGHTS`,
symlinks, and `OVERVIEW.PCD`. An explicit symlink is rejected. A destination
subtree inside the input is excluded, and paths relative to the selected
image directory are preserved in the output. Preserve the complete PCD and
IPE tree when copying a disc so the decoder can locate the 64Base companion
files. The CLI reads files exposed by the operating system, including files
on mounted optical media.

## Build

Go 1.27.3 or newer is required. The decoder, GoYUI, and go-photofilters
revisions are pinned in the module files. Build the CLI directly with Go.

```powershell
$env:CGO_ENABLED = "0"
go build -o pcdgopng.exe ./cmd/cli
```

To build both executables for the current host, run the PowerShell build script.
On Windows it requires Git and produces `dist/pcdgopng.exe` and
`dist/pcdgui.exe`. The script applies GoYUI's close-veto patch to a temporary
copy of the pinned Windows graphics backend.

```powershell
powershell -NoProfile -ExecutionPolicy Bypass -File ./scripts/build.ps1
```

In PowerShell 7 on Linux or macOS, run `./scripts/build.ps1`. The output names
omit `.exe`.

## Desktop usage

1. **Add Files** — Drop files, folders or mounted Photo CDs onto the table,
   or use **Add file** and **Add folder**. Duplicate paths are ignored.
   Click × or press Delete to remove a row from the list. Choose **Next**.
2. **Configure** — The destination follows the first file's folder until you
   edit it, drop a folder onto the field or use **Choose…**. Select a writable
   folder for read-only media. Set resolution, bit depth, workers, compression,
   JSON metadata, overwrite and strict resolution. **Convert** processes
   the entire list. The app remembers the seven options between sessions.
3. **Progress** — Select a row for details. **Cancel** lets active files finish
   and leaves remaining files unstarted. **Exit** asks before stopping active
   work. After cancellation or errors, **Back** preserves the files and
   settings for another attempt. Existing outputs are skipped unless overwrite
   is enabled. After success, **NEW** clears the list.

Double-click a queued PCD image or select it and press F2 to open the **Photo Editor**. Use **Add filter**
to build the filter list on the right. Select a filter to adjust its settings
below the **Original** and **Preview** panes. Use **Up**, **Down**, and
**Remove** to manage the list, or clear **Enabled** to bypass a filter.
**Basic Adjustments** groups brightness, contrast, and color strength.
The panes share zoom and pan. The live preview uses a smaller decode for
high-resolution images.

Select **Save preset** and choose a name and location for the JSON file.
The preset file dialogs start in the open image's folder.
Presets store list membership, order, enabled state, and filter settings.
Older presets load their enabled filters into the list and retain settings
for filters you may add later. Open another PCD image and choose
**Load preset** to replace its current filter draft and refresh the preview.
The same file can be reused across sessions and images. Each image still
uses the export settings chosen in **Configure** and requires its own
full-resolution review.

Select **Review full resolution** to see the result at the configured export
resolution and bit depth. **Save PNG** writes the reviewed image to the
configured destination and uses the existing metadata and overwrite settings.
Geometry filters can produce a PNG with transparency. **Cancel** discards the
draft. To replace an existing PNG, enable **Overwrite existing files** in
**Configure** before opening the editor.

For large 64Base images, memory use can be substantial. `-workers 1` reduces
peak memory and may suit optical drives better than the default of two workers.
In the desktop app, set **Workers** to 1 for the same effect.
Keep the original PCD/IPE files as the archival source; conversion cannot
recover absent image detail.

The CLI rejects case-insensitive output collisions, directory/file conflicts,
and symlinks in destination paths. Another process can change directory
entries between a check and a write.
A sidecar publication error leaves the completed PNG and marks the job as
failed. On filesystems without hard-link support, exclusive creation
protects existing outputs while the new file is copied. A forced shutdown
can leave an incomplete copy or a temporary file named `.pcdgopng-*`.

## Validation

Both commands built with Go 1.27.3 and `CGO_ENABLED=0` for Windows amd64.
Linux amd64 and macOS arm64 cross-builds passed. `go vet ./...` and
`go mod verify` passed.

A Windows amd64 CLI dry run with `-metadata` planned PNG and JSON outputs
for a placeholder `.pcd` with spaces and Unicode in both paths. The source
checksum was unchanged and the missing destination stayed absent.

Earlier Windows checks produced identical PNG and JSON files from the desktop
app and CLI using the same genuine PCD at 16Base and 16-bit.

Earlier CLI checks on genuine Photo CD files verified every RGB sample
against the decoder at 8-bit Base/16, 16-bit 16Base, and 16-bit 64Base with
IPE. The 64Base output measured 4096 × 6144. PNG chunk checksums, sRGB and
iTXt tags, JSON metadata, and source checksums were verified. Manual checks
also covered strict and permissive fallback, mixed batches, destination
collisions, skip and overwrite behavior, and cleanup on interruption.
Optical drive behavior still needs a check with physical media.

## License

The Go CLI and desktop app are licensed under the GNU General Public License,
version 2 only ([LICENSE](LICENSE)). The [third-party notices](NOTICE) cover
the C++ reference, decoder, and desktop dependencies.

When distributing either executable, include its complete corresponding source,
build files, and applicable copyright and license notices. For the desktop
app, include the photo editor module, its pinned filter and graphics
dependencies, and the Windows patch when applicable.
