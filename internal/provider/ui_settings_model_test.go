// Copyright Timo Furrer 2026
// SPDX-License-Identifier: MPL-2.0

package provider

import (
	"context"
	"strings"
	"testing"

	"github.com/hashicorp/terraform-plugin-framework/path"
	"github.com/hashicorp/terraform-plugin-framework/schema/validator"
	"github.com/hashicorp/terraform-plugin-framework/types"
)

func mustDecodeUISettings(t *testing.T, s string) map[string]any {
	t.Helper()
	m, err := decodeUISettings(s)
	if err != nil {
		t.Fatalf("decoding %s: %v", s, err)
	}
	return m
}

func assertUISettings(t *testing.T, got map[string]any, want string) {
	t.Helper()
	enc, err := encodeUISettings(got)
	if err != nil {
		t.Fatal(err)
	}
	if !jsonEqual(enc, want) {
		t.Errorf("got %s, want %s", enc, want)
	}
}

func TestUISettingsMerge(t *testing.T) {
	cases := []struct {
		name, current, managed, want string
	}{
		{"into empty", `{}`, `{"a":{"b":false}}`, `{"a":{"b":false}}`},
		{"keeps other keys", `{"x":1,"a":{"c":"keep","b":true}}`, `{"a":{"b":false}}`, `{"x":1,"a":{"c":"keep","b":false}}`},
		{"list replaces", `{"l":[1,2,3]}`, `{"l":[4]}`, `{"l":[4]}`},
		{"null replaces", `{"a":{"b":1}}`, `{"a":null}`, `{"a":null}`},
		{"object replaces leaf", `{"a":1}`, `{"a":{"b":2}}`, `{"a":{"b":2}}`},
		{"leaf replaces object", `{"a":{"b":2}}`, `{"a":1}`, `{"a":1}`},
		{"empty object creates", `{}`, `{"a":{}}`, `{"a":{}}`},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			current := mustDecodeUISettings(t, c.current)
			before, _ := encodeUISettings(current)
			assertUISettings(t, uiSettingsMerge(current, mustDecodeUISettings(t, c.managed)), c.want)
			if after, _ := encodeUISettings(current); after != before {
				t.Errorf("current modified: %s, was %s", after, before)
			}
		})
	}
}

func TestUISettingsSubset(t *testing.T) {
	cases := []struct {
		name, current, managed, want string
	}{
		{"unchanged", `{"x":1,"a":{"b":false,"c":2}}`, `{"a":{"b":false}}`, `{"a":{"b":false}}`},
		{"changed", `{"a":{"b":true}}`, `{"a":{"b":false}}`, `{"a":{"b":true}}`},
		{"leaf missing", `{"a":{"c":1}}`, `{"a":{"b":false}}`, `{"a":{}}`},
		{"object missing", `{"x":1}`, `{"a":{"b":false}}`, `{}`},
		{"object became leaf", `{"a":"s"}`, `{"a":{"b":false}}`, `{"a":"s"}`},
		{"leaf became object", `{"a":{"b":1}}`, `{"a":1}`, `{"a":{"b":1}}`},
		{"null kept", `{"a":null}`, `{"a":null}`, `{"a":null}`},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			assertUISettings(t, uiSettingsSubset(mustDecodeUISettings(t, c.current), mustDecodeUISettings(t, c.managed)), c.want)
		})
	}
}

func TestUISettingsDropped(t *testing.T) {
	cases := []struct {
		name, prior, next, want string
	}{
		{"nothing", `{"a":{"b":1}}`, `{"a":{"b":2}}`, `{}`},
		{"leaf", `{"a":{"b":1,"c":2}}`, `{"a":{"b":1}}`, `{"a":{"c":2}}`},
		{"whole object", `{"a":{"b":1},"d":true}`, `{"d":true}`, `{"a":{"b":1}}`},
		{"object to leaf", `{"a":{"b":1}}`, `{"a":1}`, `{}`},
		{"leaf to object", `{"a":1}`, `{"a":{"b":1}}`, `{}`},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			assertUISettings(t, uiSettingsDropped(mustDecodeUISettings(t, c.prior), mustDecodeUISettings(t, c.next)), c.want)
		})
	}
}

