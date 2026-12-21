// Copyright Timo Furrer 2026
// SPDX-License-Identifier: MPL-2.0

package provider

import (
	"encoding/json"
	"maps"
	"slices"
	"testing"

	"github.com/hashicorp/terraform-plugin-framework/attr"
	"github.com/hashicorp/terraform-plugin-framework/path"
	"github.com/hashicorp/terraform-plugin-framework/resource"
	"github.com/hashicorp/terraform-plugin-framework/schema/validator"
	"github.com/hashicorp/terraform-plugin-framework/types"
	"github.com/timofurrer/terraform-provider-paperless/internal/api"
)

func ptr[T any](v T) *T { return &v }

func TestConfigSchema(t *testing.T) {
	var resp resource.SchemaResponse
	NewConfigResource().Schema(t.Context(), resource.SchemaRequest{}, &resp)
	if resp.Diagnostics.HasError() {
		t.Fatalf("schema diagnostics: %v", resp.Diagnostics)
	}
	if diags := resp.Schema.ValidateImplementation(t.Context()); diags.HasError() {
		t.Fatalf("schema implementation: %v", diags)
	}

	// The model, the schema and the environment variables cover the same
	// settings.
	modelAttrs := slices.Sorted(maps.Keys(attrValues(configModel{})))
	schemaAttrs := slices.Sorted(maps.Keys(resp.Schema.Attributes))
	if !slices.Equal(modelAttrs, schemaAttrs) {
		t.Errorf("model attributes %v\ndiffer from schema attributes %v", modelAttrs, schemaAttrs)
	}
	settings := map[string]bool{}
	for name, a := range resp.Schema.Attributes {
		if s := configSetting(name); s != "" {
			settings[s] = true
			if !a.IsOptional() || a.IsComputed() || a.IsRequired() {
				t.Errorf("%s must be optional and not computed", name)
			}
		} else if !a.IsComputed() || a.IsOptional() {
			t.Errorf("%s must be computed only", name)
		}
		if a.GetMarkdownDescription() == "" {
			t.Errorf("%s has no description", name)
		}
	}
	for setting := range configEnvVars {
		if !settings[setting] && setting != "app_logo" {
			t.Errorf("setting %s has no attribute", setting)
		}
	}
	for _, key := range []string{"llm_api_key_wo", "llm_embedding_api_key_wo", "remote_ocr_api_key_wo"} {
		a := resp.Schema.Attributes[key]
		if !a.IsWriteOnly() || !a.IsSensitive() {
			t.Errorf("%s must be write-only and sensitive", key)
		}
	}
}

func TestNormalizeJSON(t *testing.T) {
	for in, want := range map[string]string{
		`{"z": 1.0, "a": [1, 2], "b": true}`: `{"a":[1,2],"b":true,"z":1}`,
		`{"s": "<a&b>", "n": null}`:          `{"n":null,"s":"\u003ca\u0026b\u003e"}`,
		` [ ] `:                              `[]`,
		`1.50`:                               `1.5`,
	} {
		got, err := normalizeJSON(in)
		if err != nil || got != want {
			t.Errorf("normalizeJSON(%s) = %s, %v; want %s", in, got, err, want)
		}
	}
	if _, err := normalizeJSON(`{"a":`); err == nil {
		t.Error("invalid JSON must fail")
	}

	if !jsonEqual(`{"a":1,"b":[true]}`, "{\n  \"b\": [true],\n  \"a\": 1.0\n}") {
		t.Error("same value with different formatting must be equal")
	}
	for _, other := range []string{`{"a":1,"b":[false]}`, `{"a":1}`, `{"a":"1","b":[true]}`, `not json`} {
		if jsonEqual(`{"a":1,"b":[true]}`, other) {
			t.Errorf("must differ from %s", other)
		}
	}
}

