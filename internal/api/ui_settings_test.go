// Copyright Timo Furrer 2026
// SPDX-License-Identifier: MPL-2.0

package api

import (
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"testing"
)

func TestGetUISettings(t *testing.T) {
	for _, c := range []struct {
		name, body, want string
	}{
		{"numbers kept", `{"user":{"id":3,"username":"jane"},"settings":{"documentListSize":50,"f":1.50},"permissions":[]}`,
			`{"documentListSize":50,"f":1.50}`},
		{"no settings", `{"user":{"id":3,"username":"jane"},"settings":null}`, `{}`},
	} {
		t.Run(c.name, func(t *testing.T) {
			srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				if r.Method != http.MethodGet || r.URL.Path != "/api/ui_settings/" {
					t.Errorf("unexpected request %s %s", r.Method, r.URL.Path)
				}
				_, _ = w.Write([]byte(c.body))
			}))
			defer srv.Close()
			s, err := GetUISettings(t.Context(), NewClient(srv.URL, "token"))
			if err != nil {
				t.Fatal(err)
			}
			if s.User.ID != 3 || s.User.Username != "jane" {
				t.Errorf("user = %+v", s.User)
			}
			got, err := json.Marshal(s.Settings)
			if err != nil {
				t.Fatal(err)
			}
			if string(got) != c.want {
				t.Errorf("settings = %s, want %s", got, c.want)
			}
		})
	}
}

func TestStoreUISettings(t *testing.T) {
	var body []byte
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodPost || r.URL.Path != "/api/ui_settings/" {
			t.Errorf("unexpected request %s %s", r.Method, r.URL.Path)
		}
		body, _ = io.ReadAll(r.Body)
		_, _ = w.Write([]byte(`{"success":true}`))
	}))
	defer srv.Close()
	if err := StoreUISettings(t.Context(), NewClient(srv.URL, "token"), map[string]any{"a": map[string]any{"b": false}}); err != nil {
		t.Fatal(err)
	}
	if want := `{"settings":{"a":{"b":false}}}`; string(body) != want {
		t.Errorf("body = %s, want %s", body, want)
	}
}
