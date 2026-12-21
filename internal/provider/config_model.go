// Copyright Timo Furrer 2026
// SPDX-License-Identifier: MPL-2.0

package provider

import (
	"context"
	"encoding/json"
	"fmt"
	"reflect"
	"slices"
	"strings"

	"github.com/hashicorp/terraform-plugin-framework/attr"
	"github.com/hashicorp/terraform-plugin-framework/diag"
	"github.com/hashicorp/terraform-plugin-framework/schema/validator"
	"github.com/hashicorp/terraform-plugin-framework/types"
	"github.com/timofurrer/terraform-provider-paperless/internal/api"
)

// configModel is the model of the paperless_config resource. The tfsdk names
// of the settings are the API field names, except for the write-only API
// keys (<field>_wo and <field>_wo_version).
type configModel struct {
	ID                            types.Int64  `tfsdk:"id"`
	ExternallyConfiguredVariables types.Set    `tfsdk:"externally_configured_variables"`
	AppLogo                       types.String `tfsdk:"app_logo"`

	OutputType              types.String  `tfsdk:"output_type"`
	Pages                   types.Int64   `tfsdk:"pages"`
	Language                types.String  `tfsdk:"language"`
	Mode                    types.String  `tfsdk:"mode"`
	ArchiveFileGeneration   types.String  `tfsdk:"archive_file_generation"`
	ImageDPI                types.Int64   `tfsdk:"image_dpi"`
	UnpaperClean            types.String  `tfsdk:"unpaper_clean"`
	Deskew                  types.Bool    `tfsdk:"deskew"`
	RotatePages             types.Bool    `tfsdk:"rotate_pages"`
	RotatePagesThreshold    types.Float64 `tfsdk:"rotate_pages_threshold"`
	MaxImagePixels          types.Float64 `tfsdk:"max_image_pixels"`
	ColorConversionStrategy types.String  `tfsdk:"color_conversion_strategy"`
	UserArgs                types.String  `tfsdk:"user_args"`

	AppTitle types.String `tfsdk:"app_title"`

	BarcodesEnabled          types.Bool    `tfsdk:"barcodes_enabled"`
	BarcodeEnableTIFFSupport types.Bool    `tfsdk:"barcode_enable_tiff_support"`
	BarcodeString            types.String  `tfsdk:"barcode_string"`
	BarcodeRetainSplitPages  types.Bool    `tfsdk:"barcode_retain_split_pages"`
	BarcodeEnableASN         types.Bool    `tfsdk:"barcode_enable_asn"`
	BarcodeASNPrefix         types.String  `tfsdk:"barcode_asn_prefix"`
	BarcodeUpscale           types.Float64 `tfsdk:"barcode_upscale"`
	BarcodeDPI               types.Int64   `tfsdk:"barcode_dpi"`
	BarcodeMaxPages          types.Int64   `tfsdk:"barcode_max_pages"`
	BarcodeEnableTag         types.Bool    `tfsdk:"barcode_enable_tag"`
	BarcodeTagMapping        types.Map     `tfsdk:"barcode_tag_mapping"`
	BarcodeTagSplit          types.Bool    `tfsdk:"barcode_tag_split"`
	BarcodeStoreValues       types.Bool    `tfsdk:"barcode_store_values"`

	RemoteOCREngine          types.String `tfsdk:"remote_ocr_engine"`
	RemoteOCRAPIKeyWO        types.String `tfsdk:"remote_ocr_api_key_wo"`
	RemoteOCRAPIKeyWOVersion types.Int64  `tfsdk:"remote_ocr_api_key_wo_version"`
	RemoteOCREndpoint        types.String `tfsdk:"remote_ocr_endpoint"`
	RemoteOCRMode            types.String `tfsdk:"remote_ocr_mode"`

	AIEnabled                   types.Bool   `tfsdk:"ai_enabled"`
	LLMEmbeddingBackend         types.String `tfsdk:"llm_embedding_backend"`
	LLMEmbeddingModel           types.String `tfsdk:"llm_embedding_model"`
	LLMEmbeddingAPIKeyWO        types.String `tfsdk:"llm_embedding_api_key_wo"`
	LLMEmbeddingAPIKeyWOVersion types.Int64  `tfsdk:"llm_embedding_api_key_wo_version"`
	LLMEmbeddingEndpoint        types.String `tfsdk:"llm_embedding_endpoint"`
	LLMEmbeddingChunkSize       types.Int64  `tfsdk:"llm_embedding_chunk_size"`
	LLMContextSize              types.Int64  `tfsdk:"llm_context_size"`
	LLMBackend                  types.String `tfsdk:"llm_backend"`
	LLMModel                    types.String `tfsdk:"llm_model"`
	LLMAPIKeyWO                 types.String `tfsdk:"llm_api_key_wo"`
	LLMAPIKeyWOVersion          types.Int64  `tfsdk:"llm_api_key_wo_version"`
	LLMEndpoint                 types.String `tfsdk:"llm_endpoint"`
	LLMOutputLanguage           types.String `tfsdk:"llm_output_language"`
	LLMRequestTimeout           types.Int64  `tfsdk:"llm_request_timeout"`
}