func TestJSONStringValue(t *testing.T) {
	// The API's formatting (Python's json.dumps) keeps the configuration's.
	prior := types.StringValue(`{"invalidate_digital_signatures":true,"jobs":2}`)
	got, err := jsonStringValue(ptr(`{"jobs": 2, "invalidate_digital_signatures": true}`), prior)
	if err != nil || !got.Equal(prior) {
		t.Errorf("equal value: got %v, %v; want prior", got, err)
	}
	// A different value is normalized.
	got, err = jsonStringValue(ptr(`{"jobs": 4, "invalidate_digital_signatures": true}`), prior)
	if err != nil || got.ValueString() != `{"invalidate_digital_signatures":true,"jobs":4}` {
		t.Errorf("changed value: got %v, %v", got, err)
	}
	// No prior value (import).
	got, err = jsonStringValue(ptr(`{"b": 1, "a": {}}`), types.StringNull())
	if err != nil || got.ValueString() != `{"a":{},"b":1}` {
		t.Errorf("import: got %v, %v", got, err)
	}
	got, err = jsonStringValue(nil, prior)
	if err != nil || !got.IsNull() {
		t.Errorf("null: got %v, %v", got, err)
	}
	if _, err := jsonStringValue(ptr(`{`), types.StringNull()); err == nil {
		t.Error("invalid JSON from the API must fail")
	}
}

func TestJSONObjectValidator(t *testing.T) {
	for value, wantErr := range map[string]bool{
		`{"a":1}`: false,
		`{}`:      false,
		`[1]`:     true,
		`"a"`:     true,
		`null`:    true,
		``:        true,
		`{"a":`:   true,
	} {
		var resp validator.StringResponse
		jsonObjectValidator{}.ValidateString(t.Context(), validator.StringRequest{
			Path:        path.Root("user_args"),
			ConfigValue: types.StringValue(value),
		}, &resp)
		if resp.Diagnostics.HasError() != wantErr {
			t.Errorf("%q: error = %v, want %v", value, resp.Diagnostics, wantErr)
		}
	}
}

func TestSecretVersion(t *testing.T) {
	mask := ptr(api.SecretMask)
	for _, tc := range []struct {
		name   string
		stored *string
		prior  types.Int64
		want   types.Int64
	}{
		{"no key, none configured", nil, types.Int64Null(), types.Int64Null()},
		{"key removed outside of Terraform", nil, types.Int64Value(2), types.Int64Null()},
		{"key as written", mask, types.Int64Value(2), types.Int64Value(2)},
		{"key stored outside of Terraform or imported", mask, types.Int64Null(), types.Int64Value(0)},
		{"still unknown version", mask, types.Int64Value(0), types.Int64Value(0)},
	} {
		if got := secretVersion(tc.stored, tc.prior); !got.Equal(tc.want) {
			t.Errorf("%s: got %v, want %v", tc.name, got, tc.want)
		}
	}
}

func TestStringValueOrNull(t *testing.T) {
	if !stringValueOrNull(nil).IsNull() || !stringValueOrNull(ptr("")).IsNull() {
		t.Error("nil and empty must be null")
	}
	if got := stringValueOrNull(ptr("x")); got.ValueString() != "x" {
		t.Errorf("got %v", got)
	}
}

// testConfigRequestJSON marshals a request into a map for comparisons.
func testConfigRequestJSON(t *testing.T, req api.ConfigRequest) map[string]any {
	t.Helper()
	b, err := json.Marshal(req)
	if err != nil {
		t.Fatal(err)
	}
	var out map[string]any
	if err := json.Unmarshal(b, &out); err != nil {
		t.Fatal(err)
	}
	return out
}

