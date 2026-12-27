// Copyright Timo Furrer 2026
// SPDX-License-Identifier: MPL-2.0

package provider

import (
	"context"
	"fmt"
	"maps"
	"slices"
	"testing"

	"github.com/hashicorp/terraform-plugin-framework/list"
	"github.com/hashicorp/terraform-plugin-framework/path"
	"github.com/hashicorp/terraform-plugin-framework/resource"
	tfresource "github.com/hashicorp/terraform-plugin-testing/helper/resource"
	"github.com/hashicorp/terraform-plugin-testing/knownvalue"
	"github.com/hashicorp/terraform-plugin-testing/querycheck"
	"github.com/hashicorp/terraform-plugin-testing/querycheck/queryfilter"
	"github.com/hashicorp/terraform-plugin-testing/statecheck"
	"github.com/hashicorp/terraform-plugin-testing/tfjsonpath"
	"github.com/hashicorp/terraform-plugin-testing/tfversion"
	"github.com/timofurrer/terraform-provider-paperless/internal/api"
)

// TestListResources checks that every resource that can be imported by ID has
// an identity and a list resource.
func TestListResources(t *testing.T) {
	p := &paperlessProvider{}
	var importable, listed []string
	for _, f := range p.Resources(t.Context()) {
		r := f()
		var resp resource.MetadataResponse
		r.Metadata(t.Context(), resource.MetadataRequest{ProviderTypeName: "paperless"}, &resp)
		if _, ok := r.(resource.ResourceWithIdentity); ok {
			importable = append(importable, resp.TypeName)
		} else if resp.TypeName != "paperless_config" && resp.TypeName != "paperless_ui_settings" {
			// These two exist once per instance or user.
			t.Errorf("%s has no identity, see identifiedByID", resp.TypeName)
		}
	}
	for _, f := range p.ListResources(t.Context()) {
		l := f()
		var resp resource.MetadataResponse
		l.Metadata(t.Context(), resource.MetadataRequest{ProviderTypeName: "paperless"}, &resp)
		listed = append(listed, resp.TypeName)
		var sresp list.ListResourceSchemaResponse
		l.ListResourceConfigSchema(t.Context(), list.ListResourceSchemaRequest{}, &sresp)
		if diags := sresp.Schema.ValidateImplementation(t.Context()); diags.HasError() {
			t.Errorf("%s: %v", resp.TypeName, diags)
		}
	}
	slices.Sort(importable)
	slices.Sort(listed)
	if !slices.Equal(importable, listed) {
		t.Errorf("resources with identity %v, list resources %v", importable, listed)
	}
}

// testAccListCase is a resource to create, import by identity and find.
type testAccListCase struct {
	collection string
	// nameAttr is the attribute with the display name, "name" if empty.
	nameAttr string
	// config is the rest of the resource.
	config string
	// found are attributes, besides the name, of the object in the results.
	found map[string]knownvalue.Check
}