// configEnvVars maps each setting (API field name) to the environment
// variable it overrides, as the web UI's Configuration page does.
var configEnvVars = map[string]string{
	"output_type":               "PAPERLESS_OCR_OUTPUT_TYPE",
	"pages":                     "PAPERLESS_OCR_PAGES",
	"language":                  "PAPERLESS_OCR_LANGUAGE",
	"mode":                      "PAPERLESS_OCR_MODE",
	"archive_file_generation":   "PAPERLESS_ARCHIVE_FILE_GENERATION",
	"image_dpi":                 "PAPERLESS_OCR_IMAGE_DPI",
	"unpaper_clean":             "PAPERLESS_OCR_CLEAN",
	"deskew":                    "PAPERLESS_OCR_DESKEW",
	"rotate_pages":              "PAPERLESS_OCR_ROTATE_PAGES",
	"rotate_pages_threshold":    "PAPERLESS_OCR_ROTATE_PAGES_THRESHOLD",
	"max_image_pixels":          "PAPERLESS_OCR_MAX_IMAGE_PIXELS",
	"color_conversion_strategy": "PAPERLESS_OCR_COLOR_CONVERSION_STRATEGY",
	"user_args":                 "PAPERLESS_OCR_USER_ARGS",

	"app_title": "PAPERLESS_APP_TITLE",
	"app_logo":  "PAPERLESS_APP_LOGO",

	"barcodes_enabled":            "PAPERLESS_CONSUMER_ENABLE_BARCODES",
	"barcode_enable_tiff_support": "PAPERLESS_CONSUMER_BARCODE_TIFF_SUPPORT",
	"barcode_string":              "PAPERLESS_CONSUMER_BARCODE_STRING",
	"barcode_retain_split_pages":  "PAPERLESS_CONSUMER_BARCODE_RETAIN_SPLIT_PAGES",
	"barcode_enable_asn":          "PAPERLESS_CONSUMER_ENABLE_ASN_BARCODE",
	"barcode_asn_prefix":          "PAPERLESS_CONSUMER_ASN_BARCODE_PREFIX",
	"barcode_upscale":             "PAPERLESS_CONSUMER_BARCODE_UPSCALE",
	"barcode_dpi":                 "PAPERLESS_CONSUMER_BARCODE_DPI",
	"barcode_max_pages":           "PAPERLESS_CONSUMER_BARCODE_MAX_PAGES",
	"barcode_enable_tag":          "PAPERLESS_CONSUMER_ENABLE_TAG_BARCODE",
	"barcode_tag_mapping":         "PAPERLESS_CONSUMER_TAG_BARCODE_MAPPING",
	"barcode_tag_split":           "PAPERLESS_CONSUMER_TAG_BARCODE_SPLIT",
	"barcode_store_values":        "PAPERLESS_CONSUMER_STORE_BARCODE_VALUES",

	"remote_ocr_engine":   "PAPERLESS_REMOTE_OCR_ENGINE",
	"remote_ocr_api_key":  "PAPERLESS_REMOTE_OCR_API_KEY",
	"remote_ocr_endpoint": "PAPERLESS_REMOTE_OCR_ENDPOINT",
	"remote_ocr_mode":     "PAPERLESS_REMOTE_OCR_MODE",

	"ai_enabled":               "PAPERLESS_AI_ENABLED",
	"llm_embedding_backend":    "PAPERLESS_AI_LLM_EMBEDDING_BACKEND",
	"llm_embedding_model":      "PAPERLESS_AI_LLM_EMBEDDING_MODEL",
	"llm_embedding_api_key":    "PAPERLESS_AI_LLM_EMBEDDING_API_KEY",
	"llm_embedding_endpoint":   "PAPERLESS_AI_LLM_EMBEDDING_ENDPOINT",
	"llm_embedding_chunk_size": "PAPERLESS_AI_LLM_EMBEDDING_CHUNK_SIZE",
	"llm_context_size":         "PAPERLESS_AI_LLM_CONTEXT_SIZE",
	"llm_backend":              "PAPERLESS_AI_LLM_BACKEND",
	"llm_model":                "PAPERLESS_AI_LLM_MODEL",
	"llm_api_key":              "PAPERLESS_AI_LLM_API_KEY",
	"llm_endpoint":             "PAPERLESS_AI_LLM_ENDPOINT",
	"llm_output_language":      "PAPERLESS_AI_LLM_OUTPUT_LANGUAGE",
	"llm_request_timeout":      "PAPERLESS_AI_LLM_REQUEST_TIMEOUT",
}

