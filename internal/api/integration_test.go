// Copyright Timo Furrer 2026
// SPDX-License-Identifier: MPL-2.0

package api

import (
	"os"
	"strconv"
	"testing"
)

// testInstance returns a client for the disposable instance from testenv/, or
// skips the test unless TF_ACC, PAPERLESS_URL and PAPERLESS_TOKEN are set.
func testInstance(t *testing.T) *Client {
	t.Helper()
	url, token := os.Getenv("PAPERLESS_URL"), os.Getenv("PAPERLESS_TOKEN")
	if os.Getenv("TF_ACC") == "" || url == "" || token == "" {
		t.Skip("set TF_ACC, PAPERLESS_URL and PAPERLESS_TOKEN (make testenv-up; eval \"$(testenv/token.sh)\")")
	}
	return NewClient(url, token)
}

func TestIntegration_ServerInfoAndList(t *testing.T) {
	c := testInstance(t)

	info, err := c.ServerInfo(t.Context())
	if err != nil {
		t.Fatal(err)
	}
	got, err := strconv.Atoi(info.APIVersion)
	if err != nil {
		t.Fatalf("unexpected X-Api-Version %q: %v", info.APIVersion, err)
	}
	if want, _ := strconv.Atoi(APIVersion); got < want {
		t.Fatalf("server API version %d is older than %d", got, want)
	}
	t.Logf("Paperless-ngx %s, API version %s", info.Version, info.APIVersion)

	type user struct {
		ID       int64  `json:"id"`
		Username string `json:"username"`
	}
	users, err := ListAll[user](t.Context(), c, "/users/", nil)
	if err != nil {
		t.Fatal(err)
	}
	if len(users) == 0 {
		t.Fatal("expected at least the admin user")
	}
}
