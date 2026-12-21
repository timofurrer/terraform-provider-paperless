// Copyright Timo Furrer 2026
// SPDX-License-Identifier: MPL-2.0

package provider

import (
	"fmt"
	"regexp"
	"strings"
	"testing"

	"github.com/hashicorp/terraform-plugin-testing/compare"
	tfresource "github.com/hashicorp/terraform-plugin-testing/helper/resource"
	"github.com/hashicorp/terraform-plugin-testing/knownvalue"
	"github.com/hashicorp/terraform-plugin-testing/statecheck"
	"github.com/hashicorp/terraform-plugin-testing/tfjsonpath"
	"github.com/timofurrer/terraform-provider-paperless/internal/api"
)

// testAccTagErrorRegexp matches the given phrases in order, allowing for the
// line breaks Terraform inserts when it wraps diagnostics.
func testAccTagErrorRegexp(phrases ...string) *regexp.Regexp {
	quoted := make([]string, 0, len(phrases))
	for _, p := range phrases {
		quoted = append(quoted, strings.Join(strings.Fields(regexp.QuoteMeta(p)), `\s+`))
	}
	return regexp.MustCompile(strings.Join(quoted, `(.|\s)*`))
}

// TestAccTagDataSource_basic looks up a managed tag by name and compares all
// attributes. A second tag whose name differs only in case and has the same
// owner must not match.
func TestAccTagDataSource_basic(t *testing.T) {
	c := testAccClient(t)
	daily := testAccTagCreateUser(t, c)
	other := testAccTagCreateUser(t, c)
	family := testAccTagCreateGroup(t, c)
	name := testAccName(t, "tag")
	const (
		res = "paperless_tag.test"
		ds  = "data.paperless_tag.test"
	)

	config := testAccProviderConfig + fmt.Sprintf(`
resource "paperless_tag" "parent" {
  name = "%[1]s-parent"
}

resource "paperless_tag" "test" {
  name               = %[1]q
  color              = "#00ff00"
  match              = "electricity bill"
  matching_algorithm = "all"
  is_insensitive     = false
  is_inbox_tag       = true
  parent             = paperless_tag.parent.id
  owner              = %[2]d
  view_users         = [%[3]d]
  change_groups      = [%[4]d]
}

resource "paperless_tag" "upper" {
  name  = %[5]q
  owner = %[2]d
}

data "paperless_tag" "test" {
  name       = paperless_tag.test.name
  depends_on = [paperless_tag.test, paperless_tag.upper]
}
`, name, daily, other, family, strings.ToUpper(name))

	same := func(attr string) statecheck.StateCheck {
		return statecheck.CompareValuePairs(ds, tfjsonpath.New(attr), res, tfjsonpath.New(attr), compare.ValuesSame())
	}

	tfresource.ParallelTest(t, tfresource.TestCase{
		PreCheck:                 func() { testAccPreCheck(t) },
		ProtoV6ProviderFactories: testAccProtoV6ProviderFactories,
		CheckDestroy:             testAccCheckDestroyed(t, "paperless_tag", api.TagsPath),
		Steps: []tfresource.TestStep{
			{
				Config: config,
				ConfigStateChecks: []statecheck.StateCheck{
					same("id"), same("name"), same("color"), same("text_color"), same("match"),
					same("matching_algorithm"), same("is_insensitive"), same("is_inbox_tag"), same("parent"),
					same("owner"), same("view_users"), same("view_groups"), same("change_users"), same("change_groups"),
					statecheck.ExpectKnownValue(ds, tfjsonpath.New("matching_algorithm"), knownvalue.StringExact("all")),
					statecheck.ExpectKnownValue(ds, tfjsonpath.New("is_inbox_tag"), knownvalue.Bool(true)),
					statecheck.ExpectKnownValue(ds, tfjsonpath.New("owner"), knownvalue.Int64Exact(daily)),
					statecheck.ExpectKnownValue(ds, tfjsonpath.New("view_users"), testAccTagIDSet(other)),
					statecheck.ExpectKnownValue(ds, tfjsonpath.New("view_groups"), testAccTagIDSet()),
					statecheck.ExpectKnownValue(ds, tfjsonpath.New("change_groups"), testAccTagIDSet(family)),
					statecheck.CompareValuePairs(ds, tfjsonpath.New("parent"), "paperless_tag.parent", tfjsonpath.New("id"), compare.ValuesSame()),
				},
			},
		},
	})
}

// TestAccTagDataSource_owner looks up tags with the same name owned by
// different users, created outside of Terraform.
func TestAccTagDataSource_owner(t *testing.T) {
	c := testAccClient(t)
	admin := testAccTagCallerID(t, c)
	daily := testAccTagCreateUser(t, c)
	other := testAccTagCreateUser(t, c)
	name := testAccName(t, "tag")
	adminTag := testAccTagCreateTag(t, c, map[string]any{"name": name})
	dailyTag := testAccTagCreateTag(t, c, map[string]any{"name": name, "owner": daily})
	const ds = "data.paperless_tag.test"

	config := func(args string) string {
		return testAccProviderConfig + fmt.Sprintf(`
data "paperless_tag" "test" {
%s
}
`, args)
	}

	tfresource.ParallelTest(t, tfresource.TestCase{
		PreCheck:                 func() { testAccPreCheck(t) },
		ProtoV6ProviderFactories: testAccProtoV6ProviderFactories,
		Steps: []tfresource.TestStep{
			{
				Config:      config(fmt.Sprintf(`name = %q`, name)),
				ExpectError: testAccTagErrorRegexp(fmt.Sprintf(`More than one tag named %q found`, name), "Set owner"),
			},
			{
				Config: config(fmt.Sprintf(`
  name  = %q
  owner = %d
`, name, daily)),
				ConfigStateChecks: []statecheck.StateCheck{
					statecheck.ExpectKnownValue(ds, tfjsonpath.New("id"), knownvalue.Int64Exact(dailyTag)),
					statecheck.ExpectKnownValue(ds, tfjsonpath.New("owner"), knownvalue.Int64Exact(daily)),
					// The API default, as the tag was not created by Terraform.
					statecheck.ExpectKnownValue(ds, tfjsonpath.New("matching_algorithm"), knownvalue.StringExact("any")),
					statecheck.ExpectKnownValue(ds, tfjsonpath.New("view_users"), testAccTagIDSet()),
					statecheck.ExpectKnownValue(ds, tfjsonpath.New("change_groups"), testAccTagIDSet()),
				},
			},
			{
				Config: config(fmt.Sprintf(`
  name  = %q
  owner = %d
`, name, admin)),
				ConfigStateChecks: []statecheck.StateCheck{
					statecheck.ExpectKnownValue(ds, tfjsonpath.New("id"), knownvalue.Int64Exact(adminTag)),
					statecheck.ExpectKnownValue(ds, tfjsonpath.New("owner"), knownvalue.Int64Exact(admin)),
				},
			},
			{
				Config: config(fmt.Sprintf(`
  name  = %q
  owner = %d
`, name, other)),
				ExpectError: testAccTagErrorRegexp(fmt.Sprintf(`No tag named %q owned by user %d found`, name, other)),
			},
			{
				Config:      config(fmt.Sprintf(`name = %q`, strings.ToUpper(name))),
				ExpectError: testAccTagErrorRegexp(fmt.Sprintf(`No tag named %q found`, strings.ToUpper(name))),
			},
		},
	})
}
