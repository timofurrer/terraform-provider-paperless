// Copyright Timo Furrer 2026
// SPDX-License-Identifier: MPL-2.0

package provider

import (
	"context"
	"fmt"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"testing"

	"github.com/hashicorp/terraform-plugin-framework/datasource"
	"github.com/hashicorp/terraform-plugin-framework/resource"
	"github.com/hashicorp/terraform-plugin-testing/compare"
	tfresource "github.com/hashicorp/terraform-plugin-testing/helper/resource"
	"github.com/hashicorp/terraform-plugin-testing/knownvalue"
	"github.com/hashicorp/terraform-plugin-testing/plancheck"
	"github.com/hashicorp/terraform-plugin-testing/statecheck"
	"github.com/hashicorp/terraform-plugin-testing/terraform"
	"github.com/hashicorp/terraform-plugin-testing/tfjsonpath"
	"github.com/timofurrer/terraform-provider-paperless/internal/api"
)

func TestTagSchemas(t *testing.T) {
	var rresp resource.SchemaResponse
	NewTagResource().Schema(t.Context(), resource.SchemaRequest{}, &rresp)
	if rresp.Diagnostics.HasError() {
		t.Fatal(rresp.Diagnostics)
	}
	if diags := rresp.Schema.ValidateImplementation(t.Context()); diags.HasError() {
		t.Fatal(diags)
	}

	var dresp datasource.SchemaResponse
	NewTagDataSource().Schema(t.Context(), datasource.SchemaRequest{}, &dresp)
	if dresp.Diagnostics.HasError() {
		t.Fatal(dresp.Diagnostics)
	}
	if diags := dresp.Schema.ValidateImplementation(t.Context()); diags.HasError() {
		t.Fatal(diags)
	}
	// The data source returns every attribute of the resource.
	for name := range rresp.Schema.Attributes {
		if _, ok := dresp.Schema.Attributes[name]; !ok {
			t.Errorf("data source lacks resource attribute %q", name)
		}
	}
	if a := dresp.Schema.Attributes["owner"]; !a.IsOptional() || !a.IsComputed() {
		t.Error("data source owner must be optional and computed")
	}
}

func TestTagColorRegexp(t *testing.T) {
	for _, c := range []string{"#a6cee3", "#A6CEE3", "#000000"} {
		if !tagColorRegexp.MatchString(c) {
			t.Errorf("%q should be valid", c)
		}
	}
	for _, c := range []string{"", "a6cee3", "#a6cee", "#a6cee3f", "#gggggg", "red"} {
		if tagColorRegexp.MatchString(c) {
			t.Errorf("%q should be invalid", c)
		}
	}
}

// testAccTagCallerID returns the ID of the user the test token belongs to.
func testAccTagCallerID(t *testing.T, c *api.Client) int64 {
	t.Helper()
	var settings struct {
		User struct {
			ID int64 `json:"id"`
		} `json:"user"`
	}
	if err := c.Get(t.Context(), "/ui_settings/", nil, &settings); err != nil {
		t.Fatalf("reading the calling user: %s", err)
	}
	return settings.User.ID
}

// testAccTagCreateUser creates a non-admin user through the API (the
// paperless_user resource is tested separately) and deletes it after the test.
func testAccTagCreateUser(t *testing.T, c *api.Client) int64 {
	t.Helper()
	var u struct {
		ID int64 `json:"id"`
	}
	body := map[string]any{"username": testAccName(t, "user"), "password": testAccName(t, "pw")}
	if err := c.Post(t.Context(), "/users/", body, &u); err != nil {
		t.Fatalf("creating user: %s", err)
	}
	t.Cleanup(func() {
		_ = c.Delete(context.WithoutCancel(t.Context()), objectPath("/users/", u.ID))
	})
	return u.ID
}

// testAccTagCreateGroup creates a group without global permissions through
// the API and deletes it after the test.
func testAccTagCreateGroup(t *testing.T, c *api.Client) int64 {
	t.Helper()
	var g struct {
		ID int64 `json:"id"`
	}
	body := map[string]any{"name": testAccName(t, "group"), "permissions": []string{}}
	if err := c.Post(t.Context(), "/groups/", body, &g); err != nil {
		t.Fatalf("creating group: %s", err)
	}
	t.Cleanup(func() {
		_ = c.Delete(context.WithoutCancel(t.Context()), objectPath("/groups/", g.ID))
	})
	return g.ID
}

