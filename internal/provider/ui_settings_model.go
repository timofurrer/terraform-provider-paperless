// Copyright Timo Furrer 2026
// SPDX-License-Identifier: MPL-2.0

package provider

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"slices"
	"sort"
	"strings"

	"github.com/hashicorp/terraform-plugin-framework/schema/validator"
	"github.com/timofurrer/terraform-provider-paperless/internal/api"
)

// The paperless_ui_settings resource manages part of a user's settings object:
// the keys of the "managed" object from the configuration. Nested objects are
// paths into the settings (merged key by key); every other value, lists and
// null included, is a leaf that replaces the stored value as a whole.

// decodeUISettings decodes a JSON object with numbers kept as json.Number.
func decodeUISettings(s string) (map[string]any, error) {
	dec := json.NewDecoder(strings.NewReader(s))
	dec.UseNumber()
	var m map[string]any
	if err := dec.Decode(&m); err != nil {
		return nil, err
	}
	if m == nil {
		return nil, fmt.Errorf("not a JSON object: %s", s)
	}
	return m, nil
}

// encodeUISettings encodes a settings object compactly with sorted keys, as
// Terraform's jsonencode does (without HTML escaping).
func encodeUISettings(m map[string]any) (string, error) {
	var b bytes.Buffer
	enc := json.NewEncoder(&b)
	enc.SetEscapeHTML(false)
	if err := enc.Encode(m); err != nil {
		return "", err
	}
	return strings.TrimSuffix(b.String(), "\n"), nil
}

// uiSettingsMerge returns current with every path of managed set to its value
// from managed. current is not modified.
func uiSettingsMerge(current, managed map[string]any) map[string]any {
	out := make(map[string]any, len(current)+len(managed))
	for k, v := range current {
		out[k] = v
	}
	for k, mv := range managed {
		mObj, isObj := mv.(map[string]any)
		if !isObj {
			out[k] = mv
			continue
		}
		cObj, _ := out[k].(map[string]any)
		out[k] = uiSettingsMerge(cObj, mObj)
	}
	return out
}

// uiSettingsSubset returns the values current has at the paths of managed:
// what the state holds, so a difference to the configuration is drift. Paths
// missing in current are left out.
func uiSettingsSubset(current, managed map[string]any) map[string]any {
	out := map[string]any{}
	for k, mv := range managed {
		cv, ok := current[k]
		if !ok {
			continue
		}
		mObj, mIsObj := mv.(map[string]any)
		cObj, cIsObj := cv.(map[string]any)
		if mIsObj && cIsObj {
			out[k] = uiSettingsSubset(cObj, mObj)
			continue
		}
		out[k] = cv
	}
	return out
}

// uiSettingsDropped returns the paths of prior that next no longer manages,
// with their prior values: an update removes them from the user's settings,
// as a destroy would. A leaf that becomes an object or the other way round is
// replaced by the merge, so it is not dropped.
func uiSettingsDropped(prior, next map[string]any) map[string]any {
	out := map[string]any{}
	for k, pv := range prior {
		nv, ok := next[k]
		if !ok {
			out[k] = pv
			continue
		}
		pObj, pIsObj := pv.(map[string]any)
		nObj, nIsObj := nv.(map[string]any)
		if pIsObj && nIsObj {
			if sub := uiSettingsDropped(pObj, nObj); len(sub) > 0 {
				out[k] = sub
			}
		}
	}
	return out
}

// uiSettingsRemove returns current without the paths of managed, so the web UI
// falls back to its defaults for them. Objects that the removal leaves empty
// are removed as well; an object that is no longer an object in current
// (changed outside of Terraform) is left alone. current is not modified.
func uiSettingsRemove(current, managed map[string]any) map[string]any {
	out := make(map[string]any, len(current))
	for k, v := range current {
		out[k] = v
	}
	for k, mv := range managed {
		cv, ok := out[k]
		if !ok {
			continue
		}
		mObj, mIsObj := mv.(map[string]any)
		if !mIsObj {
			delete(out, k)
			continue
		}
		cObj, cIsObj := cv.(map[string]any)
		if !cIsObj {
			continue
		}
		if rest := uiSettingsRemove(cObj, mObj); len(rest) > 0 {
			out[k] = rest
		} else {
			delete(out, k)
		}
	}
	return out
}

// uiSettingsServerPaths returns the paths in managed that the server computes
// on every read (api.ServerUISettings, update_checking.backend_setting): a
// value written there would be overwritten on the next read.
func uiSettingsServerPaths(managed map[string]any) []string {
	var out []string
	for k := range managed {
		if slices.Contains(api.ServerUISettings, k) {
			out = append(out, k)
		}
	}
	if uc, ok := managed["update_checking"].(map[string]any); ok {
		if _, ok := uc["backend_setting"]; ok {
			out = append(out, "update_checking.backend_setting")
		}
	}
	sort.Strings(out)
	return out
}

// uiSettingsValidator validates that settings is a JSON object without paths
// the server computes on read.
type uiSettingsValidator struct{}

var _ validator.String = uiSettingsValidator{}

func (uiSettingsValidator) Description(context.Context) string {
	return "value must be a JSON-encoded object without settings the server computes on read"
}

func (v uiSettingsValidator) MarkdownDescription(ctx context.Context) string {
	return v.Description(ctx)
}

func (uiSettingsValidator) ValidateString(_ context.Context, req validator.StringRequest, resp *validator.StringResponse) {
	if req.ConfigValue.IsNull() || req.ConfigValue.IsUnknown() {
		return
	}
	m, err := decodeUISettings(req.ConfigValue.ValueString())
	if err != nil {
		resp.Diagnostics.AddAttributeError(req.Path, "Invalid JSON object",
			fmt.Sprintf("Expected a JSON-encoded object such as jsonencode({ document_editing = { auto_suggest = false } }), got %q.",
				req.ConfigValue.ValueString()))
		return
	}
	if paths := uiSettingsServerPaths(m); len(paths) > 0 {
		resp.Diagnostics.AddAttributeError(req.Path, "Settings computed by the server",
			fmt.Sprintf("Paperless-ngx computes %s from its own configuration on every read, so a value stored for the user "+
				"would never show. Set them on the server instead (environment variables or paperless_config).",
				strings.Join(paths, ", ")))
	}
}