// Suffixes of the write-only API key attributes.
const (
	woSuffix        = "_wo"
	woVersionSuffix = "_wo_version"
)

// configSetting returns the setting (API field name) an attribute manages,
// or "" for the computed attributes. Both attributes of a write-only API key
// manage the key.
func configSetting(attribute string) string {
	setting := strings.TrimSuffix(strings.TrimSuffix(attribute, woVersionSuffix), woSuffix)
	if setting == "app_logo" {
		return ""
	}
	if _, ok := configEnvVars[setting]; !ok {
		return ""
	}
	return setting
}

// attrValues returns the attribute values of a model struct by tfsdk name.
func attrValues(model any) map[string]attr.Value {
	v := reflect.ValueOf(model)
	t := v.Type()
	out := make(map[string]attr.Value, t.NumField())
	for i := range t.NumField() {
		name := t.Field(i).Tag.Get("tfsdk")
		if av, ok := v.Field(i).Interface().(attr.Value); ok && name != "" {
			out[name] = av
		}
	}
	return out
}

// toRequest converts the plan into the PATCH body. Every setting is sent,
// unset ones as null, so the database layer holds exactly the configuration.
// The write-only API keys come from the configuration (config): a key that
// is not set is cleared; a set key is sent on create (prior is nil) and when
// its version changes, and otherwise left out, which keeps the stored key.
func (m configModel) toRequest(ctx context.Context, config configModel, prior *configModel) (api.ConfigRequest, diag.Diagnostics) {
	var diags diag.Diagnostics
	var mapping *string
	if !m.BarcodeTagMapping.IsNull() && !m.BarcodeTagMapping.IsUnknown() {
		var values map[string]string
		diags.Append(m.BarcodeTagMapping.ElementsAs(ctx, &values, false)...)
		b, err := json.Marshal(values)
		if err != nil {
			diags.AddError("Invalid barcode_tag_mapping", err.Error())
		}
		s := string(b)
		mapping = &s
	}
	secret := func(value types.String, version func(configModel) types.Int64) api.SecretUpdate {
		switch {
		case value.IsNull():
			return api.SecretUpdate{Send: true}
		case prior != nil && version(m).Equal(version(*prior)):
			return api.SecretUpdate{}
		default:
			return api.SecretUpdate{Send: true, Value: value.ValueStringPointer()}
		}
	}
	return api.ConfigRequest{
		ConfigSettings: api.ConfigSettings{
			OutputType:              stringPointer(m.OutputType),
			Pages:                   m.Pages.ValueInt64Pointer(),
			Language:                stringPointer(m.Language),
			Mode:                    stringPointer(m.Mode),
			ArchiveFileGeneration:   stringPointer(m.ArchiveFileGeneration),
			ImageDPI:                m.ImageDPI.ValueInt64Pointer(),
			UnpaperClean:            stringPointer(m.UnpaperClean),
			Deskew:                  m.Deskew.ValueBoolPointer(),
			RotatePages:             m.RotatePages.ValueBoolPointer(),
			RotatePagesThreshold:    m.RotatePagesThreshold.ValueFloat64Pointer(),
			MaxImagePixels:          m.MaxImagePixels.ValueFloat64Pointer(),
			ColorConversionStrategy: stringPointer(m.ColorConversionStrategy),
			UserArgs:                stringPointer(m.UserArgs),

			AppTitle: stringPointer(m.AppTitle),

			BarcodesEnabled:          m.BarcodesEnabled.ValueBoolPointer(),
			BarcodeEnableTIFFSupport: m.BarcodeEnableTIFFSupport.ValueBoolPointer(),
			BarcodeString:            stringPointer(m.BarcodeString),
			BarcodeRetainSplitPages:  m.BarcodeRetainSplitPages.ValueBoolPointer(),
			BarcodeEnableASN:         m.BarcodeEnableASN.ValueBoolPointer(),
			BarcodeASNPrefix:         stringPointer(m.BarcodeASNPrefix),
			BarcodeUpscale:           m.BarcodeUpscale.ValueFloat64Pointer(),
			BarcodeDPI:               m.BarcodeDPI.ValueInt64Pointer(),
			BarcodeMaxPages:          m.BarcodeMaxPages.ValueInt64Pointer(),
			BarcodeEnableTag:         m.BarcodeEnableTag.ValueBoolPointer(),
			BarcodeTagMapping:        mapping,
			BarcodeTagSplit:          m.BarcodeTagSplit.ValueBoolPointer(),
			BarcodeStoreValues:       m.BarcodeStoreValues.ValueBoolPointer(),

			RemoteOCREngine:   stringPointer(m.RemoteOCREngine),
			RemoteOCREndpoint: stringPointer(m.RemoteOCREndpoint),
			RemoteOCRMode:     stringPointer(m.RemoteOCRMode),

			AIEnabled:             m.AIEnabled.ValueBoolPointer(),
			LLMEmbeddingBackend:   stringPointer(m.LLMEmbeddingBackend),
			LLMEmbeddingModel:     stringPointer(m.LLMEmbeddingModel),
			LLMEmbeddingEndpoint:  stringPointer(m.LLMEmbeddingEndpoint),
			LLMEmbeddingChunkSize: m.LLMEmbeddingChunkSize.ValueInt64Pointer(),
			LLMContextSize:        m.LLMContextSize.ValueInt64Pointer(),
			LLMBackend:            stringPointer(m.LLMBackend),
			LLMModel:              stringPointer(m.LLMModel),
			LLMEndpoint:           stringPointer(m.LLMEndpoint),
			LLMOutputLanguage:     stringPointer(m.LLMOutputLanguage),
			LLMRequestTimeout:     m.LLMRequestTimeout.ValueInt64Pointer(),
		},
		LLMAPIKey:          secret(config.LLMAPIKeyWO, func(m configModel) types.Int64 { return m.LLMAPIKeyWOVersion }),
		LLMEmbeddingAPIKey: secret(config.LLMEmbeddingAPIKeyWO, func(m configModel) types.Int64 { return m.LLMEmbeddingAPIKeyWOVersion }),
		RemoteOCRAPIKey:    secret(config.RemoteOCRAPIKeyWO, func(m configModel) types.Int64 { return m.RemoteOCRAPIKeyWOVersion }),
	}, diags
}