// testAccTagCreateTag creates a tag through the API, outside of Terraform,
// and deletes it after the test unless Terraform did already.
func testAccTagCreateTag(t *testing.T, c *api.Client, body map[string]any) int64 {
	t.Helper()
	var tag api.Tag
	if err := c.Post(t.Context(), api.TagsPath, body, &tag); err != nil {
		t.Fatalf("creating tag: %s", err)
	}
	t.Cleanup(func() {
		_ = c.Delete(context.WithoutCancel(t.Context()), objectPath(api.TagsPath, tag.ID))
	})
	return tag.ID
}

// testAccTagIDs renders IDs as an HCL list.
func testAccTagIDs(ids ...int64) string {
	s := make([]string, 0, len(ids))
	for _, id := range ids {
		s = append(s, strconv.FormatInt(id, 10))
	}
	return "[" + strings.Join(s, ", ") + "]"
}

// testAccTagIDSet is a state check value for a set of IDs.
func testAccTagIDSet(ids ...int64) knownvalue.Check {
	checks := make([]knownvalue.Check, 0, len(ids))
	for _, id := range ids {
		checks = append(checks, knownvalue.Int64Exact(id))
	}
	return knownvalue.SetExact(checks)
}

// testAccTagStateID returns the ID of the tag at addr in the state.
func testAccTagStateID(s *terraform.State, addr string) (int64, error) {
	rs, ok := s.RootModule().Resources[addr]
	if !ok {
		return 0, fmt.Errorf("%s not found in state", addr)
	}
	return strconv.ParseInt(rs.Primary.ID, 10, 64)
}

// testAccTagStoreID stores the ID of the tag at addr, for PreConfig functions
// of later steps.
func testAccTagStoreID(addr string, id *int64) tfresource.TestCheckFunc {
	return func(s *terraform.State) error {
		v, err := testAccTagStateID(s, addr)
		*id = v
		return err
	}
}

// testAccTagCheckAPI reads the tag at addr from the API and runs check on it,
// to verify what the server stores rather than what the state says.
func testAccTagCheckAPI(t *testing.T, addr string, check func(api.Tag) error) tfresource.TestCheckFunc {
	return func(s *terraform.State) error {
		id, err := testAccTagStateID(s, addr)
		if err != nil {
			return err
		}
		tag, err := getTag(t.Context(), testAccClient(t), id)
		if err != nil {
			return err
		}
		return check(*tag)
	}
}

// testAccTagPerms describes the owner and permissions as the API returns
// them (view includes change).
type testAccTagPerms struct {
	owner                     int64
	viewUsers, viewGroups     []int64
	changeUsers, changeGroups []int64
}

func (want testAccTagPerms) check(tag api.Tag) error {
	if tag.Owner == nil || *tag.Owner != want.owner {
		return fmt.Errorf("owner = %v, want %d", tag.Owner, want.owner)
	}
	if tag.Permissions == nil {
		return fmt.Errorf("no permissions in API response")
	}
	p := tag.Permissions
	for _, c := range []struct {
		what      string
		got, want []int64
	}{
		{"view.users", p.View.Users, want.viewUsers},
		{"view.groups", p.View.Groups, want.viewGroups},
		{"change.users", p.Change.Users, want.changeUsers},
		{"change.groups", p.Change.Groups, want.changeGroups},
	} {
		got := slices.Sorted(slices.Values(c.got))
		w := slices.Sorted(slices.Values(c.want))
		if !slices.Equal(got, w) {
			return fmt.Errorf("API permissions %s = %v, want %v", c.what, got, w)
		}
	}
	return nil
}

// testAccTagSetPermissions replaces permissions of a tag through the API,
// outside of Terraform.
func testAccTagSetPermissions(t *testing.T, id *int64, setPermissions map[string]any) func() {
	return func() {
		body := map[string]any{"set_permissions": setPermissions}
		if err := testAccClient(t).Patch(t.Context(), objectPath(api.TagsPath, *id), body, nil); err != nil {
			t.Fatalf("setting permissions outside of Terraform: %s", err)
		}
	}
}

func testAccTagConfig(body string) string {
	return testAccProviderConfig + "\nresource \"paperless_tag\" \"test\" {\n" + body + "\n}\n"
}

