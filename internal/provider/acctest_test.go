// Copyright Timo Furrer 2026
// SPDX-License-Identifier: MPL-2.0

package provider

import (
	"crypto/rand"
	"encoding/hex"
	"fmt"
	"os"
	"strconv"
	"testing"

	"github.com/hashicorp/terraform-plugin-framework/providerserver"
	"github.com/hashicorp/terraform-plugin-go/tfprotov6"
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
		for _, rs := range s.RootModule().Resources {
			if rs.Type != resourceType {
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