// configFromAPI converts the API configuration into the model. prior is the
// state or plan the values replace: user_args keeps its formatting while it
// encodes the same JSON value, and the API key versions are derived from it
// (see secretVersion).
func configFromAPI(ctx context.Context, c *api.Config, prior configModel) (configModel, diag.Diagnostics) {
	var diags diag.Diagnostics
	userArgs, err := jsonStringValue(c.UserArgs, prior.UserArgs)
	if err != nil {
		diags.AddError("Invalid user_args from the API", err.Error())
	}
	mapping := types.MapNull(types.StringType)
	if c.BarcodeTagMapping != nil {
		var values map[string]string
		if err := json.Unmarshal([]byte(*c.BarcodeTagMapping), &values); err != nil {
			diags.AddError("Invalid barcode_tag_mapping from the API", fmt.Sprintf("expected a JSON object of strings, got %q: %s", *c.BarcodeTagMapping, err))
		} else {
			var d diag.Diagnostics
			mapping, d = types.MapValueFrom(ctx, types.StringType, values)
			diags.Append(d...)
		}
	}
	vars := slices.Clone(c.ExternallyConfiguredVariables)
	slices.Sort(vars)

	return configModel{
		ID:                            types.Int64Value(c.ID),
		ExternallyConfiguredVariables: stringSetValue(slices.Compact(vars)),
		AppLogo:                       stringValueOrNull(c.AppLogo),

		OutputType:              stringValueOrNull(c.OutputType),
		Pages:                   types.Int64PointerValue(c.Pages),
		Language:                stringValueOrNull(c.Language),
		Mode:                    stringValueOrNull(c.Mode),
		ArchiveFileGeneration:   stringValueOrNull(c.ArchiveFileGeneration),
		ImageDPI:                types.Int64PointerValue(c.ImageDPI),
		UnpaperClean:            stringValueOrNull(c.UnpaperClean),
		Deskew:                  types.BoolPointerValue(c.Deskew),
		RotatePages:             types.BoolPointerValue(c.RotatePages),
		RotatePagesThreshold:    types.Float64PointerValue(c.RotatePagesThreshold),
		MaxImagePixels:          types.Float64PointerValue(c.MaxImagePixels),
		ColorConversionStrategy: stringValueOrNull(c.ColorConversionStrategy),
		UserArgs:                userArgs,

		AppTitle: stringValueOrNull(c.AppTitle),

		BarcodesEnabled:          types.BoolPointerValue(c.BarcodesEnabled),
		BarcodeEnableTIFFSupport: types.BoolPointerValue(c.BarcodeEnableTIFFSupport),
		BarcodeString:            stringValueOrNull(c.BarcodeString),
		BarcodeRetainSplitPages:  types.BoolPointerValue(c.BarcodeRetainSplitPages),
		BarcodeEnableASN:         types.BoolPointerValue(c.BarcodeEnableASN),
		BarcodeASNPrefix:         stringValueOrNull(c.BarcodeASNPrefix),
		BarcodeUpscale:           types.Float64PointerValue(c.BarcodeUpscale),
		BarcodeDPI:               types.Int64PointerValue(c.BarcodeDPI),
		BarcodeMaxPages:          types.Int64PointerValue(c.BarcodeMaxPages),
		BarcodeEnableTag:         types.BoolPointerValue(c.BarcodeEnableTag),
		BarcodeTagMapping:        mapping,
		BarcodeTagSplit:          types.BoolPointerValue(c.BarcodeTagSplit),
		BarcodeStoreValues:       types.BoolPointerValue(c.BarcodeStoreValues),

		RemoteOCREngine:          stringValueOrNull(c.RemoteOCREngine),
		RemoteOCRAPIKeyWO:        types.StringNull(),
		RemoteOCRAPIKeyWOVersion: secretVersion(c.RemoteOCRAPIKey, prior.RemoteOCRAPIKeyWOVersion),
		RemoteOCREndpoint:        stringValueOrNull(c.RemoteOCREndpoint),
		RemoteOCRMode:            stringValueOrNull(c.RemoteOCRMode),

		AIEnabled:                   types.BoolPointerValue(c.AIEnabled),
		LLMEmbeddingBackend:         stringValueOrNull(c.LLMEmbeddingBackend),
		LLMEmbeddingModel:           stringValueOrNull(c.LLMEmbeddingModel),
		LLMEmbeddingAPIKeyWO:        types.StringNull(),
		LLMEmbeddingAPIKeyWOVersion: secretVersion(c.LLMEmbeddingAPIKey, prior.LLMEmbeddingAPIKeyWOVersion),
		LLMEmbeddingEndpoint:        stringValueOrNull(c.LLMEmbeddingEndpoint),
		LLMEmbeddingChunkSize:       types.Int64PointerValue(c.LLMEmbeddingChunkSize),
		LLMContextSize:              types.Int64PointerValue(c.LLMContextSize),
		LLMBackend:                  stringValueOrNull(c.LLMBackend),
		LLMModel:                    stringValueOrNull(c.LLMModel),
		LLMAPIKeyWO:                 types.StringNull(),
		LLMAPIKeyWOVersion:          secretVersion(c.LLMAPIKey, prior.LLMAPIKeyWOVersion),
		LLMEndpoint:                 stringValueOrNull(c.LLMEndpoint),
		LLMOutputLanguage:           stringValueOrNull(c.LLMOutputLanguage),
		LLMRequestTimeout:           types.Int64PointerValue(c.LLMRequestTimeout),
	}, diags
}