func TestAccTagResource_basic(t *testing.T) {
	c := testAccClient(t)
	admin := testAccTagCallerID(t, c)
	name := testAccName(t, "tag")
	const addr = "paperless_tag.test"
	idSame := statecheck.CompareValue(compare.ValuesSame())

	tfresource.ParallelTest(t, tfresource.TestCase{
		PreCheck:                 func() { testAccPreCheck(t) },
		ProtoV6ProviderFactories: testAccProtoV6ProviderFactories,
		CheckDestroy:             testAccCheckDestroyed(t, "paperless_tag", api.TagsPath),
		Steps: []tfresource.TestStep{
			{
				// Minimal configuration: server-assigned color, owner defaults
				// to the calling user, no permissions, matching "none".
				Config: testAccTagConfig(fmt.Sprintf(`name = %q`, name)),
				ConfigStateChecks: []statecheck.StateCheck{
					idSame.AddStateValue(addr, tfjsonpath.New("id")),
					statecheck.ExpectKnownValue(addr, tfjsonpath.New("name"), knownvalue.StringExact(name)),
					statecheck.ExpectKnownValue(addr, tfjsonpath.New("color"), knownvalue.StringRegexp(tagColorRegexp)),
					statecheck.ExpectKnownValue(addr, tfjsonpath.New("text_color"), knownvalue.StringRegexp(regexp.MustCompile(`^#(000000|ffffff)$`))),
					statecheck.ExpectKnownValue(addr, tfjsonpath.New("match"), knownvalue.StringExact("")),
					statecheck.ExpectKnownValue(addr, tfjsonpath.New("matching_algorithm"), knownvalue.StringExact("none")),
					statecheck.ExpectKnownValue(addr, tfjsonpath.New("is_insensitive"), knownvalue.Bool(true)),
					statecheck.ExpectKnownValue(addr, tfjsonpath.New("is_inbox_tag"), knownvalue.Bool(false)),
					statecheck.ExpectKnownValue(addr, tfjsonpath.New("parent"), knownvalue.Null()),
					statecheck.ExpectKnownValue(addr, tfjsonpath.New("owner"), knownvalue.Int64Exact(admin)),
					statecheck.ExpectKnownValue(addr, tfjsonpath.New("view_users"), testAccTagIDSet()),
					statecheck.ExpectKnownValue(addr, tfjsonpath.New("view_groups"), testAccTagIDSet()),
					statecheck.ExpectKnownValue(addr, tfjsonpath.New("change_users"), testAccTagIDSet()),
					statecheck.ExpectKnownValue(addr, tfjsonpath.New("change_groups"), testAccTagIDSet()),
				},
				Check: testAccTagCheckAPI(t, addr, func(tag api.Tag) error {
					if tag.MatchingAlgorithm != 0 {
						return fmt.Errorf("API matching_algorithm = %d, want 0 (none) instead of the API default", tag.MatchingAlgorithm)
					}
					return testAccTagPerms{owner: admin}.check(tag)
				}),
			},
			{
				// Every attribute updated in place.
				Config: testAccTagConfig(fmt.Sprintf(`
  name               = "%s-renamed"
  color              = "#123456"
  match              = "invoice receipt"
  matching_algorithm = "any"
  is_insensitive     = false
  is_inbox_tag       = true
`, name)),
				ConfigPlanChecks: tfresource.ConfigPlanChecks{
					PreApply: []plancheck.PlanCheck{
						plancheck.ExpectResourceAction(addr, plancheck.ResourceActionUpdate),
						plancheck.ExpectUnknownValue(addr, tfjsonpath.New("text_color")),
					},
				},
				ConfigStateChecks: []statecheck.StateCheck{
					idSame.AddStateValue(addr, tfjsonpath.New("id")),
					statecheck.ExpectKnownValue(addr, tfjsonpath.New("name"), knownvalue.StringExact(name+"-renamed")),
					statecheck.ExpectKnownValue(addr, tfjsonpath.New("color"), knownvalue.StringExact("#123456")),
					statecheck.ExpectKnownValue(addr, tfjsonpath.New("text_color"), knownvalue.StringExact("#ffffff")),
					statecheck.ExpectKnownValue(addr, tfjsonpath.New("match"), knownvalue.StringExact("invoice receipt")),
					statecheck.ExpectKnownValue(addr, tfjsonpath.New("matching_algorithm"), knownvalue.StringExact("any")),
					statecheck.ExpectKnownValue(addr, tfjsonpath.New("is_insensitive"), knownvalue.Bool(false)),
					statecheck.ExpectKnownValue(addr, tfjsonpath.New("is_inbox_tag"), knownvalue.Bool(true)),
					statecheck.ExpectKnownValue(addr, tfjsonpath.New("owner"), knownvalue.Int64Exact(admin)),
				},
				Check: testAccTagCheckAPI(t, addr, func(tag api.Tag) error {
					if tag.Name != name+"-renamed" || tag.Color != "#123456" || tag.Match != "invoice receipt" ||
						tag.MatchingAlgorithm != 1 || tag.IsInsensitive || !tag.IsInboxTag {
						return fmt.Errorf("API tag not updated: %+v", tag)
					}
					return nil
				}),
			},
			{
				ResourceName:      addr,
				ImportState:       true,
				ImportStateVerify: true,
			},
			{
				// Only the name changes: text_color stays known in the plan.
				Config: testAccTagConfig(fmt.Sprintf(`
  name               = "%s"
  color              = "#123456"
  match              = "invoice receipt"
  matching_algorithm = "any"
  is_insensitive     = false
  is_inbox_tag       = true
`, name)),
				ConfigPlanChecks: tfresource.ConfigPlanChecks{
					PreApply: []plancheck.PlanCheck{
						plancheck.ExpectResourceAction(addr, plancheck.ResourceActionUpdate),
						plancheck.ExpectKnownValue(addr, tfjsonpath.New("text_color"), knownvalue.StringExact("#ffffff")),
					},
				},
			},
			{
				// Back to the minimal configuration: the defaults apply again,
				// the color is kept.
				Config: testAccTagConfig(fmt.Sprintf(`name = %q`, name)),
				ConfigPlanChecks: tfresource.ConfigPlanChecks{
					PreApply: []plancheck.PlanCheck{
						plancheck.ExpectResourceAction(addr, plancheck.ResourceActionUpdate),
						plancheck.ExpectKnownValue(addr, tfjsonpath.New("color"), knownvalue.StringExact("#123456")),
						plancheck.ExpectKnownValue(addr, tfjsonpath.New("text_color"), knownvalue.StringExact("#ffffff")),
					},
				},
				ConfigStateChecks: []statecheck.StateCheck{
					idSame.AddStateValue(addr, tfjsonpath.New("id")),
					statecheck.ExpectKnownValue(addr, tfjsonpath.New("color"), knownvalue.StringExact("#123456")),
					statecheck.ExpectKnownValue(addr, tfjsonpath.New("match"), knownvalue.StringExact("")),
					statecheck.ExpectKnownValue(addr, tfjsonpath.New("matching_algorithm"), knownvalue.StringExact("none")),
					statecheck.ExpectKnownValue(addr, tfjsonpath.New("is_insensitive"), knownvalue.Bool(true)),
					statecheck.ExpectKnownValue(addr, tfjsonpath.New("is_inbox_tag"), knownvalue.Bool(false)),
				},
			},
		},
	})
}

