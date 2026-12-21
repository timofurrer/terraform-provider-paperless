// Copyright Timo Furrer 2026
// SPDX-License-Identifier: MPL-2.0

package api

import (
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

func TestUserRequestOmitsEmptyPassword(t *testing.T) {
	b, err := json.Marshal(UserRequest{Username: "a", Groups: []int64{}, UserPermissions: []string{}})
	if err != nil {
		t.Fatal(err)
	}
	if strings.Contains(string(b), "password") {
		t.Errorf("empty password must not be sent: %s", b)
	}
	b, _ = json.Marshal(UserRequest{Username: "a", Password: "x"})
	if !strings.Contains(string(b), `"password":"x"`) {
		t.Errorf("password missing: %s", b)
	}
}

func TestFindByExactName(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Query().Get("name__iexact") == "" && r.URL.Query().Get("username__iexact") == "" {
			t.Errorf("missing iexact filter: %s", r.URL)
		}
		switch r.URL.Path {
		case "/api/groups/":
			_, _ = w.Write([]byte(`{"count":2,"next":null,"results":[{"id":1,"name":"Family"},{"id":2,"name":"family"}]}`))
		case "/api/users/":
			_, _ = w.Write([]byte(`{"count":1,"next":null,"results":[{"id":5,"username":"Bob","password":"**********"}]}`))
		}
	}))
	defer srv.Close()
	c := NewClient(srv.URL, "t")

	g, err := FindGroupByName(t.Context(), c, "family")
	if err != nil || g.ID != 2 {
		t.Fatalf("got %v, %v", g, err)
	}
	if _, err := FindGroupByName(t.Context(), c, "FAMILY"); !errors.Is(err, ErrNotFound) {
		t.Errorf("want ErrNotFound, got %v", err)
	}
	u, err := FindUserByUsername(t.Context(), c, "Bob")
	if err != nil || u.ID != 5 {
		t.Fatalf("got %v, %v", u, err)
	}
	if _, err := FindUserByUsername(t.Context(), c, "bob"); !errors.Is(err, ErrNotFound) {
		t.Errorf("want ErrNotFound, got %v", err)
	}
}