// stringPointer returns nil for a null or unknown string, so it is sent as
// null.
func stringPointer(s types.String) *string {
	if s.IsNull() || s.IsUnknown() {
		return nil
	}
	return s.ValueStringPointer()
}

// stringValueOrNull reads a string setting. The API stores an empty string
// as given for most settings (it turns it into null only for language,
// llm_output_language and the JSON fields), but Paperless-ngx treats it like
// null everywhere: it falls back with `value or <env var setting>`. Reading
// it as null keeps an emptied field from showing up as a difference; the
// schema does not accept empty strings for the same reason.
func stringValueOrNull(s *string) types.String {
	if s == nil || *s == "" {
		return types.StringNull()
	}
	return types.StringValue(*s)
}

// secretVersion derives the state of an API key's <field>_wo_version from
// the API, which only tells whether a key is stored (it returns
// api.SecretMask, never the key). No key stored: null, so a removed key shows
// up as a change if the configuration has one. A key stored while the prior
// version is null (set outside Terraform, or imported): 0, which the
// configuration cannot use (versions start at 1), so the plan writes or
// removes it. Otherwise the prior version.
func secretVersion(stored *string, prior types.Int64) types.Int64 {
	switch {
	case stored == nil:
		return types.Int64Null()
	case prior.IsNull() || prior.IsUnknown():
		return types.Int64Value(0)
	default:
		return prior
	}
}