// TestAccTagResource_ownerAndPermissions covers the inbox tag owned by a
// daily user and shared with a family group, then view-only and change
// grants, overlapping grants, owner changes and drift.
func TestAccTagResource_ownerAndPermissions(t *testing.T) {
	c := testAccClient(t)
	daily := testAccTagCreateUser(t, c)
	other := testAccTagCreateUser(t, c)
	extra := testAccTagCreateUser(t, c)
	family := testAccTagCreateGroup(t, c)
	friends := testAccTagCreateGroup(t, c)
	name := testAccName(t, "tag")
	const addr = "paperless_tag.test"
	var id int64

	// Permissions of steps 3 to 7: other may view and change (listed in
	// both view_users and change_users), friends may view, family may view
	// and change (listed in both view_groups and change_groups).
	sharedPerms := fmt.Sprintf(`
  view_users    = %s
  view_groups   = %s
  change_users  = %s
  change_groups = %s
`, testAccTagIDs(other), testAccTagIDs(family, friends), testAccTagIDs(other), testAccTagIDs(family))
	sharedAPI := testAccTagPerms{
		owner:        daily,
		viewUsers:    []int64{other},
		viewGroups:   []int64{family, friends},
		changeUsers:  []int64{other},
		changeGroups: []int64{family},
	}
	sharedState := []statecheck.StateCheck{
		statecheck.ExpectKnownValue(addr, tfjsonpath.New("view_users"), testAccTagIDSet(other)),
		statecheck.ExpectKnownValue(addr, tfjsonpath.New("view_groups"), testAccTagIDSet(family, friends)),
		statecheck.ExpectKnownValue(addr, tfjsonpath.New("change_users"), testAccTagIDSet(other)),
		statecheck.ExpectKnownValue(addr, tfjsonpath.New("change_groups"), testAccTagIDSet(family)),
	}
	// Permissions of steps 8 and 9: change grants only.
	changeOnlyConfig := testAccTagConfig(fmt.Sprintf(`
  name          = %q
  owner         = %d
  change_users  = [%d]
  change_groups = [%d]
`, name, daily, other, family))
	changeOnlyAPI := testAccTagPerms{
		owner:        daily,
		viewUsers:    []int64{other},
		viewGroups:   []int64{family},
		changeUsers:  []int64{other},
		changeGroups: []int64{family},
	}
	changeOnlyState := []statecheck.StateCheck{
		statecheck.ExpectKnownValue(addr, tfjsonpath.New("view_users"), testAccTagIDSet()),
		statecheck.ExpectKnownValue(addr, tfjsonpath.New("view_groups"), testAccTagIDSet()),
		statecheck.ExpectKnownValue(addr, tfjsonpath.New("change_users"), testAccTagIDSet(other)),
		statecheck.ExpectKnownValue(addr, tfjsonpath.New("change_groups"), testAccTagIDSet(family)),
	}
	withOwner := func(owner int64, checks ...statecheck.StateCheck) []statecheck.StateCheck {
		return append(slices.Clone(checks), statecheck.ExpectKnownValue(addr, tfjsonpath.New("owner"), knownvalue.Int64Exact(owner)))
	}

	tfresource.ParallelTest(t, tfresource.TestCase{
		PreCheck:                 func() { testAccPreCheck(t) },
		ProtoV6ProviderFactories: testAccProtoV6ProviderFactories,
		CheckDestroy:             testAccCheckDestroyed(t, "paperless_tag", api.TagsPath),
		Steps: []tfresource.TestStep{
			{
				// 1: the inbox tag of the daily user, changeable by the family.
				Config: testAccTagConfig(fmt.Sprintf(`
  name               = %q
  is_inbox_tag       = true
  matching_algorithm = "none"
  owner              = %d
  change_groups      = [%d]
`, name, daily, family)),
				ConfigStateChecks: withOwner(daily,
					statecheck.ExpectKnownValue(addr, tfjsonpath.New("is_inbox_tag"), knownvalue.Bool(true)),
					statecheck.ExpectKnownValue(addr, tfjsonpath.New("matching_algorithm"), knownvalue.StringExact("none")),
					statecheck.ExpectKnownValue(addr, tfjsonpath.New("view_users"), testAccTagIDSet()),
					statecheck.ExpectKnownValue(addr, tfjsonpath.New("view_groups"), testAccTagIDSet()),
					statecheck.ExpectKnownValue(addr, tfjsonpath.New("change_users"), testAccTagIDSet()),
					statecheck.ExpectKnownValue(addr, tfjsonpath.New("change_groups"), testAccTagIDSet(family)),
				),
				Check: tfresource.ComposeTestCheckFunc(
					testAccTagStoreID(addr, &id),
					testAccTagCheckAPI(t, addr, testAccTagPerms{
						owner:        daily,
						viewGroups:   []int64{family}, // change implies view
						changeGroups: []int64{family},
					}.check),
				),
			},
			{
				// 2: view-only grants next to the change grant.
				Config: testAccTagConfig(fmt.Sprintf(`
  name               = %q
  is_inbox_tag       = true
  matching_algorithm = "none"
  owner              = %d
  view_users         = [%d]
  view_groups        = [%d]
  change_groups      = [%d]
`, name, daily, other, friends, family)),
				ConfigStateChecks: withOwner(daily,
					statecheck.ExpectKnownValue(addr, tfjsonpath.New("view_users"), testAccTagIDSet(other)),
					statecheck.ExpectKnownValue(addr, tfjsonpath.New("view_groups"), testAccTagIDSet(friends)),
					statecheck.ExpectKnownValue(addr, tfjsonpath.New("change_users"), testAccTagIDSet()),
					statecheck.ExpectKnownValue(addr, tfjsonpath.New("change_groups"), testAccTagIDSet(family)),
				),
				Check: testAccTagCheckAPI(t, addr, testAccTagPerms{
					owner:        daily,
					viewUsers:    []int64{other},
					viewGroups:   []int64{family, friends},
					changeGroups: []int64{family},
				}.check),
			},
			{
				// 3: change grants for a user, and the same user and group in
				// view_* and change_*: must apply without a perpetual diff.
				Config: testAccTagConfig(fmt.Sprintf(`
  name               = %q
  is_inbox_tag       = true
  matching_algorithm = "none"
  owner              = %d
%s`, name, daily, sharedPerms)),
				ConfigStateChecks: withOwner(daily, sharedState...),
				Check:             testAccTagCheckAPI(t, addr, sharedAPI.check),
			},
			{
				// 4: owner changed to another user, permissions unchanged.
				Config: testAccTagConfig(fmt.Sprintf(`
  name               = %q
  is_inbox_tag       = true
  matching_algorithm = "none"
  owner              = %d
%s`, name, other, sharedPerms)),
				ConfigPlanChecks: tfresource.ConfigPlanChecks{
					PreApply: []plancheck.PlanCheck{plancheck.ExpectResourceAction(addr, plancheck.ResourceActionUpdate)},
				},
				ConfigStateChecks: withOwner(other, sharedState...),
				Check: testAccTagCheckAPI(t, addr, testAccTagPerms{
					owner:        other,
					viewUsers:    sharedAPI.viewUsers,
					viewGroups:   sharedAPI.viewGroups,
					changeUsers:  sharedAPI.changeUsers,
					changeGroups: sharedAPI.changeGroups,
				}.check),
			},
			{
				// 5: and back.
				Config: testAccTagConfig(fmt.Sprintf(`
  name               = %q
  is_inbox_tag       = true
  matching_algorithm = "none"
  owner              = %d
%s`, name, daily, sharedPerms)),
				ConfigStateChecks: withOwner(daily, sharedState...),
				Check:             testAccTagCheckAPI(t, addr, sharedAPI.check),
			},
			{
				// 6: owner removed from the configuration: the owner stays.
				Config: testAccTagConfig(fmt.Sprintf(`
  name               = %q
  is_inbox_tag       = true
  matching_algorithm = "none"
%s`, name, sharedPerms)),
				ConfigPlanChecks: tfresource.ConfigPlanChecks{
					PreApply: []plancheck.PlanCheck{plancheck.ExpectEmptyPlan()},
				},
				ConfigStateChecks: withOwner(daily, sharedState...),
				Check:             testAccTagCheckAPI(t, addr, sharedAPI.check),
			},
			{
				// 7: grants added outside of Terraform show up as drift and
				// are removed.
				PreConfig: testAccTagSetPermissions(t, &id, map[string]any{
					"view":   map[string]any{"users": []int64{other, extra}, "groups": []int64{family, friends}},
					"change": map[string]any{"users": []int64{other}, "groups": []int64{family, friends}},
				}),
				Config: testAccTagConfig(fmt.Sprintf(`
  name               = %q
  is_inbox_tag       = true
  matching_algorithm = "none"
%s`, name, sharedPerms)),
				ConfigPlanChecks: tfresource.ConfigPlanChecks{
					PreApply: []plancheck.PlanCheck{
						plancheck.ExpectResourceAction(addr, plancheck.ResourceActionUpdate),
						plancheck.ExpectKnownValue(addr, tfjsonpath.New("view_users"), testAccTagIDSet(other)),
						plancheck.ExpectKnownValue(addr, tfjsonpath.New("change_groups"), testAccTagIDSet(family)),
					},
				},
				ConfigStateChecks: withOwner(daily, sharedState...),
				Check:             testAccTagCheckAPI(t, addr, sharedAPI.check),
			},
			{
				// 8: change grants only, as in the target configuration.
				Config:            changeOnlyConfig,
				ConfigStateChecks: withOwner(daily, changeOnlyState...),
				Check:             testAccTagCheckAPI(t, addr, changeOnlyAPI.check),
			},
			{
				// 9: change grants left without their view grant (possible
				// with a set_permissions that only replaces "view") hide the
				// tag from those users and groups entirely: drift, repaired
				// on apply.
				PreConfig: testAccTagSetPermissions(t, &id, map[string]any{
					"view": map[string]any{"users": []int64{}, "groups": []int64{}},
				}),
				Config: changeOnlyConfig,
				ConfigPlanChecks: tfresource.ConfigPlanChecks{
					PreApply: []plancheck.PlanCheck{
						plancheck.ExpectResourceAction(addr, plancheck.ResourceActionUpdate),
						plancheck.ExpectKnownValue(addr, tfjsonpath.New("change_users"), testAccTagIDSet(other)),
						plancheck.ExpectKnownValue(addr, tfjsonpath.New("change_groups"), testAccTagIDSet(family)),
					},
				},
				ConfigStateChecks: withOwner(daily, changeOnlyState...),
				Check:             testAccTagCheckAPI(t, addr, changeOnlyAPI.check),
			},
			{
				// 10: all grants removed.
				Config: testAccTagConfig(fmt.Sprintf(`
  name  = %q
  owner = %d
`, name, daily)),
				ConfigStateChecks: withOwner(daily,
					statecheck.ExpectKnownValue(addr, tfjsonpath.New("view_users"), testAccTagIDSet()),
					statecheck.ExpectKnownValue(addr, tfjsonpath.New("view_groups"), testAccTagIDSet()),
					statecheck.ExpectKnownValue(addr, tfjsonpath.New("change_users"), testAccTagIDSet()),
					statecheck.ExpectKnownValue(addr, tfjsonpath.New("change_groups"), testAccTagIDSet()),
				),
				Check: testAccTagCheckAPI(t, addr, testAccTagPerms{owner: daily}.check),
			},
		},
	})
}

