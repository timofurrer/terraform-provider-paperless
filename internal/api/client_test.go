// Copyright Timo Furrer 2026
// SPDX-License-Identifier: MPL-2.0

package api

import (
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strconv"
	"sync/atomic"
	"testing"
)

type tag struct {
	ID   int64  `json:"id"`
	Name string `json:"name"`
}

func TestClient_SetsAuthAndVersionHeaders(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if got := r.Header.Get("Authorization"); got != "Token secret" {
			t.Errorf("Authorization = %q, want %q", got, "Token secret")
		}
		if got := r.Header.Get("Accept"); got != "application/json; version="+APIVersion {
			t.Errorf("Accept = %q", got)
		}
		if r.URL.Path != "/api/tags/1/" {
			t.Errorf("path = %q, want /api/tags/1/", r.URL.Path)
		}
		_ = json.NewEncoder(w).Encode(tag{ID: 1, Name: "Inbox"})
	}))
	t.Cleanup(srv.Close)

	c := NewClient(srv.URL+"/", "secret")
	var got tag
	if err := c.Get(t.Context(), "/tags/1/", nil, &got); err != nil {
		t.Fatal(err)
	}
	if got.Name != "Inbox" {
		t.Errorf("name = %q, want Inbox", got.Name)
	}
}

func TestListAll_FollowsNextLinks(t *testing.T) {
	var srv *httptest.Server
	srv = httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Query().Get("page_size") != strconv.Itoa(listPageSize) {
			t.Errorf("page_size = %q", r.URL.Query().Get("page_size"))
		}
		if r.URL.Query().Get("name__iexact") != "inbox" {
			t.Errorf("filter lost: %q", r.URL.RawQuery)
		}
		pageNo, _ := strconv.Atoi(r.URL.Query().Get("page"))
		if pageNo == 0 {
			pageNo = 1
		}
		var next *string
		if pageNo < 3 {
			q := r.URL.Query()
			q.Set("page", strconv.Itoa(pageNo+1))
			n := srv.URL + r.URL.Path + "?" + q.Encode()
			next = &n
		}
		_ = json.NewEncoder(w).Encode(map[string]any{
			"count":   3,
			"next":    next,
			"results": []tag{{ID: int64(pageNo), Name: fmt.Sprintf("tag-%d", pageNo)}},
		})
	}))
	t.Cleanup(srv.Close)

	c := NewClient(srv.URL, "secret")
	got, err := ListAll[tag](t.Context(), c, "/tags/", url.Values{"name__iexact": {"inbox"}})
	if err != nil {
		t.Fatal(err)
	}
	if len(got) != 3 || got[2].ID != 3 {
		t.Errorf("got %+v, want 3 tags", got)
	}
}

func TestClient_ErrorsAndNotFound(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/api/tags/404/":
			w.WriteHeader(http.StatusNotFound)
			_, _ = w.Write([]byte(`{"detail":"No Tag matches the given query."}`))
		default:
			w.WriteHeader(http.StatusBadRequest)
			_, _ = w.Write([]byte(`{"name":["This field is required."]}`))
		}
	}))
	t.Cleanup(srv.Close)
	c := NewClient(srv.URL, "secret")

	err := c.Get(t.Context(), "/tags/404/", nil, &tag{})
	if !IsNotFound(err) {
		t.Errorf("IsNotFound(%v) = false", err)
	}

	err = c.Post(t.Context(), "/tags/", map[string]any{}, &tag{})
	if err == nil || IsNotFound(err) {
		t.Fatalf("want a 400 APIError, got %v", err)
	}
}

func TestClient_RetriesTooManyRequests(t *testing.T) {
	var calls atomic.Int32
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if calls.Add(1) == 1 {
			w.Header().Set("Retry-After", "1")
			w.WriteHeader(http.StatusTooManyRequests)
			return
		}
		_ = json.NewEncoder(w).Encode(tag{ID: 7})
	}))
	t.Cleanup(srv.Close)

	c := NewClient(srv.URL, "secret", WithMaxRetries(1))
	var got tag
	if err := c.Get(t.Context(), "/tags/7/", nil, &got); err != nil {
		t.Fatal(err)
	}
	if calls.Load() != 2 || got.ID != 7 {
		t.Errorf("calls = %d, id = %d; want 2 calls and id 7", calls.Load(), got.ID)
	}
}

func TestClient_ServerInfo(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("X-Api-Version", "10")
		w.Header().Set("X-Version", "3.6.2")
		_, _ = w.Write([]byte(`{}`))
	}))
	t.Cleanup(srv.Close)

	info, err := NewClient(srv.URL, "secret").ServerInfo(t.Context())
	if err != nil {
		t.Fatal(err)
	}
	if info.APIVersion != "10" || info.Version != "3.6.2" {
		t.Errorf("got %+v", info)
	}
}