// normalizeJSON returns the compact encoding of a JSON document with object
// keys sorted and numbers in their shortest form, as Terraform's jsonencode
// writes it.
func normalizeJSON(s string) (string, error) {
	var v any
	if err := json.Unmarshal([]byte(s), &v); err != nil {
		return "", err
	}
	b, err := json.Marshal(v)
	if err != nil {
		return "", err
	}
	return string(b), nil
}

// jsonEqual reports whether a and b are JSON documents with the same value.
func jsonEqual(a, b string) bool {
	na, errA := normalizeJSON(a)
	nb, errB := normalizeJSON(b)
	return errA == nil && errB == nil && na == nb
}

// jsonStringValue converts a JSON-encoded value from the API into a string
// attribute: prior when it holds the same JSON value (so the configuration's
// formatting is kept and the API's formatting, Python's json.dumps, does not
// show up as a difference), the normalized encoding otherwise.
func jsonStringValue(apiValue *string, prior types.String) (types.String, error) {
	if apiValue == nil {
		return types.StringNull(), nil
	}
	if !prior.IsNull() && !prior.IsUnknown() && jsonEqual(*apiValue, prior.ValueString()) {
		return prior, nil
	}
	normalized, err := normalizeJSON(*apiValue)
	if err != nil {
		return types.StringNull(), fmt.Errorf("%q is not valid JSON: %w", *apiValue, err)
	}
	return types.StringValue(normalized), nil
}