func TestConfigToRequest(t *testing.T) {
	ctx := t.Context()
	plan := configModel{
		OutputType:           types.StringValue("pdfa-2"),
		Pages:                types.Int64Value(3),
		Deskew:               types.BoolValue(false),
		RotatePagesThreshold: types.Float64Value(8.5),
		UserArgs:             types.StringValue(`{"jobs":2}`),
		BarcodeTagMapping: types.MapValueMust(types.StringType, map[string]attr.Value{
			"TAG:(.*)": types.StringValue(`\g<1>`),
		}),
		LLMAPIKeyWOVersion:       types.Int64Value(1),
		RemoteOCRAPIKeyWOVersion: types.Int64Value(1),
	}
	config := plan
	config.LLMAPIKeyWO = types.StringValue("sk-llm")
	config.RemoteOCRAPIKeyWO = types.StringValue("sk-ocr")

	// Create: configured keys are sent, the others cleared, all settings sent.
	req, diags := plan.toRequest(ctx, config, nil)
	if diags.HasError() {
		t.Fatal(diags)
	}
	got := testConfigRequestJSON(t, req)
	want := map[string]any{
		"output_type":            "pdfa-2",
		"pages":                  float64(3),
		"deskew":                 false,
		"rotate_pages_threshold": 8.5,
		"user_args":              `{"jobs":2}`,
		"barcode_tag_mapping":    `{"TAG:(.*)":"\\g\u003c1\u003e"}`,
		"llm_api_key":            "sk-llm",
		"llm_embedding_api_key":  nil,
		"remote_ocr_api_key":     "sk-ocr",
		"language":               nil,
		"app_title":              nil,
		"ai_enabled":             nil,
		"llm_request_timeout":    nil,
	}
	for k, v := range want {
		if gv, ok := got[k]; !ok || gv != v {
			t.Errorf("create: %s = %#v (present %v), want %#v", k, gv, ok, v)
		}
	}
	var mapping map[string]string
	encoded, _ := got["barcode_tag_mapping"].(string)
	if err := json.Unmarshal([]byte(encoded), &mapping); err != nil || mapping["TAG:(.*)"] != `\g<1>` {
		t.Errorf("barcode_tag_mapping does not round-trip: %v, %v", mapping, err)
	}
	// Every setting except app_logo (a file upload) is sent.
	for setting := range configEnvVars {
		if _, ok := got[setting]; !ok && setting != "app_logo" {
			t.Errorf("create: %s not sent", setting)
		}
	}
	if len(got) != len(configEnvVars)-1 {
		t.Errorf("create: %d fields sent, want %d: %v", len(got), len(configEnvVars)-1, slices.Sorted(maps.Keys(got)))
	}

	// Update: an unchanged version keeps the stored key, a changed one sends it.
	prior := plan
	prior.RemoteOCRAPIKeyWOVersion = types.Int64Value(0)
	req, _ = plan.toRequest(ctx, config, &prior)
	got = testConfigRequestJSON(t, req)
	if _, ok := got["llm_api_key"]; ok {
		t.Errorf("update with unchanged version must omit llm_api_key: %v", got["llm_api_key"])
	}
	if got["remote_ocr_api_key"] != "sk-ocr" {
		t.Errorf("update with changed version must send remote_ocr_api_key, got %v", got["remote_ocr_api_key"])
	}
	if v, ok := got["llm_embedding_api_key"]; !ok || v != nil {
		t.Errorf("unset key must be cleared, got %v (present %v)", v, ok)
	}

	// Destroy: everything null.
	req, _ = configModel{}.toRequest(ctx, configModel{}, nil)
	for k, v := range testConfigRequestJSON(t, req) {
		if v != nil {
			t.Errorf("reset: %s = %v, want null", k, v)
		}
	}
}

func TestConfigFromAPI(t *testing.T) {
	c := &api.Config{
		ID:                            1,
		ExternallyConfiguredVariables: []string{"PAPERLESS_SECRET_KEY", "PAPERLESS_OCR_LANGUAGE"},
		LLMAPIKey:                     ptr(api.SecretMask),
		RemoteOCRAPIKey:               ptr(api.SecretMask),
		ConfigSettings: api.ConfigSettings{
			OutputType:        ptr(""),
			AppTitle:          ptr("Archive"),
			Pages:             ptr(int64(2)),
			MaxImagePixels:    ptr(1e9),
			BarcodeEnableASN:  ptr(false),
			UserArgs:          ptr(`{"jobs": 2}`),
			BarcodeTagMapping: ptr(`{"TAG:(.*)": "\\g<1>", "^X-(.*)$": "x"}`),
		},
	}
	prior := configModel{
		UserArgs:           types.StringValue(`{ "jobs" : 2 }`),
		LLMAPIKeyWOVersion: types.Int64Value(3),
	}
	m, diags := configFromAPI(t.Context(), c, prior)
	if diags.HasError() {
		t.Fatal(diags)
	}
	checks := map[string]attr.Value{
		"id":                              types.Int64Value(1),
		"externally_configured_variables": stringSetValue([]string{"PAPERLESS_OCR_LANGUAGE", "PAPERLESS_SECRET_KEY"}),
		"app_logo":                        types.StringNull(),
		"output_type":                     types.StringNull(),
		"app_title":                       types.StringValue("Archive"),
		"pages":                           types.Int64Value(2),
		"max_image_pixels":                types.Float64Value(1e9),
		"barcode_enable_asn":              types.BoolValue(false),
		"barcodes_enabled":                types.BoolNull(),
		"user_args":                       prior.UserArgs,
		"barcode_tag_mapping": types.MapValueMust(types.StringType, map[string]attr.Value{
			"TAG:(.*)": types.StringValue(`\g<1>`),
			"^X-(.*)$": types.StringValue("x"),
		}),
		"llm_api_key_wo_version":           types.Int64Value(3),
		"remote_ocr_api_key_wo_version":    types.Int64Value(0),
		"llm_embedding_api_key_wo_version": types.Int64Null(),
		"llm_api_key_wo":                   types.StringNull(),
	}
	values := attrValues(m)
	for name, want := range checks {
		if got := values[name]; !got.Equal(want) {
			t.Errorf("%s = %v, want %v", name, got, want)
		}
	}

	c.BarcodeTagMapping = ptr(`{"a": 1}`)
	if _, diags := configFromAPI(t.Context(), c, prior); !diags.HasError() {
		t.Error("a mapping with non-string values must fail")
	}
}

