// Copyright Timo Furrer 2026
// SPDX-License-Identifier: MPL-2.0

package provider

import (
	"fmt"
	"os"
	"regexp"
	"testing"

	tfresource "github.com/hashicorp/terraform-plugin-testing/helper/resource"
	"github.com/hashicorp/terraform-plugin-testing/knownvalue"
	"github.com/hashicorp/terraform-plugin-testing/plancheck"
	"github.com/hashicorp/terraform-plugin-testing/statecheck"
	"github.com/hashicorp/terraform-plugin-testing/terraform"
	"github.com/hashicorp/terraform-plugin-testing/tfjsonpath"
	"github.com/timofurrer/terraform-provider-paperless/internal/api"
)

const testAccUISettingsAddr = "paperless_ui_settings.test"

// testAccUISettingsUser creates a user with the permissions the web UI needs
// for its settings and returns the user's ID, name and API token.
func testAccUISettingsUser(t *testing.T) (int64, string, string) {
	t.Helper()
	name, password := testAccName(t, "ui"), testAccName(t, "pw")
	id := testAccWorkflowObject(t, "/users/", map[string]any{
		"username": name, "password": password, "user_permissions": []string{"view_uisettings", "add_uisettings"},
	})
	token, err := testAccLogin(t.Context(), name, password)
	if err != nil {
		t.Fatal(err)
	}
	return id, name, token
}

// testAccUISettingsConfig declares the resource with a provider alias that
// uses the user's own token, next to the default provider (the admin).
func testAccUISettingsConfig(token, username, settings string) string {
	return fmt.Sprintf(`
provider "paperless" {}

provider "paperless" {
  alias = "user"
  token = %q
}

resource "paperless_ui_settings" "test" {
  provider = paperless.user
  username = %q
  settings = %s
}
`, token, username, settings)
}

// testAccUISettingsStored returns the settings stored for the token's user,
// without the values the server adds on every read.
func testAccUISettingsStored(t *testing.T, token string) (map[string]any, error) {
	s, err := api.GetUISettings(t.Context(), api.NewClient(os.Getenv("PAPERLESS_URL"), token))
	if err != nil {
		return nil, err
	}
	stored := uiSettingsRemove(s.Settings, map[string]any{"update_checking": map[string]any{"backend_setting": nil}})
	for _, k := range api.ServerUISettings {
		delete(stored, k)
	}
	return stored, nil
}

// testAccUISettingsSet replaces the user's stored settings, as the web UI does.
func testAccUISettingsSet(t *testing.T, token, settings string) {
	t.Helper()
	if err := api.StoreUISettings(t.Context(), api.NewClient(os.Getenv("PAPERLESS_URL"), token), mustDecodeUISettings(t, settings)); err != nil {
		t.Fatal(err)
	}
}

// testAccUISettingsCheck checks the user's stored settings against want.
func testAccUISettingsCheck(t *testing.T, token, want string) tfresource.TestCheckFunc {
	return func(*terraform.State) error {
		stored, err := testAccUISettingsStored(t, token)
		if err != nil {
			return err
		}
		got, err := encodeUISettings(stored)
		if err != nil {
			return err
		}
		if !jsonEqual(got, want) {
			return fmt.Errorf("stored UI settings %s, want %s", got, want)
		}
		return nil
	}
}

