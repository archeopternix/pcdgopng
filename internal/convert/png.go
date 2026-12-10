// SPDX-License-Identifier: GPL-2.0-only

package convert

import (
	"context"
	"encoding/binary"
	"errors"
	"fmt"
	"hash/crc32"
	"image"
	"image/png"
	"io"
	"strings"

	"github.com/archeopternix/pcd_decode_go"
)

var pngSignature = []byte{137, 80, 78, 71, 13, 10, 26, 10}

const (
	pngPrefixSize = 33
	maxTextChunk  = 1 << 20
)

type pngMetadataWriter struct {
	ctx     context.Context
	dst     io.Writer
	prefix  []byte
	depth   int
	alpha   bool
	ready   bool
	entries [][2]string
}

func encodePNG(ctx context.Context, dst io.Writer, img image.Image, source string, metadata pcd.Metadata,
	resolution pcd.Resolution, depth int, warnings []string, compression string, alpha bool) error {
	writer := &pngMetadataWriter{
		ctx:     ctx,
		dst:     dst,
		depth:   depth,
		alpha:   alpha,
		entries: pngTextEntries(source, metadata, resolution, depth, warnings),
	}
	encoder := png.Encoder{CompressionLevel: compressionLevel(compression)}
	if err := encoder.Encode(writer, img); err != nil {
		return err
	}
	if !writer.ready {
		return errors.New("PNG encoder did not produce a complete signature and IHDR")
	}
	return nil
}

func (w *pngMetadataWriter) Write(p []byte) (int, error) {
	if err := w.ctx.Err(); err != nil {
		return 0, err
	}
	buffered := 0
	if !w.ready {
		buffered = min(len(p), pngPrefixSize-len(w.prefix))
		w.prefix = append(w.prefix, p[:buffered]...)
		p = p[buffered:]
		if len(w.prefix) == pngPrefixSize {
			if err := w.writePrefix(); err != nil {
				return buffered, err
			}
		}
	}
	if len(p) == 0 {
		return buffered, nil
	}
	n, err := w.dst.Write(p)
	if n < len(p) && err == nil {
		err = io.ErrShortWrite
	}
	return buffered + n, err
}

func (w *pngMetadataWriter) writePrefix() error {
	if string(w.prefix[:8]) != string(pngSignature) {
		return errors.New("PNG encoder wrote an invalid signature")
	}
	if binary.BigEndian.Uint32(w.prefix[8:12]) != 13 || string(w.prefix[12:16]) != "IHDR" {
		return errors.New("PNG encoder did not write the expected IHDR first chunk")
	}
	expectedCRC := crc32.ChecksumIEEE(w.prefix[12:29])
	if binary.BigEndian.Uint32(w.prefix[29:33]) != expectedCRC {
		return errors.New("PNG encoder wrote an invalid IHDR checksum")
	}
	const truecolor = 2
	const truecolorAlpha = 6
	colorType := w.prefix[25]
	if w.prefix[24] != byte(w.depth) || (colorType != truecolor && !(w.alpha && colorType == truecolorAlpha)) {
		return fmt.Errorf("PNG encoder returned depth %d and color type %d, expected %d-bit RGB",
			w.prefix[24], w.prefix[25], w.depth)
	}
	if err := writeAll(w.dst, w.prefix); err != nil {
		return err
	}
	if err := writePNGChunk(w.dst, "sRGB", []byte{0}); err != nil {
		return err
	}
	for _, entry := range w.entries {
		if err := writeITXt(w.dst, entry[0], entry[1]); err != nil {
			return err
		}
	}
	w.ready = true
	return nil
}

func writePNGChunk(dst io.Writer, chunkType string, data []byte) error {
	if len(chunkType) != 4 || len(data) > maxTextChunk {
		return fmt.Errorf("invalid or oversized PNG chunk %q", chunkType)
	}
	header := make([]byte, 8)
	binary.BigEndian.PutUint32(header[:4], uint32(len(data)))
	copy(header[4:], chunkType)
	crc := crc32.NewIEEE()
	_, _ = crc.Write(header[4:])
	_, _ = crc.Write(data)
	checksum := make([]byte, 4)
	binary.BigEndian.PutUint32(checksum, crc.Sum32())
	for _, part := range [][]byte{header, data, checksum} {
		if err := writeAll(dst, part); err != nil {
			return err
		}
	}
	return nil
}

func writeITXt(dst io.Writer, keyword, text string) error {
	if keyword == "" || len(keyword) > 79 || strings.TrimSpace(keyword) != keyword || strings.Contains(keyword, "  ") {
		return fmt.Errorf("invalid PNG text keyword %q", keyword)
	}
	for _, char := range keyword {
		if char < ' ' || char > '~' {
			return fmt.Errorf("invalid PNG text keyword %q", keyword)
		}
	}
	text = strings.ToValidUTF8(strings.ReplaceAll(text, "\x00", ""), "\uFFFD")
	if len(keyword)+5+len(text) > maxTextChunk {
		return fmt.Errorf("PNG text chunk %q exceeds %d bytes", keyword, maxTextChunk)
	}
	payload := make([]byte, 0, len(keyword)+len(text)+5)
	payload = append(payload, keyword...)
	payload = append(payload, 0, 0, 0, 0, 0)
	payload = append(payload, text...)
	return writePNGChunk(dst, "iTXt", payload)
}

func writeAll(dst io.Writer, data []byte) error {
	if n, err := dst.Write(data); err != nil {
		return err
	} else if n != len(data) {
		return io.ErrShortWrite
	}
	return nil
}

func pngTextEntries(source string, metadata pcd.Metadata, resolution pcd.Resolution, depth int, warnings []string) [][2]string {
	entries := [][2]string{
		{"PCD.Source", source},
		{"PCD.OriginalOrientation", fmt.Sprint(metadata.Orientation)},
		{"PCD.Resolution", resolution.String()},
		{"PCD.BitDepth", fmt.Sprint(depth)},
	}
	if scanTime := FormatTime(metadata.ScanTime); scanTime != "" {
		entries = append(entries, [2]string{"PCD.ScanTime", scanTime})
	}
	if metadata.Film != "" {
		entries = append(entries, [2]string{"PCD.Film", metadata.Film})
	}
	scanner := strings.TrimSpace(strings.Join([]string{metadata.ScannerVendor, metadata.ScannerProduct}, " "))
	if scanner != "" {
		entries = append(entries, [2]string{"PCD.Scanner", scanner})
	}
	if len(warnings) > 0 {
		entries = append(entries, [2]string{"PCD.Warnings", strings.Join(warnings, "\n")})
	}
	return entries
}
