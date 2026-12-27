// Copyright Timo Furrer 2026
// SPDX-License-Identifier: MPL-2.0

package provider

import (
	"context"
	"crypto/rand"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"net/url"
	"os"
	"slices"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/hashicorp/terraform-plugin-framework/providerserver"
	"github.com/hashicorp/terraform-plugin-go/tfprotov6"
	"github.com/hashicorp/terraform-plugin-testing/helper/resource"
	"github.com/hashicorp/terraform-plugin-testing/terraform"
	"github.com/timofurrer/terraform-provider-paperless/internal/api"
)

// Acceptance tests run against the disposable instance from testenv/ (never an
// instance with real data):
//
//	make testenv-up            # or: testenv/pod.sh up
//	eval "$(testenv/token.sh)"
//	make testacc RUN=TestAccTag
//
// resource.Test skips the test unless TF_ACC is set. Terraform is found on
// PATH, or set TF_ACC_TERRAFORM_PATH. For OpenTofu see `make testacc-tofu`.

// testAccProtoV6ProviderFactories starts the provider in-process for
// acceptance tests.
var testAccProtoV6ProviderFactories = map[string]func() (tfprotov6.ProviderServer, error){
	"paperless": providerserver.NewProtocol6WithError(New("test")()),
}

// testAccProviderConfig is the provider block for test configurations; url
// and token come from PAPERLESS_URL and PAPERLESS_TOKEN.
const testAccProviderConfig = `
provider "paperless" {}
`

// testAccPreCheck fails the test early when the test instance is not
// configured. Use it as PreCheck: func() { testAccPreCheck(t) }.
func testAccPreCheck(t *testing.T) {
	t.Helper()
	if os.Getenv("PAPERLESS_URL") == "" || os.Getenv("PAPERLESS_TOKEN") == "" {
		t.Fatal(`PAPERLESS_URL and PAPERLESS_TOKEN must be set for acceptance tests: make testenv-up; eval "$(testenv/token.sh)"`)
	}
}

// testAccClient returns an API client for the test instance, for checks and
// for creating objects outside of Terraform (e.g. to test import). Like
// resource.Test it skips the test unless TF_ACC is set, so tests may call it
// before resource.Test.
func testAccClient(t *testing.T) *api.Client {
	t.Helper()
	if os.Getenv("TF_ACC") == "" {
		t.Skip("acceptance test: set TF_ACC=1 (make testacc)")
	}
	testAccPreCheck(t)
	return api.NewClient(os.Getenv("PAPERLESS_URL"), os.Getenv("PAPERLESS_TOKEN"))
}

// testAccName returns a name that is unique per test run, e.g.
// "tf-acc-tag-1a2b3c4d", so tests can run in parallel and leftovers from
// failed runs do not collide.
func testAccName(t *testing.T, prefix string) string {
	t.Helper()
	b := make([]byte, 4)
	if _, err := rand.Read(b); err != nil {
		t.Fatal(err)
	}
	return fmt.Sprintf("tf-acc-%s-%s", prefix, hex.EncodeToString(b))
}

// testAccCheckDestroyed returns a CheckDestroy function that verifies that no
// resource of resourceType in the state still exists at collection (e.g.
// "paperless_tag", "/tags/").
func testAccCheckDestroyed(t *testing.T, resourceType, collection string) func(*terraform.State) error {
	return func(s *terraform.State) error {
		client := testAccClient(t)
		for address, rs := range s.RootModule().Resources {
			// Data sources share the resource type but are not destroyed.
			if rs.Type != resourceType || strings.HasPrefix(address, "data.") {
				continue
			}
			id, err := strconv.ParseInt(rs.Primary.ID, 10, 64)
			if err != nil {
				return fmt.Errorf("%s: unexpected ID %q", resourceType, rs.Primary.ID)
			}
			err = client.Get(t.Context(), objectPath(collection, id), nil, nil)
			switch {
			case err == nil:
				return fmt.Errorf("%s %d still exists", resourceType, id)
			case !api.IsNotFound(err):
				return fmt.Errorf("checking %s %d: %w", resourceType, id, err)
			}
		}
		return nil
	}
}

// errLoginRejected is returned by testAccLogin when the credentials are wrong.
var errLoginRejected = errors.New("login rejected")

// testAccLogin gets an API token for a user of the test instance through
// POST /api/token/, as a user (or the web UI) would. The endpoint is
// throttled (HTTP 429 with Retry-After), so it retries for up to a minute.
func testAccLogin(ctx context.Context, username, password string) (string, error) {
	form := url.Values{"username": {username}, "password": {password}}
	for range 30 {
		req, err := http.NewRequestWithContext(ctx, http.MethodPost, os.Getenv("PAPERLESS_URL")+"/api/token/", strings.NewReader(form.Encode()))
		if err != nil {
			return "", err
		}
		req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
		resp, err := http.DefaultClient.Do(req)
		if err != nil {
			return "", err
		}
		var out struct {
			Token string `json:"token"`
		}
		decodeErr := json.NewDecoder(resp.Body).Decode(&out)
		_ = resp.Body.Close()
		switch {
		case resp.StatusCode == http.StatusOK && decodeErr == nil:
			return out.Token, nil
		case resp.StatusCode == http.StatusOK:
			return "", fmt.Errorf("POST /api/token/: %w", decodeErr)
		case resp.StatusCode == http.StatusBadRequest:
			return "", fmt.Errorf("%s: %w", username, errLoginRejected)
		case resp.StatusCode != http.StatusTooManyRequests:
			return "", fmt.Errorf("POST /api/token/: HTTP %d", resp.StatusCode)
		}
		wait := 2 * time.Second
		if s, err := strconv.Atoi(resp.Header.Get("Retry-After")); err == nil && s > 0 {
			wait = time.Duration(s) * time.Second
		}
		select {
		case <-ctx.Done():
			return "", ctx.Err()
		case <-time.After(wait):
		}
	}
	return "", errors.New("POST /api/token/ stayed throttled")
}

// testAccCheckSorted checks that the list attribute of the data source at addr
// has elements, sorted by the string attribute key.
func testAccCheckSorted(addr, list, key string) resource.TestCheckFunc {
	return func(s *terraform.State) error {
		attrs := s.RootModule().Resources[addr].Primary.Attributes
		var values []string
		for i := 0; ; i++ {
			v, ok := attrs[fmt.Sprintf("%s.%d.%s", list, i, key)]
			if !ok {
				break
			}
			values = append(values, v)
		}
		if len(values) == 0 || !slices.IsSorted(values) {
			return fmt.Errorf("%s of %s not sorted by %s: %q", list, addr, key, values)
		}
		return nil
	}
}