// TestAccTagResource_import brings a tag created outside of Terraform, with
// an owner, grants and a parent, under management with an import block, then
// checks `terraform import` against the resulting state.
func TestAccTagResource_import(t *testing.T) {
	c := testAccClient(t)
	daily := testAccTagCreateUser(t, c)
	other := testAccTagCreateUser(t, c)
	family := testAccTagCreateGroup(t, c)
	name := testAccName(t, "tag")
	parent := testAccTagCreateTag(t, c, map[string]any{"name": name + "-parent"})
	id := testAccTagCreateTag(t, c, map[string]any{
		"name":               name,
		"color":              "#ff0000",
		"match":              "Invoice",
		"matching_algorithm": 3,
		"is_insensitive":     false,
		"is_inbox_tag":       true,
		"parent":             parent,
		"owner":              daily,
		"set_permissions": map[string]any{
			"view":   map[string]any{"users": []int64{other}, "groups": []int64{}},
			"change": map[string]any{"users": []int64{}, "groups": []int64{family}},
		},
	})
	const addr = "paperless_tag.test"

	resourceConfig := testAccTagConfig(fmt.Sprintf(`
  name               = %q
  color              = "#ff0000"
  match              = "Invoice"
  matching_algorithm = "exact"
  is_insensitive     = false
  is_inbox_tag       = true
  parent             = %d
  owner              = %d
  view_users         = [%d]
  change_groups      = [%d]
`, name, parent, daily, other, family))

	tfresource.ParallelTest(t, tfresource.TestCase{
		PreCheck:                 func() { testAccPreCheck(t) },
		ProtoV6ProviderFactories: testAccProtoV6ProviderFactories,
		CheckDestroy:             testAccCheckDestroyed(t, "paperless_tag", api.TagsPath),
		Steps: []tfresource.TestStep{
			{
				Config: resourceConfig + fmt.Sprintf(`
import {
  to = %s
  id = "%d"
}
`, addr, id),
				ConfigPlanChecks: tfresource.ConfigPlanChecks{
					PreApply: []plancheck.PlanCheck{plancheck.ExpectResourceAction(addr, plancheck.ResourceActionNoop)},
				},
				ConfigStateChecks: []statecheck.StateCheck{
					statecheck.ExpectKnownValue(addr, tfjsonpath.New("id"), knownvalue.Int64Exact(id)),
					statecheck.ExpectKnownValue(addr, tfjsonpath.New("text_color"), knownvalue.StringExact("#000000")),
					statecheck.ExpectKnownValue(addr, tfjsonpath.New("parent"), knownvalue.Int64Exact(parent)),
					statecheck.ExpectKnownValue(addr, tfjsonpath.New("owner"), knownvalue.Int64Exact(daily)),
					statecheck.ExpectKnownValue(addr, tfjsonpath.New("view_users"), testAccTagIDSet(other)),
					statecheck.ExpectKnownValue(addr, tfjsonpath.New("view_groups"), testAccTagIDSet()),
					statecheck.ExpectKnownValue(addr, tfjsonpath.New("change_users"), testAccTagIDSet()),
					statecheck.ExpectKnownValue(addr, tfjsonpath.New("change_groups"), testAccTagIDSet(family)),
				},
			},
			{
				// The import block can go once the tag is in the state.
				Config: resourceConfig,
				ConfigPlanChecks: tfresource.ConfigPlanChecks{
					PreApply: []plancheck.PlanCheck{plancheck.ExpectEmptyPlan()},
				},
			},
			// Import steps take the configuration of the previous step: only
			// that one carries the required_providers block the test
			// framework generates, which OpenTofu needs to find the provider.
			{
				ResourceName:      addr,
				ImportState:       true,
				ImportStateVerify: true,
			},
			{
				ResourceName:  addr,
				ImportState:   true,
				ImportStateId: "not-a-number",
				ExpectError:   testAccTagErrorRegexp("expected a numeric object ID"),
			},
		},
	})
}

