# pcdgopng

`pcdgopng` converts Kodak Photo CD (`.PCD`) images to lossless PNG using the
[`pcd_decode_go`](https://github.com/archeopternix/pcd_decode_go) decoder. It
accepts an individual image, a directory tree, or a mounted Photo CD. The
decoder handles PCD interpretation, color conversion, orientation, native
resolution selection, and associated IPE files; this program handles discovery
and output.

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
skips, and collisions without decoding pixels or creating files.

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

Requires Go 1.27 or newer. The decoder revision is pinned in `go.mod`.
Set `CGO_ENABLED=0` for a pure-Go build.

```powershell
$env:CGO_ENABLED = "0"
go build -o pcdgopng.exe .
```

For large 64Base images, memory use can be substantial. `-workers 1` reduces
peak memory and may suit optical drives better than the default of two workers.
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

Built with Go 1.27 and `CGO_ENABLED=0` for Windows, Linux, and macOS on
amd64 and arm64. `go vet ./...` and `go mod verify` passed.

Manual Windows checks on genuine Photo CD files verified every RGB sample
against the decoder at 8-bit Base/16, 16-bit 16Base, and 16-bit 64Base with
IPE. The 64Base output measured 4096 × 6144. PNG chunk checksums, sRGB and
iTXt tags, JSON metadata, and source checksums were verified. Manual checks
also covered strict and permissive fallback, mixed batches, destination
collisions, skip and overwrite behavior, and cleanup on interruption.
Optical drive behavior still needs a check with physical media.

## License

The original Go CLI and the combined executable are licensed under the
GNU General Public License, version 2 only ([LICENSE](LICENSE)). The
[third-party notices](NOTICE) cover the C++ reference and the decoder.

When distributing the executable, include the complete corresponding source
for the CLI and the pinned decoder revision, the files needed to build it,
and the applicable copyright and license notices.
