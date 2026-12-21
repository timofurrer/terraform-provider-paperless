// Copyright Timo Furrer 2026
// SPDX-License-Identifier: MPL-2.0

package api

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
)

// ConfigPath is the collection path of the application configuration, a
// singleton: Paperless-ngx keeps exactly one row (ID 1) and answers POST with
// HTTP 405. DELETE on the row does delete it; Paperless-ngx then recreates it
// (with every setting null) the next time it reads its configuration.
const ConfigPath = "/config/"

// ConfigSettings are the instance settings stored in the database (the
// "Configuration" page of the web UI). A nil pointer is null: Paperless-ngx
// then uses the PAPERLESS_* environment variable or its built-in default.
//
// UserArgs and BarcodeTagMapping are JSON fields declared with binary=True:
// the API reads and writes them as JSON-encoded strings ("{\"a\": 1}"), not
// as JSON objects (the OpenAPI schema leaves them untyped). Responses use
// Python's json.dumps formatting.
type ConfigSettings struct {
	OutputType              *string  `json:"output_type"`
	Pages                   *int64   `json:"pages"`
	Language                *string  `json:"language"`
	Mode                    *string  `json:"mode"`
	ArchiveFileGeneration   *string  `json:"archive_file_generation"`
	ImageDPI                *int64   `json:"image_dpi"`
	UnpaperClean            *string  `json:"unpaper_clean"`
	Deskew                  *bool    `json:"deskew"`
	RotatePages             *bool    `json:"rotate_pages"`
	RotatePagesThreshold    *float64 `json:"rotate_pages_threshold"`
	MaxImagePixels          *float64 `json:"max_image_pixels"`
	ColorConversionStrategy *string  `json:"color_conversion_strategy"`
	UserArgs                *string  `json:"user_args"`

	AppTitle *string `json:"app_title"`

	BarcodesEnabled          *bool    `json:"barcodes_enabled"`
	BarcodeEnableTIFFSupport *bool    `json:"barcode_enable_tiff_support"`
	BarcodeString            *string  `json:"barcode_string"`
	BarcodeRetainSplitPages  *bool    `json:"barcode_retain_split_pages"`
	BarcodeEnableASN         *bool    `json:"barcode_enable_asn"`
	BarcodeASNPrefix         *string  `json:"barcode_asn_prefix"`
	BarcodeUpscale           *float64 `json:"barcode_upscale"`
	BarcodeDPI               *int64   `json:"barcode_dpi"`
	BarcodeMaxPages          *int64   `json:"barcode_max_pages"`
	BarcodeEnableTag         *bool    `json:"barcode_enable_tag"`
	BarcodeTagMapping        *string  `json:"barcode_tag_mapping"`
	BarcodeTagSplit          *bool    `json:"barcode_tag_split"`
	BarcodeStoreValues       *bool    `json:"barcode_store_values"`

	RemoteOCREngine   *string `json:"remote_ocr_engine"`
	RemoteOCREndpoint *string `json:"remote_ocr_endpoint"`
	RemoteOCRMode     *string `json:"remote_ocr_mode"`

	AIEnabled             *bool   `json:"ai_enabled"`
	LLMEmbeddingBackend   *string `json:"llm_embedding_backend"`
	LLMEmbeddingModel     *string `json:"llm_embedding_model"`
	LLMEmbeddingEndpoint  *string `json:"llm_embedding_endpoint"`
	LLMEmbeddingChunkSize *int64  `json:"llm_embedding_chunk_size"`
	LLMContextSize        *int64  `json:"llm_context_size"`
	LLMBackend            *string `json:"llm_backend"`
	LLMModel              *string `json:"llm_model"`
	LLMEndpoint           *string `json:"llm_endpoint"`
	LLMOutputLanguage     *string `json:"llm_output_language"`
	LLMRequestTimeout     *int64  `json:"llm_request_timeout"`
}

// SecretMask is what the API returns instead of a stored API key.
const SecretMask = "**********"

// Config is the application configuration as returned by /api/config/.
type Config struct {
	ID int64 `json:"id"`
	// ExternallyConfiguredVariables are the names of all PAPERLESS_*
	// environment variables of the server process, sorted; not only those
	// that correspond to a setting here.
	ExternallyConfiguredVariables []string `json:"externally_configured_variables"`
	// AppLogo is the absolute URL of the uploaded logo (built from the
	// request's host), nil when there is none. Uploading needs multipart.
	AppLogo *string `json:"app_logo"`

	// The API keys are returned as SecretMask when set, as null otherwise.
	LLMAPIKey          *string `json:"llm_api_key"`
	LLMEmbeddingAPIKey *string `json:"llm_embedding_api_key"`
	RemoteOCRAPIKey    *string `json:"remote_ocr_api_key"`

	ConfigSettings
}

// SecretUpdate is an API key in a ConfigRequest. The zero value omits the
// field, which keeps the stored key. With Send set, Value is sent: a string
// replaces the key, nil clears it.
//
// The server also keeps the stored key when it receives a value made of
// asterisks only (the mask echoed back by the web UI), and clears it on an
// empty string.
type SecretUpdate struct {
	Send  bool
	Value *string
}

// IsZero reports whether the field is omitted (for the omitzero tag).
func (s SecretUpdate) IsZero() bool { return !s.Send }

// MarshalJSON encodes the value (a string or null).
func (s SecretUpdate) MarshalJSON() ([]byte, error) { return json.Marshal(s.Value) }

// ConfigRequest is the PATCH body: every setting is sent (nil as null), the
// API keys only as set in their SecretUpdate. app_logo is never sent, so an
// uploaded logo is kept.
type ConfigRequest struct {
	ConfigSettings
	LLMAPIKey          SecretUpdate `json:"llm_api_key,omitzero"`
	LLMEmbeddingAPIKey SecretUpdate `json:"llm_embedding_api_key,omitzero"`
	RemoteOCRAPIKey    SecretUpdate `json:"remote_ocr_api_key,omitzero"`
}

// GetConfig reads the configuration through the list endpoint, which is not
// paginated and returns the singleton row (so its ID need not be known). It
// returns ErrNotFound when the row does not exist.
func GetConfig(ctx context.Context, c *Client) (*Config, error) {
	var all []Config
	if err := c.Get(ctx, ConfigPath, nil, &all); err != nil {
		return nil, err
	}
	if len(all) == 0 {
		return nil, fmt.Errorf("%s: %w", ConfigPath, ErrNotFound)
	}
	return &all[0], nil
}

// EnsureConfig returns the configuration, first letting Paperless-ngx
// recreate the row if it was deleted: the API cannot create it (POST is
// answered with HTTP 405), but reading /api/ui_settings/ goes through the
// server's configuration loader, which creates the missing row.
func EnsureConfig(ctx context.Context, c *Client) (*Config, error) {
	cfg, err := GetConfig(ctx, c)
	if !errors.Is(err, ErrNotFound) {
		return cfg, err
	}
	if err := c.Get(ctx, "/ui_settings/", nil, nil); err != nil {
		return nil, fmt.Errorf("recreating the configuration: %w", err)
	}
	return GetConfig(ctx, c)
}

// UpdateConfig writes the configuration row with the given ID (PATCH).
func UpdateConfig(ctx context.Context, c *Client, id int64, req ConfigRequest) (*Config, error) {
	var cfg Config
	if err := c.Patch(ctx, ConfigPath+itoa(id)+"/", req, &cfg); err != nil {
		return nil, err
	}
	return &cfg, nil
}
