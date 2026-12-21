// Copyright Timo Furrer 2026
// SPDX-License-Identifier: MPL-2.0

package api

import (
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"testing"
)

func TestConfigRequestJSON(t *testing.T) {
	key := "sk-example"
	b, err := json.Marshal(ConfigRequest{
		LLMAPIKey:       SecretUpdate{Send: true, Value: &key},
		RemoteOCRAPIKey: SecretUpdate{Send: true},
	})
	if err != nil {
		t.Fatal(err)
	}
	var got map[string]any
	if err := json.Unmarshal(b, &got); err != nil {
		t.Fatal(err)
	}
	if v, ok := got["llm_api_key"]; !ok || v != key {
		t.Errorf("llm_api_key = %v (present %v), want %q", v, ok, key)
	}
	if v, ok := got["remote_ocr_api_key"]; !ok || v != nil {
		t.Errorf("remote_ocr_api_key = %v (present %v), want null", v, ok)
	}
	if _, ok := got["llm_embedding_api_key"]; ok {
		t.Errorf("llm_embedding_api_key must be omitted: %s", b)
	}
	// Every setting is sent, null when unset, so it is cleared.
	for _, f := range []string{"output_type", "pages", "deskew", "user_args", "barcode_tag_mapping", "llm_request_timeout"} {
		if v, ok := got[f]; !ok || v != nil {
			t.Errorf("%s = %v (present %v), want null", f, v, ok)
		}
	}
	for _, f := range []string{"id", "app_logo", "externally_configured_variables"} {
		if _, ok := got[f]; ok {
			t.Errorf("read-only field %s must not be sent", f)
		}
	}
}

func TestGetConfig(t *testing.T) {
	body := `[{"id":1,"externally_configured_variables":["PAPERLESS_OCR_LANGUAGE"],"user_args":"{\"a\": 1}",` +
		`"llm_api_key":"**********","llm_embedding_api_key":null,"pages":3,"deskew":false,"app_title":"Docs"}]`
	empty := false
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/api/config/" {
			t.Errorf("unexpected path %s", r.URL.Path)
		}
		if empty {
			_, _ = w.Write([]byte(`[]`))
			return
		}
		_, _ = w.Write([]byte(body))
	}))
	defer srv.Close()
	c := NewClient(srv.URL, "t")

	cfg, err := GetConfig(t.Context(), c)
	if err != nil {
		t.Fatal(err)
	}
	if cfg.ID != 1 || *cfg.UserArgs != `{"a": 1}` || *cfg.LLMAPIKey != SecretMask || cfg.LLMEmbeddingAPIKey != nil ||
		*cfg.Pages != 3 || *cfg.Deskew || *cfg.AppTitle != "Docs" || cfg.OutputType != nil ||
		len(cfg.ExternallyConfiguredVariables) != 1 {
		t.Errorf("unexpected config: %+v", cfg)
	}

	empty = true
	if _, err := GetConfig(t.Context(), c); !errors.Is(err, ErrNotFound) {
		t.Errorf("want ErrNotFound, got %v", err)
	}
}
