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

Go 1.27.3 or newer is required. The decoder and GoYUI revisions are pinned in
`go.mod`. To build the CLI alone:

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

Open `pcdgui`, enter or choose a source file or folder, and enter or choose a
destination. Windows supports dropping a single `.PCD` file on the window.
Native pickers are available on Windows and macOS. Editable paths also support
mounted Photo CDs and destinations that do not exist yet.

Use **Dry run** to review output paths, existing-file skips, and conflicts.
The desktop dry run can write a per-user log outside the destination.
Conversion checks output writability and IPE integrity.

**Convert to PNG** runs the conversion with the selected settings. Use
**Cancel** to stop scheduling new images and wait for cleanup. The final progress
includes images cancelled in flight and excludes images that never started.
**Open log** shows the active run's paged log. Logs are saved under
`pcdgui/logs` in the operating system's per-user configuration directory.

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

On Windows, the desktop app and CLI produced identical PNG and JSON files
from the same genuine PCD at 16Base and 16-bit. The GUI dry run left its
destination untouched. Closing during a batch showed the cancellation
confirmation, waited for cleanup, and allowed the subsequent idle close.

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
app, include the pinned GoYUI and graphics dependencies and the Windows patch
when applicable.