func TestUISettingsRemove(t *testing.T) {
	cases := []struct {
		name, current, managed, want string
	}{
		{"leaf, sibling kept", `{"a":{"b":false,"c":2},"x":1}`, `{"a":{"b":false}}`, `{"a":{"c":2},"x":1}`},
		{"empty object pruned", `{"a":{"b":false},"x":1}`, `{"a":{"b":false}}`, `{"x":1}`},
		{"value irrelevant", `{"a":{"b":true}}`, `{"a":{"b":false}}`, `{}`},
		{"missing", `{"x":1}`, `{"a":{"b":false}}`, `{"x":1}`},
		{"leaf managed, object stored", `{"a":{"b":1}}`, `{"a":1}`, `{}`},
		{"object managed, leaf stored", `{"a":"s"}`, `{"a":{"b":1}}`, `{"a":"s"}`},
		{"nested pruning", `{"a":{"b":{"c":1}},"x":1}`, `{"a":{"b":{"c":1}}}`, `{"x":1}`},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			current := mustDecodeUISettings(t, c.current)
			before, _ := encodeUISettings(current)
			assertUISettings(t, uiSettingsRemove(current, mustDecodeUISettings(t, c.managed)), c.want)
			if after, _ := encodeUISettings(current); after != before {
				t.Errorf("current modified: %s, was %s", after, before)
			}
		})
	}
}

// Settings the provider does not manage are written back as read: numbers keep
// their exact text and characters are not HTML-escaped.
func TestUISettingsRoundTrip(t *testing.T) {
	in := `{"big":12345678901234567890,"f":1.50,"html":"<a&b>","nested":{"n":-0.0001}}`
	got, err := encodeUISettings(mustDecodeUISettings(t, in))
	if err != nil {
		t.Fatal(err)
	}
	want := `{"big":12345678901234567890,"f":1.50,"html":"<a&b>","nested":{"n":-0.0001}}`
	if got != want {
		t.Errorf("got %s, want %s", got, want)
	}
}

func TestUISettingsValidator(t *testing.T) {
	cases := []struct {
		value   string
		wantErr string
	}{
		{`{"document_editing":{"auto_suggest":false}}`, ""},
		{`{"update_checking":{"enabled":true}}`, ""},
		{`[]`, "Invalid JSON object"},
		{`null`, "Invalid JSON object"},
		{`{"a":`, "Invalid JSON object"},
		{`{"app_title":"x","version":"1"}`, "app_title, version"},
		{`{"update_checking":{"backend_setting":"default"}}`, "update_checking.backend_setting"},
	}
	for _, c := range cases {
		t.Run(c.value, func(t *testing.T) {
			resp := &validator.StringResponse{}
			uiSettingsValidator{}.ValidateString(context.Background(), validator.StringRequest{
				Path:        path.Root("settings"),
				ConfigValue: types.StringValue(c.value),
			}, resp)
			switch {
			case c.wantErr == "" && resp.Diagnostics.HasError():
				t.Errorf("unexpected error: %v", resp.Diagnostics)
			case c.wantErr != "" && !resp.Diagnostics.HasError():
				t.Errorf("expected an error containing %q", c.wantErr)
			case c.wantErr != "":
				var msgs []string
				for _, d := range resp.Diagnostics.Errors() {
					msgs = append(msgs, d.Summary()+": "+d.Detail())
				}
				if all := strings.Join(msgs, "\n"); !strings.Contains(all, c.wantErr) {
					t.Errorf("error %q does not contain %q", all, c.wantErr)
				}
			}
		})
	}
}