// jsonObjectValidator validates that a string is a JSON object.
type jsonObjectValidator struct{}

var _ validator.String = jsonObjectValidator{}

func (jsonObjectValidator) Description(context.Context) string {
	return "value must be a JSON-encoded object"
}

func (v jsonObjectValidator) MarkdownDescription(ctx context.Context) string {
	return v.Description(ctx)
}

func (jsonObjectValidator) ValidateString(_ context.Context, req validator.StringRequest, resp *validator.StringResponse) {
	if req.ConfigValue.IsNull() || req.ConfigValue.IsUnknown() {
		return
	}
	var obj map[string]any
	if err := json.Unmarshal([]byte(req.ConfigValue.ValueString()), &obj); err != nil || obj == nil {
		resp.Diagnostics.AddAttributeError(req.Path, "Invalid JSON object",
			fmt.Sprintf("Expected a JSON-encoded object such as jsonencode({ key = \"value\" }), got %q.", req.ConfigValue.ValueString()))
	}
}

// configEnvVarWarning is a setting that is changed by a plan while the
// environment variable it overrides is set.
type configEnvVarWarning struct {
	Attribute string
	EnvVar    string
}

// configEnvVarWarnings returns the settings the plan sets or changes while
// their environment variable is set in Paperless-ngx (envVars, from
// externally_configured_variables). prior is nil on create. An API key
// counts as changed when its version does.
func configEnvVarWarnings(plan configModel, prior *configModel, envVars []string) []configEnvVarWarning {
	planned := attrValues(plan)
	var before map[string]attr.Value
	if prior != nil {
		before = attrValues(*prior)
	}
	var out []configEnvVarWarning
	for name, v := range planned {
		setting := configSetting(name)
		if setting == "" || strings.HasSuffix(name, woSuffix) || v.IsNull() || v.IsUnknown() {
			continue
		}
		if before != nil && v.Equal(before[name]) {
			continue
		}
		if env := configEnvVars[setting]; slices.Contains(envVars, env) {
			out = append(out, configEnvVarWarning{Attribute: name, EnvVar: env})
		}
	}
	slices.SortFunc(out, func(a, b configEnvVarWarning) int { return strings.Compare(a.Attribute, b.Attribute) })
	return out
}

// configClearedSettings returns the settings that are set in existing but
// not in plan, so adopting the configuration clears them.
func configClearedSettings(existing, plan configModel) []string {
	before, planned := attrValues(existing), attrValues(plan)
	var out []string
	for name, v := range before {
		setting := configSetting(name)
		if setting == "" || v.IsNull() || !planned[name].IsNull() {
			continue
		}
		out = append(out, setting)
	}
	slices.Sort(out)
	return slices.Compact(out)
}
