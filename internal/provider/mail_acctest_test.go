// Copyright Timo Furrer 2026
// SPDX-License-Identifier: MPL-2.0

package provider

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"net/http/httputil"
	"net/url"
	"os"
	"slices"
	"strings"
	"sync"
	"testing"

	tfresource "github.com/hashicorp/terraform-plugin-testing/helper/resource"
	"github.com/hashicorp/terraform-plugin-testing/terraform"
	"github.com/timofurrer/terraform-provider-paperless/internal/api"
)

// testAccMailRecorder is a reverse proxy in front of the test instance that
// records the write requests the provider sends.
//
// It checks when the mail account password is sent: the API never returns
// the password (always "**********"), and the only endpoint that uses it,
// POST /api/mail_accounts/test/, logs in to the IMAP server, which the
// hermetic test instance does not have. What the server does with the
// requests (a PATCH without a password keeps the stored one) is documented
// in api.MailAccountRequest.
type testAccMailRecorder struct {
	url      string
	mu       sync.Mutex
	requests []testAccMailRequest
}

type testAccMailRequest struct {
	method string
	path   string
	body   map[string]any
}

// newTestAccMailRecorder starts the proxy for the duration of the test.
func newTestAccMailRecorder(t *testing.T) *testAccMailRecorder {
	t.Helper()
	testAccClient(t) // skips without TF_ACC
	target, err := url.Parse(os.Getenv("PAPERLESS_URL"))
	if err != nil {
		t.Fatalf("parsing PAPERLESS_URL: %s", err)
	}
	rec := &testAccMailRecorder{}
	proxy := &httputil.ReverseProxy{Rewrite: func(r *httputil.ProxyRequest) { r.SetURL(target) }}
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodGet && r.Method != http.MethodHead {
			b, err := io.ReadAll(r.Body)
			if err != nil {
				http.Error(w, err.Error(), http.StatusBadGateway)
				return
			}
			r.Body = io.NopCloser(bytes.NewReader(b))
			var body map[string]any
			_ = json.Unmarshal(b, &body)
			rec.mu.Lock()
			rec.requests = append(rec.requests, testAccMailRequest{method: r.Method, path: r.URL.Path, body: body})
			rec.mu.Unlock()
		}
		proxy.ServeHTTP(w, r)
	}))
	t.Cleanup(srv.Close)
	rec.url = srv.URL
	return rec
}

// providerConfig is the provider block that sends all requests through the
// recorder (the token still comes from PAPERLESS_TOKEN).
func (rec *testAccMailRecorder) providerConfig() string {
	return fmt.Sprintf("\nprovider \"paperless\" {\n  url = %q\n}\n", rec.url)
}

// take returns the requests recorded since the last call.
func (rec *testAccMailRecorder) take() []testAccMailRequest {
	rec.mu.Lock()
	defer rec.mu.Unlock()
	out := rec.requests
	rec.requests = nil
	return out
}

// checkPasswords checks the mail account requests (create and update) since
// the last check, e.g. "POST password=secret", "PATCH no password".
func (rec *testAccMailRecorder) checkPasswords(want ...string) tfresource.TestCheckFunc {
	return func(_ *terraform.State) error {
		got := []string{}
		for _, r := range rec.take() {
			if !strings.HasPrefix(r.path, "/api"+api.MailAccountsPath) || r.method == http.MethodDelete {
				continue
			}
			pw, ok := r.body["password"]
			if !ok {
				got = append(got, r.method+" no password")
				continue
			}
			got = append(got, fmt.Sprintf("%s password=%v", r.method, pw))
		}
		if want == nil {
			want = []string{}
		}
		if !slices.Equal(got, want) {
			return fmt.Errorf("mail account requests: got %q, want %q", got, want)
		}
		return nil
	}
}

// checkNoWrites checks that the provider changed nothing since the last
// check.
func (rec *testAccMailRecorder) checkNoWrites() tfresource.TestCheckFunc {
	return func(_ *terraform.State) error {
		if reqs := rec.take(); len(reqs) > 0 {
			var s []string
			for _, r := range reqs {
				s = append(s, r.method+" "+r.path)
			}
			return fmt.Errorf("unexpected write requests: %s", strings.Join(s, ", "))
		}
		return nil
	}
}

// testAccMailCreate creates an object through the API, outside of Terraform,
// and deletes it after the test unless Terraform (or a cascade) did already.
// It returns the ID.
func testAccMailCreate(t *testing.T, c *api.Client, collection string, body map[string]any) int64 {
	t.Helper()
	var obj struct {
		ID int64 `json:"id"`
	}
	if err := c.Post(t.Context(), collection, body, &obj); err != nil {
		t.Fatalf("creating %s: %s", collection, err)
	}
	t.Cleanup(func() {
		_ = c.Delete(context.WithoutCancel(t.Context()), objectPath(collection, obj.ID))
	})
	return obj.ID
}

// testAccMailDelete deletes an object outside of Terraform.
func testAccMailDelete(t *testing.T, collection string, id *int64) func() {
	return func() {
		if err := testAccClient(t).Delete(t.Context(), objectPath(collection, *id)); err != nil {
			t.Fatalf("deleting %s%d outside of Terraform: %s", collection, *id, err)
		}
	}
}

// testAccMailPatch changes an object outside of Terraform.
func testAccMailPatch(t *testing.T, collection string, id *int64, body map[string]any) func() {
	return func() {
		if err := testAccClient(t).Patch(t.Context(), objectPath(collection, *id), body, nil); err != nil {
			t.Fatalf("changing %s%d outside of Terraform: %s", collection, *id, err)
		}
	}
}

// testAccMailCheckAccountAPI reads the mail account paperless_mail_account.test
// from the API and runs check on it.
func testAccMailCheckAccountAPI(t *testing.T, check func(api.MailAccount) error) tfresource.TestCheckFunc {
	return func(s *terraform.State) error {
		id, err := testAccTagStateID(s, "paperless_mail_account.test")
		if err != nil {
			return err
		}
		a, err := getMailAccount(t.Context(), testAccClient(t), id)
		if err != nil {
			return err
		}
		return check(*a)
	}
}

// testAccMailCheckRuleAPI reads the mail rule paperless_mail_rule.test from
// the API and runs check on it.
func testAccMailCheckRuleAPI(t *testing.T, check func(api.MailRule) error) tfresource.TestCheckFunc {
	return func(s *terraform.State) error {
		id, err := testAccTagStateID(s, "paperless_mail_rule.test")
		if err != nil {
			return err
		}
		r, err := getMailRule(t.Context(), testAccClient(t), id)
		if err != nil {
			return err
		}
		return check(*r)
	}
}

// testAccMailPerms checks owner and permissions of an object as the API
// returns them.
func testAccMailPerms(o api.Ownership, want testAccTagPerms) error {
	return want.check(api.Tag{Ownership: o})
}