func TestConfigEnvVarWarnings(t *testing.T) {
	envVars := []string{"PAPERLESS_OCR_LANGUAGE", "PAPERLESS_AI_LLM_API_KEY", "PAPERLESS_SECRET_KEY"}
	plan := configModel{
		Language:           types.StringValue("deu"),
		AppTitle:           types.StringValue("Archive"),
		LLMAPIKeyWOVersion: types.Int64Value(1),
	}
	attrs := func(ws []configEnvVarWarning) []string {
		var out []string
		for _, w := range ws {
			out = append(out, w.Attribute+"="+w.EnvVar)
		}
		return out
	}

	// Create: every set setting with its variable present.
	got := attrs(configEnvVarWarnings(plan, nil, envVars))
	want := []string{"language=PAPERLESS_OCR_LANGUAGE", "llm_api_key_wo_version=PAPERLESS_AI_LLM_API_KEY"}
	if !slices.Equal(got, want) {
		t.Errorf("create: got %v, want %v", got, want)
	}
	// Unchanged settings do not warn again.
	if got := configEnvVarWarnings(plan, &plan, envVars); len(got) != 0 {
		t.Errorf("unchanged: got %v", got)
	}
	// A changed value and a new key version warn; clearing does not.
	prior := plan
	prior.Language = types.StringValue("eng")
	prior.LLMAPIKeyWOVersion = types.Int64Value(0)
	prior.AppTitle = types.StringNull()
	if got := attrs(configEnvVarWarnings(plan, &prior, envVars)); !slices.Equal(got, want) {
		t.Errorf("changed: got %v, want %v", got, want)
	}
	cleared := configModel{}
	if got := configEnvVarWarnings(cleared, &plan, envVars); len(got) != 0 {
		t.Errorf("cleared: got %v", got)
	}
}

func TestConfigClearedSettings(t *testing.T) {
	existing := configModel{
		ID:                            types.Int64Value(1),
		ExternallyConfiguredVariables: stringSetValue([]string{"PAPERLESS_OCR_LANGUAGE"}),
		AppLogo:                       types.StringValue("http://paperless.example.com/logo/logo.svg"),
		AppTitle:                      types.StringValue("Archive"),
		Language:                      types.StringValue("deu"),
		LLMAPIKeyWOVersion:            types.Int64Value(0),
		RemoteOCRAPIKeyWOVersion:      types.Int64Value(0),
	}
	plan := configModel{
		Language:                 types.StringValue("eng"),
		RemoteOCRAPIKeyWOVersion: types.Int64Value(1),
	}
	got := configClearedSettings(existing, plan)
	if want := []string{"app_title", "llm_api_key"}; !slices.Equal(got, want) {
		t.Errorf("got %v, want %v", got, want)
	}
	if got := configClearedSettings(configModel{}, configModel{}); len(got) != 0 {
		t.Errorf("empty: got %v", got)
	}
}
