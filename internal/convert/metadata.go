// SPDX-License-Identifier: GPL-2.0-only

package convert

import (
	"encoding/json"
	"io"
	"path/filepath"
	"strings"
	"time"

	"github.com/archeopternix/pcd_decode_go"
)

// FormatTime formats metadata timestamps in UTC and omits unset timestamps.
func FormatTime(value time.Time) string {
	if value.IsZero() {
		return ""
	}
	return value.UTC().Format(time.RFC3339)
}

type metadataDocument struct {
	SchemaVersion int            `json:"schema_version"`
	Source        sourceMetadata `json:"source"`
	Output        outputMetadata `json:"output"`
	Warnings      []string       `json:"warnings"`
}

type sourceMetadata struct {
	File                 string          `json:"file"`
	SpecificationVersion string          `json:"specification_version,omitempty"`
	AuthoringVersion     string          `json:"authoring_version,omitempty"`
	AdvertisedResolution string          `json:"advertised_internal_resolution,omitempty"`
	AdvertisedWidth      int             `json:"advertised_width,omitempty"`
	AdvertisedHeight     int             `json:"advertised_height,omitempty"`
	OriginalOrientation  int             `json:"original_orientation"`
	ScanTime             string          `json:"scan_time,omitempty"`
	ModificationTime     string          `json:"modification_time,omitempty"`
	Medium               string          `json:"medium,omitempty"`
	ProductIdentity      string          `json:"product_identity,omitempty"`
	Film                 string          `json:"film,omitempty"`
	FilmTermNumber       int             `json:"film_term_number"`
	ProductCode          int             `json:"product_code"`
	GenerationCode       int             `json:"generation_code"`
	Scanner              scannerMetadata `json:"scanner"`
	WorkstationVendor    string          `json:"workstation_vendor,omitempty"`
	PhotoFinisher        string          `json:"photo_finisher,omitempty"`
	SBASignature         string          `json:"sba_signature,omitempty"`
	SBARevision          string          `json:"sba_revision,omitempty"`
	SBACommand           string          `json:"sba_command,omitempty"`
	CopyrightStatus      uint8           `json:"copyright_status"`
	CopyrightFile        string          `json:"copyright_file,omitempty"`
	CompressionClass     int             `json:"compression_class"`
	IPEAdvertised        bool            `json:"ipe_advertised"`
}

type scannerMetadata struct {
	Vendor       string  `json:"vendor,omitempty"`
	Product      string  `json:"product,omitempty"`
	Serial       string  `json:"serial,omitempty"`
	Firmware     string  `json:"firmware,omitempty"`
	FirmwareDate string  `json:"firmware_date,omitempty"`
	PixelSizeUM  float64 `json:"pixel_size_um,omitempty"`
}

type outputMetadata struct {
	File         string `json:"file"`
	Resolution   string `json:"resolution"`
	Width        int    `json:"width"`
	Height       int    `json:"height"`
	BitDepth     int    `json:"bit_depth"`
	ColorSpace   string `json:"color_space"`
	WhiteBalance string `json:"white_balance"`
}

func metadataWarnings(source string, warnings []string) []string {
	if len(warnings) == 0 {
		return nil
	}
	// The decoder can include OS paths in read errors. Keep full diagnostics on stderr.
	pairs := []string{source, filepath.Base(source)}
	directory := filepath.Dir(source)
	if strings.EqualFold(filepath.Base(directory), "IMAGES") {
		directory = filepath.Dir(directory)
	}
	if directory != filepath.Dir(directory) {
		pairs = append(pairs, directory+string(filepath.Separator), "", directory, filepath.Base(directory))
	}
	redact := strings.NewReplacer(pairs...)
	text := make([]string, len(warnings))
	for i, warning := range warnings {
		text[i] = redact.Replace(warning)
	}
	return text
}

func writeJSONMetadata(dst io.Writer, sourceFile, outputFile string, metadata pcd.Metadata,
	resolution pcd.Resolution, width, height, depth int, warnings []string) error {
	source := sourceMetadata{
		File:                 sourceFile,
		SpecificationVersion: metadata.SpecificationVersion,
		AuthoringVersion:     metadata.AuthoringVersion,
		OriginalOrientation:  metadata.Orientation,
		ScanTime:             FormatTime(metadata.ScanTime),
		ModificationTime:     FormatTime(metadata.ModificationTime),
		Medium:               metadata.Medium,
		ProductIdentity:      metadata.ProductIdentity,
		Film:                 metadata.Film,
		FilmTermNumber:       metadata.FilmTermNumber,
		ProductCode:          metadata.ProductCode,
		GenerationCode:       metadata.GenerationCode,
		Scanner: scannerMetadata{
			Vendor:       metadata.ScannerVendor,
			Product:      metadata.ScannerProduct,
			Serial:       metadata.ScannerSerial,
			Firmware:     metadata.ScannerFirmware,
			FirmwareDate: metadata.ScannerFirmwareDate,
			PixelSizeUM:  metadata.ScannerPixelSize,
		},
		WorkstationVendor: metadata.WorkstationVendor,
		PhotoFinisher:     metadata.PhotoFinisher,
		SBASignature:      metadata.SBASignature,
		SBARevision:       metadata.SBARevision,
		SBACommand:        metadata.SBACommand,
		CopyrightStatus:   metadata.CopyrightStatus,
		CopyrightFile:     metadata.CopyrightFile,
		CompressionClass:  metadata.CompressionClass,
		IPEAdvertised:     metadata.IPEAdvertised,
	}
	if metadata.MaxResolution != pcd.Auto {
		source.AdvertisedResolution = metadata.MaxResolution.String()
		source.AdvertisedWidth, source.AdvertisedHeight = metadata.Width, metadata.Height
	}
	if warnings == nil {
		warnings = []string{}
	}
	document := metadataDocument{
		SchemaVersion: 1,
		Source:        source,
		Output: outputMetadata{
			File:         outputFile,
			Resolution:   resolution.String(),
			Width:        width,
			Height:       height,
			BitDepth:     depth,
			ColorSpace:   "sRGB",
			WhiteBalance: "D65",
		},
		Warnings: warnings,
	}
	encoder := json.NewEncoder(dst)
	encoder.SetIndent("", "  ")
	return encoder.Encode(document)
}