// TestAccListResources creates an object of every type, imports it by identity
// and finds it with `terraform query`.
func TestAccListResources(t *testing.T) {
	c := testAccClient(t)
	account := testAccMailRuleAccount(t, c)

	for typeName, tc := range map[string]testAccListCase{
		"paperless_correspondent": {
			collection: api.CorrespondentsPath,
			found:      map[string]knownvalue.Check{"matching_algorithm": knownvalue.StringExact("none")},
		},
		"paperless_custom_field": {
			collection: api.CustomFieldsPath,
			config:     `data_type = "date"`,
			found:      map[string]knownvalue.Check{"data_type": knownvalue.StringExact("date")},
		},
		"paperless_document_type": {
			collection: api.DocumentTypesPath,
			found:      map[string]knownvalue.Check{"change_groups": knownvalue.SetSizeExact(0)},
		},
		"paperless_group": {
			collection: api.GroupsPath,
			config:     `permissions = ["view_tag"]`,
			found:      map[string]knownvalue.Check{"permissions": knownvalue.SetExact([]knownvalue.Check{knownvalue.StringExact("view_tag")})},
		},
		"paperless_mail_account": {
			collection: api.MailAccountsPath,
			config: `
  imap_server = "imap.example.com"
  imap_port   = 993
  username    = "scans@example.com"
  password_wo = "secret"`,
			found: map[string]knownvalue.Check{"imap_server": knownvalue.StringExact("imap.example.com"), "password_wo": knownvalue.Null()},
		},
		"paperless_mail_rule": {
			collection: api.MailRulesPath,
			config:     fmt.Sprintf(`account = %d`, account),
			found:      map[string]knownvalue.Check{"account": knownvalue.Int64Exact(account)},
		},
		"paperless_ocr_template": {
			collection: api.OcrTemplatesPath,
			config: `
  source_width  = 1000
  source_height = 1400
  zones         = [{ name = "Title", target = "title", x = 0, y = 0, width = 500, height = 100 }]`,
			found: map[string]knownvalue.Check{"zones": knownvalue.ListSizeExact(1)},
		},
		"paperless_saved_view": {
			collection: api.SavedViewsPath,
			config: `
  filter_rule {
    rule_type = "title"
    value     = "invoice"
  }`,
			found: map[string]knownvalue.Check{"filter_rule": knownvalue.ListSizeExact(1)},
		},
		"paperless_storage_path": {
			collection: api.StoragePathsPath,
			config:     `path = "{{ title }}"`,
			found:      map[string]knownvalue.Check{"path": knownvalue.StringExact("{{ title }}")},
		},
		"paperless_tag": {
			collection: api.TagsPath,
			config:     `color = "#112233"`,
			found:      map[string]knownvalue.Check{"color": knownvalue.StringExact("#112233")},
		},
		"paperless_user": {
			collection: api.UsersPath,
			nameAttr:   "username",
			found:      map[string]knownvalue.Check{"is_superuser": knownvalue.Bool(false)},
		},
		"paperless_workflow": {
			collection: api.WorkflowsPath,
			config: `
  trigger {
    type = "manual"
  }
  action {
    type = "move_to_trash"
  }`,
			found: map[string]knownvalue.Check{"trigger": knownvalue.ListSizeExact(1), "action": knownvalue.ListSizeExact(1)},
		},
	} {
		t.Run(typeName, func(t *testing.T) {
			name := testAccName(t, "list")
			nameAttr := tc.nameAttr
			if nameAttr == "" {
				nameAttr = "name"
			}
			addr := typeName + ".test"
			config := testAccProviderConfig + fmt.Sprintf("\nresource %q \"test\" {\n  %s = %q\n%s\n}\n", typeName, nameAttr, name, tc.config)

			byName := queryfilter.ByDisplayName(knownvalue.StringExact(name))
			values := []querycheck.KnownValueCheck{
				{Path: tfjsonpath.New(nameAttr), KnownValue: knownvalue.StringExact(name)},
				{Path: tfjsonpath.New("id"), KnownValue: knownvalue.NotNull()},
			}
			for _, attr := range slices.Sorted(maps.Keys(tc.found)) {
				values = append(values, querycheck.KnownValueCheck{Path: tfjsonpath.New(attr), KnownValue: tc.found[attr]})
			}

			tfresource.ParallelTest(t, tfresource.TestCase{
				PreCheck: func() { testAccPreCheck(t) },
				// Before 1.14, Terraform has no `terraform query`. OpenTofu
				// does not have it at all.
				TerraformVersionChecks:   []tfversion.TerraformVersionCheck{tfversion.SkipBelow(tfversion.Version1_14_0)},
				ProtoV6ProviderFactories: testAccProtoV6ProviderFactories,
				CheckDestroy:             testAccCheckDestroyed(t, typeName, tc.collection),
				Steps: []tfresource.TestStep{
					{
						Config: config,
						ConfigStateChecks: []statecheck.StateCheck{
							statecheck.ExpectIdentityValueMatchesState(addr, tfjsonpath.New("id")),
						},
					},
					{
						ResourceName:    addr,
						ImportState:     true,
						ImportStateKind: tfresource.ImportBlockWithResourceIdentity,
					},
					{
						Query: true,
						// The provider block of the first step still applies.
						Config: fmt.Sprintf(`
list %q "all" {
  provider         = paperless
  include_resource = true
  limit            = 10000
}
`, typeName),
						QueryResultChecks: []querycheck.QueryResultCheck{
							querycheck.ExpectResourceKnownValues(typeName+".all", byName, values),
						},
					},
				},
			})
		})
	}
}

// TestObjectListResource checks order, limit and the names of the results.
func TestObjectListResource(t *testing.T) {
	r := &groupResource{}
	var schema resource.SchemaResponse
	r.Schema(t.Context(), resource.SchemaRequest{}, &schema)
	var identity resource.IdentitySchemaResponse
	r.IdentitySchema(t.Context(), resource.IdentitySchemaRequest{}, &identity)

	l := &objectListResource[api.Group]{
		list: func(context.Context, *api.Client) ([]api.Group, error) {
			return []api.Group{{ID: 3, Name: "b"}, {ID: 2, Name: "a"}, {ID: 1, Name: "b"}}, nil
		},
		describe: func(g api.Group) (int64, string) { return g.ID, g.Name },
	}
	for _, tc := range []struct {
		limit int64
		want  []string
	}{
		{0, []string{"2 a", "1 b", "3 b"}},
		{2, []string{"2 a", "1 b"}},
		{5, []string{"2 a", "1 b", "3 b"}},
	} {
		var stream list.ListResultsStream
		l.List(t.Context(), list.ListRequest{
			Limit: tc.limit, ResourceSchema: schema.Schema, ResourceIdentitySchema: identity.IdentitySchema,
		}, &stream)
		var got []string
		for result := range stream.Results {
			var id int64
			result.Diagnostics.Append(result.Identity.GetAttribute(t.Context(), path.Root("id"), &id)...)
			if result.Diagnostics.HasError() {
				t.Fatal(result.Diagnostics)
			}
			got = append(got, fmt.Sprintf("%d %s", id, result.DisplayName))
		}
		if !slices.Equal(got, tc.want) {
			t.Errorf("limit %d: got %v, want %v", tc.limit, got, tc.want)
		}
	}
}