// TestAccTagResource_disappears deletes the tag outside of Terraform: it is
// removed from the state and created again.
func TestAccTagResource_disappears(t *testing.T) {
	name := testAccName(t, "tag")
	const addr = "paperless_tag.test"
	var id int64
	idDiffers := statecheck.CompareValue(compare.ValuesDiffer())
	config := testAccTagConfig(fmt.Sprintf(`name = %q`, name))

	tfresource.ParallelTest(t, tfresource.TestCase{
		PreCheck:                 func() { testAccPreCheck(t) },
		ProtoV6ProviderFactories: testAccProtoV6ProviderFactories,
		CheckDestroy:             testAccCheckDestroyed(t, "paperless_tag", api.TagsPath),
		Steps: []tfresource.TestStep{
			{
				Config:            config,
				ConfigStateChecks: []statecheck.StateCheck{idDiffers.AddStateValue(addr, tfjsonpath.New("id"))},
				Check:             testAccTagStoreID(addr, &id),
			},
			{
				PreConfig: func() {
					if err := testAccClient(t).Delete(t.Context(), objectPath(api.TagsPath, id)); err != nil {
						t.Fatalf("deleting tag outside of Terraform: %s", err)
					}
				},
				Config: config,
				ConfigPlanChecks: tfresource.ConfigPlanChecks{
					PreApply: []plancheck.PlanCheck{plancheck.ExpectResourceAction(addr, plancheck.ResourceActionCreate)},
				},
				ConfigStateChecks: []statecheck.StateCheck{idDiffers.AddStateValue(addr, tfjsonpath.New("id"))},
			},
		},
	})
}