// TestAccUISettingsResource manages two settings of a user next to settings
// the user changes in the web UI: create, update, drift, settings no longer
// managed, formatting, destroy.
func TestAccUISettingsResource(t *testing.T) {
	id, name, token := testAccUISettingsUser(t)
	const unmanaged = `{"dark_mode":{"enabled":"true","use_system":false},"documentListSize":75}`
	testAccUISettingsSet(t, token, unmanaged)

	tfresource.ParallelTest(t, tfresource.TestCase{
		PreCheck:                 func() { testAccPreCheck(t) },
		ProtoV6ProviderFactories: testAccProtoV6ProviderFactories,
		// Destroy removes the managed settings and keeps the user's own,
		// including the change from the drift step.
		CheckDestroy: func(s *terraform.State) error {
			return testAccUISettingsCheck(t, token, `{"dark_mode":{"enabled":"false","use_system":false},"documentListSize":75}`)(s)
		},
		Steps: []tfresource.TestStep{
			{
				Config: testAccUISettingsConfig(token, name, `jsonencode({ document_editing = { auto_suggest = false } })`),
				ConfigStateChecks: []statecheck.StateCheck{
					statecheck.ExpectKnownValue(testAccUISettingsAddr, tfjsonpath.New("id"), knownvalue.Int64Exact(id)),
					statecheck.ExpectKnownValue(testAccUISettingsAddr, tfjsonpath.New("settings"),
						knownvalue.StringExact(`{"document_editing":{"auto_suggest":false}}`)),
				},
				Check: testAccUISettingsCheck(t, token,
					`{"dark_mode":{"enabled":"true","use_system":false},"documentListSize":75,"document_editing":{"auto_suggest":false}}`),
			},
			{
				Config: testAccUISettingsConfig(token, name, `jsonencode({
    document_editing = { auto_suggest = false, suggestion_source = "both" }
    saved_views      = { warn_on_unsaved_change = false }
  })`),
				ConfigPlanChecks: tfresource.ConfigPlanChecks{
					PreApply: []plancheck.PlanCheck{plancheck.ExpectResourceAction(testAccUISettingsAddr, plancheck.ResourceActionUpdate)},
				},
				Check: testAccUISettingsCheck(t, token, `{"dark_mode":{"enabled":"true","use_system":false},"documentListSize":75,`+
					`"document_editing":{"auto_suggest":false,"suggestion_source":"both"},"saved_views":{"warn_on_unsaved_change":false}}`),
			},
			{
				// The user changes a managed setting and one of their own in the
				// web UI: the plan reverts the first and keeps the second.
				PreConfig: func() {
					testAccUISettingsSet(t, token, `{"dark_mode":{"enabled":"false","use_system":false},"documentListSize":75,`+
						`"document_editing":{"auto_suggest":true,"suggestion_source":"both"},"saved_views":{"warn_on_unsaved_change":false}}`)
				},
				Config: testAccUISettingsConfig(token, name, `jsonencode({
    document_editing = { auto_suggest = false, suggestion_source = "both" }
    saved_views      = { warn_on_unsaved_change = false }
  })`),
				ConfigPlanChecks: tfresource.ConfigPlanChecks{
					PreApply: []plancheck.PlanCheck{plancheck.ExpectResourceAction(testAccUISettingsAddr, plancheck.ResourceActionUpdate)},
				},
				Check: testAccUISettingsCheck(t, token, `{"dark_mode":{"enabled":"false","use_system":false},"documentListSize":75,`+
					`"document_editing":{"auto_suggest":false,"suggestion_source":"both"},"saved_views":{"warn_on_unsaved_change":false}}`),
			},
			{
				// Settings no longer managed are removed; saved_views is empty then.
				Config: testAccUISettingsConfig(token, name, `jsonencode({ document_editing = { auto_suggest = false } })`),
				Check: testAccUISettingsCheck(t, token,
					`{"dark_mode":{"enabled":"false","use_system":false},"documentListSize":75,"document_editing":{"auto_suggest":false}}`),
			},
			{
				// The configuration's own formatting is kept in the state, so the
				// plan after the apply is empty (the server's formatting and key
				// order do not matter).
				Config: testAccUISettingsConfig(token, name, `<<-EOT
    {
      "document_editing": { "auto_suggest": false }
    }
  EOT`),
				Check: testAccUISettingsCheck(t, token,
					`{"dark_mode":{"enabled":"false","use_system":false},"documentListSize":75,"document_editing":{"auto_suggest":false}}`),
			},
			{
				// A managed setting removed outside of Terraform is set again.
				PreConfig: func() {
					testAccUISettingsSet(t, token, `{"dark_mode":{"enabled":"false","use_system":false},"documentListSize":75}`)
				},
				Config: testAccUISettingsConfig(token, name, `jsonencode({ document_editing = { auto_suggest = false } })`),
				ConfigPlanChecks: tfresource.ConfigPlanChecks{
					PreApply: []plancheck.PlanCheck{plancheck.ExpectResourceAction(testAccUISettingsAddr, plancheck.ResourceActionUpdate)},
				},
				Check: testAccUISettingsCheck(t, token,
					`{"dark_mode":{"enabled":"false","use_system":false},"documentListSize":75,"document_editing":{"auto_suggest":false}}`),
			},
		},
	})
}

// TestAccUISettingsResource_otherUser: the API acts on the token's user, so a
// resource whose provider token belongs to someone else fails at plan time
// (here the common mistake: no provider alias, so the admin's token is used)
// and nothing is written.
func TestAccUISettingsResource_otherUser(t *testing.T) {
	_, name, token := testAccUISettingsUser(t)

	tfresource.ParallelTest(t, tfresource.TestCase{
		PreCheck:                 func() { testAccPreCheck(t) },
		ProtoV6ProviderFactories: testAccProtoV6ProviderFactories,
		Steps: []tfresource.TestStep{
			{
				Config: testAccProviderConfig + fmt.Sprintf(`
resource "paperless_ui_settings" "test" {
  username = %q
  settings = jsonencode({ document_editing = { auto_suggest = false } })
}
`, name),
				ExpectError: regexp.MustCompile(`(?s)API token of another user.*belongs to the user "admin"`),
			},
		},
	})
	if stored, err := testAccUISettingsStored(t, token); err != nil {
		t.Fatal(err)
	} else if len(stored) > 0 {
		t.Errorf("settings written for %s: %v", name, stored)
	}
}

func TestAccUISettingsResource_validation(t *testing.T) {
	tfresource.ParallelTest(t, tfresource.TestCase{
		PreCheck:                 func() { testAccPreCheck(t) },
		ProtoV6ProviderFactories: testAccProtoV6ProviderFactories,
		Steps: []tfresource.TestStep{
			{
				Config: testAccProviderConfig + `
resource "paperless_ui_settings" "test" {
  username = "admin"
  settings = jsonencode({ app_title = "Documents" })
}
`,
				PlanOnly:    true,
				ExpectError: regexp.MustCompile(`Settings computed by the server`),
			},
			{
				Config: testAccProviderConfig + `
resource "paperless_ui_settings" "test" {
  username = "admin"
  settings = jsonencode(["document_editing"])
}
`,
				PlanOnly:    true,
				ExpectError: regexp.MustCompile(`Invalid JSON object`),
			},
		},
	})
}
