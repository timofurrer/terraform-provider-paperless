// Copyright Timo Furrer 2026
// SPDX-License-Identifier: MPL-2.0

package api

// OcrTemplatesPath is the collection path of OCR templates.
const OcrTemplatesPath = "/ocr_templates/"

// OcrTemplate is an OCR template as returned by /api/ocr_templates/ (read with
// ?full_perms=true for the permissions).
//
// The API also returns sample_document, which only the editor of the web UI
// uses. It is not decoded and never sent, so updates keep it.
type OcrTemplate struct {
	ID                int64             `json:"id"`
	Name              string            `json:"name"`
	Match             string            `json:"match"`
	MatchingAlgorithm int64             `json:"matching_algorithm"`
	IsInsensitive     bool              `json:"is_insensitive"`
	SourceWidth       int64             `json:"source_width"`
	SourceHeight      int64             `json:"source_height"`
	Enabled           bool              `json:"enabled"`
	CombineFormats    map[string]string `json:"combine_formats"`
	Zones             []OcrTemplateZone `json:"zones"`
	Ownership
}

// OcrTemplateRequest is the body to create (POST) or update (PATCH) an OCR
// template. Zones and CombineFormats must not be nil: null is rejected, and
// both replace the stored ones.
type OcrTemplateRequest struct {
	Name              string            `json:"name"`
	Match             string            `json:"match"`
	MatchingAlgorithm int64             `json:"matching_algorithm"`
	IsInsensitive     bool              `json:"is_insensitive"`
	SourceWidth       int64             `json:"source_width"`
	SourceHeight      int64             `json:"source_height"`
	Enabled           bool              `json:"enabled"`
	CombineFormats    map[string]string `json:"combine_formats"`
	Zones             []OcrTemplateZone `json:"zones"`
	OwnershipRequest
}

// OcrTemplateZone is a zone of an OCR template, in requests and responses. An
// update creates all zones anew, so their IDs change.
type OcrTemplateZone struct {
	ID          int64  `json:"id,omitempty"`
	Name        string `json:"name"`
	Target      string `json:"target"`
	CustomField *int64 `json:"custom_field"`
	// Page is 1-based, -1 is the last page and null the first one.
	Page             *int64 `json:"page"`
	X                int64  `json:"x"`
	Y                int64  `json:"y"`
	Width            int64  `json:"width"`
	Height           int64  `json:"height"`
	OcrLanguage      string `json:"ocr_language"`
	Transform        string `json:"transform"`
	DateFormat       string `json:"date_format"`
	ValidationRegex  string `json:"validation_regex"`
	Order            int64  `json:"order"`
	ZoneSourceWidth  *int64 `json:"zone_source_width"`
	ZoneSourceHeight *int64 `json:"zone_source_height"`
}