// TestAccTagResource_parent nests a tag, moves it to another parent and
// makes it a top-level tag again.
func TestAccTagResource_parent(t *testing.T) {
	name := testAccName(t, "tag")
	const child = "paperless_tag.child"

	config := func(parent string) string {
		return testAccProviderConfig + fmt.Sprintf(`
resource "paperless_tag" "parent" {
  name = "%[1]s-parent"
}

resource "paperless_tag" "other" {
  name = "%[1]s-other"
}

resource "paperless_tag" "child" {
  name   = "%[1]s-child"
  parent = %[2]s
}
`, name, parent)
	}
	childParent := func(want string) tfresource.TestCheckFunc {
		return func(s *terraform.State) error {
			var wantID *int64
			if want != "" {
				id, err := testAccTagStateID(s, want)
				if err != nil {
					return err
				}
				wantID = &id
			}
			return testAccTagCheckAPI(t, child, func(tag api.Tag) error {
				switch {
				case wantID == nil && tag.Parent != nil:
					return fmt.Errorf("API parent = %d, want none", *tag.Parent)
				case wantID != nil && (tag.Parent == nil || *tag.Parent != *wantID):
					return fmt.Errorf("API parent = %v, want %d", tag.Parent, *wantID)
				}
				return nil
			})(s)
		}
	}

	tfresource.ParallelTest(t, tfresource.TestCase{
		PreCheck:                 func() { testAccPreCheck(t) },
		ProtoV6ProviderFactories: testAccProtoV6ProviderFactories,
		CheckDestroy:             testAccCheckDestroyed(t, "paperless_tag", api.TagsPath),
		Steps: []tfresource.TestStep{
			{
				Config: config("paperless_tag.parent.id"),
				ConfigStateChecks: []statecheck.StateCheck{
					statecheck.CompareValuePairs(child, tfjsonpath.New("parent"), "paperless_tag.parent", tfjsonpath.New("id"), compare.ValuesSame()),
					statecheck.ExpectKnownValue("paperless_tag.parent", tfjsonpath.New("parent"), knownvalue.Null()),
				},
				Check: childParent("paperless_tag.parent"),
			},
			{
				Config: config("paperless_tag.other.id"),
				ConfigPlanChecks: tfresource.ConfigPlanChecks{
					PreApply: []plancheck.PlanCheck{plancheck.ExpectResourceAction(child, plancheck.ResourceActionUpdate)},
				},
				ConfigStateChecks: []statecheck.StateCheck{
					statecheck.CompareValuePairs(child, tfjsonpath.New("parent"), "paperless_tag.other", tfjsonpath.New("id"), compare.ValuesSame()),
				},
				Check: childParent("paperless_tag.other"),
			},
			{
				Config: config("null"),
				ConfigPlanChecks: tfresource.ConfigPlanChecks{
					PreApply: []plancheck.PlanCheck{plancheck.ExpectResourceAction(child, plancheck.ResourceActionUpdate)},
				},
				ConfigStateChecks: []statecheck.StateCheck{
					statecheck.ExpectKnownValue(child, tfjsonpath.New("parent"), knownvalue.Null()),
				},
				Check: childParent(""),
			},
		},
	})
}
