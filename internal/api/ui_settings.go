// Copyright Timo Furrer 2026
// SPDX-License-Identifier: MPL-2.0

package api

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
)

// UISettingsPath is the endpoint of the web UI settings. It always acts on the
// user the API token belongs to: GET returns that user's settings, POST
// replaces them. There is no way to read or write another user's settings,
// not even as a superuser.
const UISettingsPath = "/ui_settings/"

// UISettingsUser is the user a UISettings response belongs to.
type UISettingsUser struct {
	ID       int64  `json:"id"`
	Username string `json:"username"`
}

// UISettings is the response of GET /api/ui_settings/.
//
// Settings is the user's stored settings object (nested objects, keys in
// snake_case: the web UI setting "general-settings:document-editing:auto-suggest"
// is stored as {"document_editing": {"auto_suggest": ...}}), plus values the
// server adds on every read (ServerUISettings). A setting that is not stored
// is missing; the web UI then uses its built-in default. Numbers are
// json.Number, so values written back are not changed by a float64 round trip.
type UISettings struct {
	User     UISettingsUser
	Settings map[string]any
}

// ServerUISettings are the top-level keys of UISettings.Settings that the
// server computes on every read from its own configuration (UiSettingsView.get
// in src/documents/views.py), whatever is stored. update_checking is a
// user setting, except for its backend_setting key, which the server adds on
// read and drops on write.
var ServerUISettings = []string{
	"ai_enabled",
	"app_logo",
	"app_title",
	"auditlog_enabled",
	"email_enabled",
	"gmail_oauth_url",
	"outlook_oauth_url",
	"remote_ocr",
	"trash_delay",
	"version",
}

// GetUISettings reads the settings of the user the client's token belongs to.
func GetUISettings(ctx context.Context, c *Client) (*UISettings, error) {
	var raw struct {
		User     UISettingsUser  `json:"user"`
		Settings json.RawMessage `json:"settings"`
	}
	if err := c.Get(ctx, UISettingsPath, nil, &raw); err != nil {
		return nil, err
	}
	s := UISettings{User: raw.User, Settings: map[string]any{}}
	if len(raw.Settings) > 0 && !bytes.Equal(raw.Settings, []byte("null")) {
		dec := json.NewDecoder(bytes.NewReader(raw.Settings))
		dec.UseNumber()
		if err := dec.Decode(&s.Settings); err != nil {
			return nil, fmt.Errorf("decoding GET %s settings: %w", UISettingsPath, err)
		}
	}
	return &s, nil
}

// StoreUISettings replaces the settings of the user the client's token belongs
// to with settings, as the web UI does on every change: it posts back the whole
// object it read, including the values the server added (which are overwritten
// again on the next read). Keys that are not in settings are removed.
func StoreUISettings(ctx context.Context, c *Client, settings map[string]any) error {
	var out struct {
		Success bool `json:"success"`
	}
	if err := c.Post(ctx, UISettingsPath, map[string]any{"settings": settings}, &out); err != nil {
		return err
	}
	if !out.Success {
		b, _ := json.Marshal(out)
		return fmt.Errorf("POST %s: unexpected response %s", UISettingsPath, b)
	}
	return nil
}
