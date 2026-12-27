// Copyright Timo Furrer 2026
// SPDX-License-Identifier: MPL-2.0

package provider

import (
	"context"
	"fmt"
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

// The correspondent, document type and storage path tests are the same tests
// run against each kind of object; the Test... functions at the end of this file
// and in storage_path_test.go pick the kind.

// testAccKind is what differs between the kinds in the tests.
type testAccKind struct {
	// resourceType is the resource and data source type, e.g. paperless_correspondent.
	resourceType string
	// plural is the list data source type suffix and attribute.
	plural string
	// label is used in names and error messages.
	label string
	path  string
	// errLabel is the label in the data source error messages.
	errLabel      string
	newResource   func() resource.Resource
	newDataSource func() datasource.DataSource
	// storagePath is the path attribute, which storage paths require and the
	// other kinds do not have.
	storagePath string
}

var (
	testAccCorrespondent = testAccKind{
		resourceType: "paperless_correspondent", plural: "correspondents", label: "corr", path: api.CorrespondentsPath,
		errLabel: "correspondent", newResource: NewCorrespondentResource, newDataSource: NewCorrespondentDataSource,
	}
	testAccDocumentType = testAccKind{
		resourceType: "paperless_document_type", plural: "document_types", label: "dtype", path: api.DocumentTypesPath,
		errLabel: "document type", newResource: NewDocumentTypeResource, newDataSource: NewDocumentTypeDataSource,
	}
)

func (k testAccKind) addr() string { return k.resourceType + ".test" }

func (k testAccKind) config(body string) string {
	return testAccProviderConfig + fmt.Sprintf("\nresource %q \"test\" {\n%s\n%s\n}\n", k.resourceType, body, k.requiredConfig())
}

// requiredConfig returns the required attributes besides name.
func (k testAccKind) requiredConfig() string {
	if k.storagePath == "" {
		return ""
	}
	return fmt.Sprintf("path = %q", k.storagePath)
}

// create creates an object through the API, outside of Terraform, and
// deletes it after the test unless Terraform did already.
func (k testAccKind) create(t *testing.T, c *api.Client, body map[string]any) int64 {
	t.Helper()
	if k.storagePath != "" {
		body["path"] = k.storagePath
	}
	var o api.MatchingObject
	if err := c.Post(t.Context(), k.path, body, &o); err != nil {
		t.Fatalf("creating %s: %s", k.errLabel, err)
	}
	t.Cleanup(func() {
		_ = c.Delete(context.WithoutCancel(t.Context()), objectPath(k.path, o.ID))
	})
	return o.ID
}

// checkAPI reads the object at addr from the API and runs check on it, to
// verify what the server stores rather than what the state says.
func (k testAccKind) checkAPI(t *testing.T, addr string, check func(api.MatchingObject) error) tfresource.TestCheckFunc {
	return func(s *terraform.State) error {
		id, err := testAccTagStateID(s, addr)
		if err != nil {
			return err
		}
		o, err := getMatchingObject(t.Context(), testAccClient(t), k.path, id)
		if err != nil {
			return err
		}
		return check(*o)
	}
}

// setPermissions replaces permissions of an object through the API, outside
// of Terraform.
func (k testAccKind) setPermissions(t *testing.T, id *int64, setPermissions map[string]any) func() {
	return func() {
		body := map[string]any{"set_permissions": setPermissions}
		if err := testAccClient(t).Patch(t.Context(), objectPath(k.path, *id), body, nil); err != nil {
			t.Fatalf("setting permissions outside of Terraform: %s", err)
		}
	}
}

// testAccObjectPerms describes the owner and permissions as the API returns
// them (view includes change).
type testAccObjectPerms struct {
	owner                     int64
	viewUsers, viewGroups     []int64
	changeUsers, changeGroups []int64
}

func (want testAccObjectPerms) check(o api.MatchingObject) error {
	if o.Owner == nil || *o.Owner != want.owner {
		return fmt.Errorf("owner = %v, want %d", o.Owner, want.owner)
	}
	if o.Permissions == nil {
		return fmt.Errorf("no permissions in API response")
	}
	p := o.Permissions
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

func testAccMatchingSchemas(t *testing.T, k testAccKind) {
	var rresp resource.SchemaResponse
	k.newResource().Schema(t.Context(), resource.SchemaRequest{}, &rresp)
	if rresp.Diagnostics.HasError() {
		t.Fatal(rresp.Diagnostics)
	}
	if diags := rresp.Schema.ValidateImplementation(t.Context()); diags.HasError() {
		t.Fatal(diags)
	}
	var dresp datasource.SchemaResponse
	k.newDataSource().Schema(t.Context(), datasource.SchemaRequest{}, &dresp)
	if dresp.Diagnostics.HasError() {
		t.Fatal(dresp.Diagnostics)
	}
	if diags := dresp.Schema.ValidateImplementation(t.Context()); diags.HasError() {
		t.Fatal(diags)
	}
	// The data source returns every attribute of the resource.
	for name, a := range rresp.Schema.Attributes {
		if _, ok := dresp.Schema.Attributes[name]; !ok {
			t.Errorf("data source lacks resource attribute %q", name)
		}
		if a.GetMarkdownDescription() == "" {
			t.Errorf("resource attribute %q has no description", name)
		}
	}
	if a := dresp.Schema.Attributes["owner"]; !a.IsOptional() || !a.IsComputed() {
		t.Error("data source owner must be optional and computed")
	}
	// Nothing that changes all the time is exposed.
	for _, name := range []string{"document_count", "last_correspondence", "slug", "user_can_change"} {
		if _, ok := rresp.Schema.Attributes[name]; ok {
			t.Errorf("resource exposes %q", name)
		}
	}
}

func testAccMatchingBasic(t *testing.T, k testAccKind) {
	c := testAccClient(t)
	admin := testAccTagCallerID(t, c)
	name := testAccName(t, k.label)
	addr := k.addr()
	idSame := statecheck.CompareValue(compare.ValuesSame())
	str := func(attr, v string) statecheck.StateCheck {
		return statecheck.ExpectKnownValue(addr, tfjsonpath.New(attr), knownvalue.StringExact(v))
	}

	tfresource.ParallelTest(t, tfresource.TestCase{
		PreCheck:                 func() { testAccPreCheck(t) },
		ProtoV6ProviderFactories: testAccProtoV6ProviderFactories,
		CheckDestroy:             testAccCheckDestroyed(t, k.resourceType, k.path),
		Steps: []tfresource.TestStep{
			{
				// Minimal configuration: owner defaults to the calling user,
				// no permissions, matching "none".
				Config: k.config(fmt.Sprintf(`name = %q`, name)),
				ConfigStateChecks: []statecheck.StateCheck{
					idSame.AddStateValue(addr, tfjsonpath.New("id")),
					str("name", name),
					str("match", ""),
					str("matching_algorithm", "none"),
					statecheck.ExpectKnownValue(addr, tfjsonpath.New("is_insensitive"), knownvalue.Bool(true)),
					statecheck.ExpectKnownValue(addr, tfjsonpath.New("owner"), knownvalue.Int64Exact(admin)),
					statecheck.ExpectKnownValue(addr, tfjsonpath.New("view_users"), testAccTagIDSet()),
					statecheck.ExpectKnownValue(addr, tfjsonpath.New("view_groups"), testAccTagIDSet()),
					statecheck.ExpectKnownValue(addr, tfjsonpath.New("change_users"), testAccTagIDSet()),
					statecheck.ExpectKnownValue(addr, tfjsonpath.New("change_groups"), testAccTagIDSet()),
				},
				Check: k.checkAPI(t, addr, func(o api.MatchingObject) error {
					if o.MatchingAlgorithm != 0 {
						return fmt.Errorf("API matching_algorithm = %d, want 0 (none) instead of the API default", o.MatchingAlgorithm)
					}
					return testAccObjectPerms{owner: admin}.check(o)
				}),
			},
			{
				// Every attribute updated in place.
				Config: k.config(fmt.Sprintf(`
  name               = "%s-renamed"
  match              = "invoice receipt"
  matching_algorithm = "any"
  is_insensitive     = false
`, name)),
				ConfigPlanChecks: tfresource.ConfigPlanChecks{
					PreApply: []plancheck.PlanCheck{plancheck.ExpectResourceAction(addr, plancheck.ResourceActionUpdate)},
				},
				ConfigStateChecks: []statecheck.StateCheck{
					idSame.AddStateValue(addr, tfjsonpath.New("id")),
					str("name", name+"-renamed"),
					str("match", "invoice receipt"),
					str("matching_algorithm", "any"),
					statecheck.ExpectKnownValue(addr, tfjsonpath.New("is_insensitive"), knownvalue.Bool(false)),
					statecheck.ExpectKnownValue(addr, tfjsonpath.New("owner"), knownvalue.Int64Exact(admin)),
				},
				Check: k.checkAPI(t, addr, func(o api.MatchingObject) error {
					if o.Name != name+"-renamed" || o.Match != "invoice receipt" || o.MatchingAlgorithm != 1 || o.IsInsensitive {
						return fmt.Errorf("API object not updated: %+v", o)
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
				// Back to the minimal configuration: the defaults apply again.
				Config: k.config(fmt.Sprintf(`name = %q`, name)),
				ConfigPlanChecks: tfresource.ConfigPlanChecks{
					PreApply: []plancheck.PlanCheck{plancheck.ExpectResourceAction(addr, plancheck.ResourceActionUpdate)},
				},
				ConfigStateChecks: []statecheck.StateCheck{
					idSame.AddStateValue(addr, tfjsonpath.New("id")),
					str("name", name),
					str("match", ""),
					str("matching_algorithm", "none"),
					statecheck.ExpectKnownValue(addr, tfjsonpath.New("is_insensitive"), knownvalue.Bool(true)),
				},
			},
			{
				// Every matching algorithm round-trips without a diff.
				Config: k.config(fmt.Sprintf(`
  name               = %q
  match              = "^Invoice [0-9]+$"
  matching_algorithm = "regex"
`, name)),
				ConfigStateChecks: []statecheck.StateCheck{str("matching_algorithm", "regex")},
			},
			{
				Config: k.config(fmt.Sprintf(`
  name               = %q
  matching_algorithm = "auto"
`, name)),
				ConfigStateChecks: []statecheck.StateCheck{str("matching_algorithm", "auto"), str("match", "")},
			},
		},
	})
}

// testAccMatchingOwnerAndPermissions covers an object owned by a daily user
// and shared with a family group, then view-only and change grants,
// overlapping grants, owner changes and drift.
func testAccMatchingOwnerAndPermissions(t *testing.T, k testAccKind) {
	c := testAccClient(t)
	daily := testAccTagCreateUser(t, c)
	other := testAccTagCreateUser(t, c)
	extra := testAccTagCreateUser(t, c)
	family := testAccTagCreateGroup(t, c)
	friends := testAccTagCreateGroup(t, c)
	name := testAccName(t, k.label)
	addr := k.addr()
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
	sharedAPI := testAccObjectPerms{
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
	changeOnlyConfig := k.config(fmt.Sprintf(`
  name          = %q
  owner         = %d
  change_users  = [%d]
  change_groups = [%d]
`, name, daily, other, family))
	changeOnlyAPI := testAccObjectPerms{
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
		CheckDestroy:             testAccCheckDestroyed(t, k.resourceType, k.path),
		Steps: []tfresource.TestStep{
			{
				// 1: owned by the daily user, changeable by the family.
				Config: k.config(fmt.Sprintf(`
  name          = %q
  owner         = %d
  change_groups = [%d]
`, name, daily, family)),
				ConfigStateChecks: withOwner(daily,
					statecheck.ExpectKnownValue(addr, tfjsonpath.New("view_users"), testAccTagIDSet()),
					statecheck.ExpectKnownValue(addr, tfjsonpath.New("view_groups"), testAccTagIDSet()),
					statecheck.ExpectKnownValue(addr, tfjsonpath.New("change_users"), testAccTagIDSet()),
					statecheck.ExpectKnownValue(addr, tfjsonpath.New("change_groups"), testAccTagIDSet(family)),
				),
				Check: tfresource.ComposeTestCheckFunc(
					testAccTagStoreID(addr, &id),
					k.checkAPI(t, addr, testAccObjectPerms{
						owner:        daily,
						viewGroups:   []int64{family}, // change implies view
						changeGroups: []int64{family},
					}.check),
				),
			},
			{
				// 2: view-only grants next to the change grant.
				Config: k.config(fmt.Sprintf(`
  name          = %q
  owner         = %d
  view_users    = [%d]
  view_groups   = [%d]
  change_groups = [%d]
`, name, daily, other, friends, family)),
				ConfigStateChecks: withOwner(daily,
					statecheck.ExpectKnownValue(addr, tfjsonpath.New("view_users"), testAccTagIDSet(other)),
					statecheck.ExpectKnownValue(addr, tfjsonpath.New("view_groups"), testAccTagIDSet(friends)),
					statecheck.ExpectKnownValue(addr, tfjsonpath.New("change_users"), testAccTagIDSet()),
					statecheck.ExpectKnownValue(addr, tfjsonpath.New("change_groups"), testAccTagIDSet(family)),
				),
				Check: k.checkAPI(t, addr, testAccObjectPerms{
					owner:        daily,
					viewUsers:    []int64{other},
					viewGroups:   []int64{family, friends},
					changeGroups: []int64{family},
				}.check),
			},
			{
				// 3: change grants for a user, and the same user and group in
				// view_* and change_*: must apply without a perpetual diff.
				Config: k.config(fmt.Sprintf(`
  name  = %q
  owner = %d
%s`, name, daily, sharedPerms)),
				ConfigStateChecks: withOwner(daily, sharedState...),
				Check:             k.checkAPI(t, addr, sharedAPI.check),
			},
			{
				// 4: owner changed to another user, permissions unchanged.
				Config: k.config(fmt.Sprintf(`
  name  = %q
  owner = %d
%s`, name, other, sharedPerms)),
				ConfigPlanChecks: tfresource.ConfigPlanChecks{
					PreApply: []plancheck.PlanCheck{plancheck.ExpectResourceAction(addr, plancheck.ResourceActionUpdate)},
				},
				ConfigStateChecks: withOwner(other, sharedState...),
				Check: k.checkAPI(t, addr, testAccObjectPerms{
					owner:        other,
					viewUsers:    sharedAPI.viewUsers,
					viewGroups:   sharedAPI.viewGroups,
					changeUsers:  sharedAPI.changeUsers,
					changeGroups: sharedAPI.changeGroups,
				}.check),
			},
			{
				// 5: and back.
				Config: k.config(fmt.Sprintf(`
  name  = %q
  owner = %d
%s`, name, daily, sharedPerms)),
				ConfigStateChecks: withOwner(daily, sharedState...),
				Check:             k.checkAPI(t, addr, sharedAPI.check),
			},
			{
				// 6: owner removed from the configuration: the owner stays.
				Config: k.config(fmt.Sprintf(`
  name = %q
%s`, name, sharedPerms)),
				ConfigPlanChecks: tfresource.ConfigPlanChecks{
					PreApply: []plancheck.PlanCheck{plancheck.ExpectEmptyPlan()},
				},
				ConfigStateChecks: withOwner(daily, sharedState...),
				Check:             k.checkAPI(t, addr, sharedAPI.check),
			},
			{
				// 7: grants added outside of Terraform show up as drift and
				// are removed.
				PreConfig: k.setPermissions(t, &id, map[string]any{
					"view":   map[string]any{"users": []int64{other, extra}, "groups": []int64{family, friends}},
					"change": map[string]any{"users": []int64{other}, "groups": []int64{family, friends}},
				}),
				Config: k.config(fmt.Sprintf(`
  name = %q
%s`, name, sharedPerms)),
				ConfigPlanChecks: tfresource.ConfigPlanChecks{
					PreApply: []plancheck.PlanCheck{
						plancheck.ExpectResourceAction(addr, plancheck.ResourceActionUpdate),
						plancheck.ExpectKnownValue(addr, tfjsonpath.New("view_users"), testAccTagIDSet(other)),
						plancheck.ExpectKnownValue(addr, tfjsonpath.New("change_groups"), testAccTagIDSet(family)),
					},
				},
				ConfigStateChecks: withOwner(daily, sharedState...),
				Check:             k.checkAPI(t, addr, sharedAPI.check),
			},
			{
				// 8: change grants only, as in the target configuration.
				Config:            changeOnlyConfig,
				ConfigStateChecks: withOwner(daily, changeOnlyState...),
				Check:             k.checkAPI(t, addr, changeOnlyAPI.check),
			},
			{
				// 9: change grants left without their view grant (possible
				// with a set_permissions that only replaces "view") hide the
				// object from those users and groups entirely: drift,
				// repaired on apply.
				PreConfig: k.setPermissions(t, &id, map[string]any{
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
				Check:             k.checkAPI(t, addr, changeOnlyAPI.check),
			},
			{
				// 10: all grants removed.
				Config: k.config(fmt.Sprintf(`
  name  = %q
  owner = %d
`, name, daily)),
				ConfigStateChecks: withOwner(daily,
					statecheck.ExpectKnownValue(addr, tfjsonpath.New("view_users"), testAccTagIDSet()),
					statecheck.ExpectKnownValue(addr, tfjsonpath.New("view_groups"), testAccTagIDSet()),
					statecheck.ExpectKnownValue(addr, tfjsonpath.New("change_users"), testAccTagIDSet()),
					statecheck.ExpectKnownValue(addr, tfjsonpath.New("change_groups"), testAccTagIDSet()),
				),
				Check: k.checkAPI(t, addr, testAccObjectPerms{owner: daily}.check),
			},
		},
	})
}

// testAccMatchingImport brings an object created outside of Terraform, with
// an owner and grants, under management with an import block, then checks
// `terraform import` against the resulting state.
func testAccMatchingImport(t *testing.T, k testAccKind) {
	c := testAccClient(t)
	daily := testAccTagCreateUser(t, c)
	other := testAccTagCreateUser(t, c)
	family := testAccTagCreateGroup(t, c)
	name := testAccName(t, k.label)
	id := k.create(t, c, map[string]any{
		"name":               name,
		"match":              "Invoice",
		"matching_algorithm": 3,
		"is_insensitive":     false,
		"owner":              daily,
		"set_permissions": map[string]any{
			"view":   map[string]any{"users": []int64{other}, "groups": []int64{}},
			"change": map[string]any{"users": []int64{}, "groups": []int64{family}},
		},
	})
	addr := k.addr()

	resourceConfig := k.config(fmt.Sprintf(`
  name               = %q
  match              = "Invoice"
  matching_algorithm = "exact"
  is_insensitive     = false
  owner              = %d
  view_users         = [%d]
  change_groups      = [%d]
`, name, daily, other, family))

	tfresource.ParallelTest(t, tfresource.TestCase{
		PreCheck:                 func() { testAccPreCheck(t) },
		ProtoV6ProviderFactories: testAccProtoV6ProviderFactories,
		CheckDestroy:             testAccCheckDestroyed(t, k.resourceType, k.path),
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
					statecheck.ExpectKnownValue(addr, tfjsonpath.New("owner"), knownvalue.Int64Exact(daily)),
					statecheck.ExpectKnownValue(addr, tfjsonpath.New("view_users"), testAccTagIDSet(other)),
					statecheck.ExpectKnownValue(addr, tfjsonpath.New("view_groups"), testAccTagIDSet()),
					statecheck.ExpectKnownValue(addr, tfjsonpath.New("change_users"), testAccTagIDSet()),
					statecheck.ExpectKnownValue(addr, tfjsonpath.New("change_groups"), testAccTagIDSet(family)),
				},
			},
			{
				// The import block can go once the object is in the state.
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

// testAccMatchingDisappears deletes the object outside of Terraform: it is
// removed from the state and created again.
func testAccMatchingDisappears(t *testing.T, k testAccKind) {
	name := testAccName(t, k.label)
	addr := k.addr()
	var id int64
	idDiffers := statecheck.CompareValue(compare.ValuesDiffer())
	config := k.config(fmt.Sprintf(`name = %q`, name))

	tfresource.ParallelTest(t, tfresource.TestCase{
		PreCheck:                 func() { testAccPreCheck(t) },
		ProtoV6ProviderFactories: testAccProtoV6ProviderFactories,
		CheckDestroy:             testAccCheckDestroyed(t, k.resourceType, k.path),
		Steps: []tfresource.TestStep{
			{
				Config:            config,
				ConfigStateChecks: []statecheck.StateCheck{idDiffers.AddStateValue(addr, tfjsonpath.New("id"))},
				Check:             testAccTagStoreID(addr, &id),
			},
			{
				PreConfig: func() {
					if err := testAccClient(t).Delete(t.Context(), objectPath(k.path, id)); err != nil {
						t.Fatalf("deleting %s outside of Terraform: %s", k.errLabel, err)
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

// testAccMatchingDuplicate checks that a name already used by the same
// owner is rejected, and that the same name is fine for another owner.
func testAccMatchingDuplicate(t *testing.T, k testAccKind) {
	c := testAccClient(t)
	daily := testAccTagCreateUser(t, c)
	name := testAccName(t, k.label)
	k.create(t, c, map[string]any{"name": name})

	tfresource.ParallelTest(t, tfresource.TestCase{
		PreCheck:                 func() { testAccPreCheck(t) },
		ProtoV6ProviderFactories: testAccProtoV6ProviderFactories,
		CheckDestroy:             testAccCheckDestroyed(t, k.resourceType, k.path),
		Steps: []tfresource.TestStep{
			{
				Config:      k.config(fmt.Sprintf(`name = %q`, name)),
				ExpectError: testAccTagErrorRegexp("Error creating " + k.errLabel),
			},
			{
				Config: k.config(fmt.Sprintf("name = %q\nowner = %d", name, daily)),
				ConfigStateChecks: []statecheck.StateCheck{
					statecheck.ExpectKnownValue(k.addr(), tfjsonpath.New("owner"), knownvalue.Int64Exact(daily)),
				},
			},
		},
	})
}

// testAccMatchingDataSourceBasic looks up a managed object by name and
// compares all attributes. A second object whose name differs only in case
// and has the same owner must not match.
func testAccMatchingDataSourceBasic(t *testing.T, k testAccKind) {
	c := testAccClient(t)
	daily := testAccTagCreateUser(t, c)
	other := testAccTagCreateUser(t, c)
	family := testAccTagCreateGroup(t, c)
	name := testAccName(t, k.label)
	res := k.addr()
	ds := "data." + k.resourceType + ".test"

	config := testAccProviderConfig + fmt.Sprintf(`
resource %[6]q "test" {
  name               = %[1]q
  match              = "electricity bill"
  matching_algorithm = "all"
  is_insensitive     = false
  owner              = %[2]d
  view_users         = [%[3]d]
  change_groups      = [%[4]d]
  %[7]s
}

resource %[6]q "upper" {
  name  = %[5]q
  owner = %[2]d
  %[7]s
}

data %[6]q "test" {
  name       = %[6]s.test.name
  depends_on = [%[6]s.test, %[6]s.upper]
}
`, name, daily, other, family, strings.ToUpper(name), k.resourceType, k.requiredConfig())

	same := func(attr string) statecheck.StateCheck {
		return statecheck.CompareValuePairs(ds, tfjsonpath.New(attr), res, tfjsonpath.New(attr), compare.ValuesSame())
	}

	tfresource.ParallelTest(t, tfresource.TestCase{
		PreCheck:                 func() { testAccPreCheck(t) },
		ProtoV6ProviderFactories: testAccProtoV6ProviderFactories,
		CheckDestroy:             testAccCheckDestroyed(t, k.resourceType, k.path),
		Steps: []tfresource.TestStep{
			{
				Config: config,
				ConfigStateChecks: []statecheck.StateCheck{
					same("id"), same("name"), same("match"), same("matching_algorithm"), same("is_insensitive"),
					same("owner"), same("view_users"), same("view_groups"), same("change_users"), same("change_groups"),
					statecheck.ExpectKnownValue(ds, tfjsonpath.New("matching_algorithm"), knownvalue.StringExact("all")),
					statecheck.ExpectKnownValue(ds, tfjsonpath.New("is_insensitive"), knownvalue.Bool(false)),
					statecheck.ExpectKnownValue(ds, tfjsonpath.New("owner"), knownvalue.Int64Exact(daily)),
					statecheck.ExpectKnownValue(ds, tfjsonpath.New("view_users"), testAccTagIDSet(other)),
					statecheck.ExpectKnownValue(ds, tfjsonpath.New("view_groups"), testAccTagIDSet()),
					statecheck.ExpectKnownValue(ds, tfjsonpath.New("change_groups"), testAccTagIDSet(family)),
				},
			},
		},
	})
}

// testAccMatchingDataSourceOwner looks up objects with the same name owned
// by different users, created outside of Terraform.
func testAccMatchingDataSourceOwner(t *testing.T, k testAccKind) {
	c := testAccClient(t)
	admin := testAccTagCallerID(t, c)
	daily := testAccTagCreateUser(t, c)
	other := testAccTagCreateUser(t, c)
	name := testAccName(t, k.label)
	adminObj := k.create(t, c, map[string]any{"name": name})
	dailyObj := k.create(t, c, map[string]any{"name": name, "owner": daily})
	ds := "data." + k.resourceType + ".test"

	config := func(args string) string {
		return testAccProviderConfig + fmt.Sprintf("\ndata %q \"test\" {\n%s\n}\n", k.resourceType, args)
	}

	tfresource.ParallelTest(t, tfresource.TestCase{
		PreCheck:                 func() { testAccPreCheck(t) },
		ProtoV6ProviderFactories: testAccProtoV6ProviderFactories,
		Steps: []tfresource.TestStep{
			{
				Config:      config(fmt.Sprintf(`name = %q`, name)),
				ExpectError: testAccTagErrorRegexp(fmt.Sprintf(`More than one %s named %q found`, k.errLabel, name), "Set owner"),
			},
			{
				Config: config(fmt.Sprintf("name = %q\nowner = %d", name, daily)),
				ConfigStateChecks: []statecheck.StateCheck{
					statecheck.ExpectKnownValue(ds, tfjsonpath.New("id"), knownvalue.Int64Exact(dailyObj)),
					statecheck.ExpectKnownValue(ds, tfjsonpath.New("owner"), knownvalue.Int64Exact(daily)),
					// The API default, as the object was not created by Terraform.
					statecheck.ExpectKnownValue(ds, tfjsonpath.New("matching_algorithm"), knownvalue.StringExact("any")),
					statecheck.ExpectKnownValue(ds, tfjsonpath.New("view_users"), testAccTagIDSet()),
					statecheck.ExpectKnownValue(ds, tfjsonpath.New("change_groups"), testAccTagIDSet()),
				},
			},
			{
				Config: config(fmt.Sprintf("name = %q\nowner = %d", name, admin)),
				ConfigStateChecks: []statecheck.StateCheck{
					statecheck.ExpectKnownValue(ds, tfjsonpath.New("id"), knownvalue.Int64Exact(adminObj)),
					statecheck.ExpectKnownValue(ds, tfjsonpath.New("owner"), knownvalue.Int64Exact(admin)),
				},
			},
			{
				Config:      config(fmt.Sprintf("name = %q\nowner = %d", name, other)),
				ExpectError: testAccTagErrorRegexp(fmt.Sprintf(`No %s named %q owned by user %d found`, k.errLabel, name, other)),
			},
			{
				Config:      config(fmt.Sprintf(`name = %q`, strings.ToUpper(name))),
				ExpectError: testAccTagErrorRegexp(fmt.Sprintf(`No %s named %q found`, k.errLabel, strings.ToUpper(name))),
			},
		},
	})
}

// testAccMatchingListDataSource lists objects created outside of Terraform,
// checks their attributes and the order (by name, then ID).
func testAccMatchingListDataSource(t *testing.T, k testAccKind) {
	c := testAccClient(t)
	group := testAccTagCreateGroup(t, c)
	prefix := testAccName(t, k.label+"-list")
	second := prefix + "-b"
	first := prefix + "-a"
	secondID := k.create(t, c, map[string]any{
		"name":               second,
		"match":              "invoice bill",
		"matching_algorithm": 1,
		"set_permissions": map[string]any{
			"view":   map[string]any{"users": []int64{}, "groups": []int64{group}},
			"change": map[string]any{"users": []int64{}, "groups": []int64{group}},
		},
	})
	firstID := k.create(t, c, map[string]any{"name": first, "matching_algorithm": 0, "is_insensitive": false})

	groupID := strconv.FormatInt(group, 10)
	dsAddr := "data.paperless_" + k.plural + ".all"
	tfresource.ParallelTest(t, tfresource.TestCase{
		PreCheck:                 func() { testAccPreCheck(t) },
		ProtoV6ProviderFactories: testAccProtoV6ProviderFactories,
		Steps: []tfresource.TestStep{{
			Config: testAccProviderConfig + fmt.Sprintf(`data "paperless_%s" "all" {}`, k.plural),
			Check: tfresource.ComposeAggregateTestCheckFunc(
				tfresource.TestCheckTypeSetElemNestedAttrs(dsAddr, k.plural+".*", map[string]string{
					"id":                 strconv.FormatInt(secondID, 10),
					"name":               second,
					"match":              "invoice bill",
					"matching_algorithm": "any",
					"is_insensitive":     "true",
					"change_groups.#":    "1",
					"change_groups.0":    groupID,
					"view_groups.#":      "0", // change implies view
				}),
				tfresource.TestCheckTypeSetElemNestedAttrs(dsAddr, k.plural+".*", map[string]string{
					"id":                 strconv.FormatInt(firstID, 10),
					"name":               first,
					"matching_algorithm": "none",
					"is_insensitive":     "false",
					"change_groups.#":    "0",
				}),
				func(s *terraform.State) error {
					attrs := s.RootModule().Resources[dsAddr].Primary.Attributes
					var names []string
					for i := 0; ; i++ {
						n, ok := attrs[fmt.Sprintf("%s.%d.name", k.plural, i)]
						if !ok {
							break
						}
						names = append(names, n)
					}
					if !slices.IsSorted(names) {
						return fmt.Errorf("%s not sorted by name: %v", k.plural, names)
					}
					ia, ib := slices.Index(names, first), slices.Index(names, second)
					if ia < 0 || ib < 0 || ia > ib {
						return fmt.Errorf("unexpected order of %q and %q in %v", first, second, names)
					}
					return nil
				},
			),
		}},
	})
}

func TestCorrespondentSchemas(t *testing.T) { testAccMatchingSchemas(t, testAccCorrespondent) }
func TestDocumentTypeSchemas(t *testing.T)  { testAccMatchingSchemas(t, testAccDocumentType) }
func TestAccCorrespondentResource_basic(t *testing.T) {
	testAccMatchingBasic(t, testAccCorrespondent)
}
func TestAccDocumentTypeResource_basic(t *testing.T) { testAccMatchingBasic(t, testAccDocumentType) }
func TestAccCorrespondentResource_ownerAndPermissions(t *testing.T) {
	testAccMatchingOwnerAndPermissions(t, testAccCorrespondent)
}
func TestAccDocumentTypeResource_ownerAndPermissions(t *testing.T) {
	testAccMatchingOwnerAndPermissions(t, testAccDocumentType)
}
func TestAccCorrespondentResource_import(t *testing.T) {
	testAccMatchingImport(t, testAccCorrespondent)
}
func TestAccDocumentTypeResource_import(t *testing.T) { testAccMatchingImport(t, testAccDocumentType) }
func TestAccCorrespondentResource_disappears(t *testing.T) {
	testAccMatchingDisappears(t, testAccCorrespondent)
}
func TestAccDocumentTypeResource_disappears(t *testing.T) {
	testAccMatchingDisappears(t, testAccDocumentType)
}
func TestAccCorrespondentResource_duplicate(t *testing.T) {
	testAccMatchingDuplicate(t, testAccCorrespondent)
}
func TestAccDocumentTypeResource_duplicate(t *testing.T) {
	testAccMatchingDuplicate(t, testAccDocumentType)
}
func TestAccCorrespondentDataSource_basic(t *testing.T) {
	testAccMatchingDataSourceBasic(t, testAccCorrespondent)
}
func TestAccDocumentTypeDataSource_basic(t *testing.T) {
	testAccMatchingDataSourceBasic(t, testAccDocumentType)
}
func TestAccCorrespondentDataSource_owner(t *testing.T) {
	testAccMatchingDataSourceOwner(t, testAccCorrespondent)
}
func TestAccDocumentTypeDataSource_owner(t *testing.T) {
	testAccMatchingDataSourceOwner(t, testAccDocumentType)
}
func TestAccCorrespondentsDataSource(t *testing.T) {
	testAccMatchingListDataSource(t, testAccCorrespondent)
}
func TestAccDocumentTypesDataSource(t *testing.T) {
	testAccMatchingListDataSource(t, testAccDocumentType)
}
