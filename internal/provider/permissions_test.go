// Copyright Timo Furrer 2026
// SPDX-License-Identifier: MPL-2.0

package provider

import (
	"context"
	"slices"
	"testing"

	"github.com/hashicorp/terraform-plugin-framework/resource/schema"
	"github.com/hashicorp/terraform-plugin-framework/tfsdk"
	"github.com/hashicorp/terraform-plugin-framework/types"
	"github.com/hashicorp/terraform-plugin-go/tftypes"
	"github.com/timofurrer/terraform-provider-paperless/internal/api"
)

func ids(v ...int64) types.Set { return int64SetValue(v) }

func TestOwnerPermissionsToAPI(t *testing.T) {
	ctx := context.Background()
	m := ownerPermissionsModel{
		Owner:        types.Int64Value(3),
		ViewUsers:    ids(5),
		ViewGroups:   ids(),
		ChangeUsers:  ids(4),
		ChangeGroups: ids(1, 2),
	}
	req, diags := m.toAPI(ctx)
	if diags.HasError() {
		t.Fatal(diags)
	}
	if req.Owner == nil || *req.Owner != 3 {
		t.Fatalf("owner = %v, want 3", req.Owner)
	}
	p := req.SetPermissions
	if !slices.Equal(p.View.Users, []int64{4, 5}) || !slices.Equal(p.View.Groups, []int64{1, 2}) {
		t.Errorf("view = %+v, want users [4 5] groups [1 2] (change implies view)", p.View)
	}
	if !slices.Equal(p.Change.Users, []int64{4}) || !slices.Equal(p.Change.Groups, []int64{1, 2}) {
		t.Errorf("change = %+v", p.Change)
	}

	// Unknown owner (not configured on create) is omitted; null sets are sent
	// as empty lists, not null.
	m = ownerPermissionsModel{Owner: types.Int64Unknown(), ViewUsers: types.SetNull(types.Int64Type)}
	req, diags = m.toAPI(ctx)
	if diags.HasError() {
		t.Fatal(diags)
	}
	if req.Owner != nil {
		t.Errorf("owner = %v, want omitted", *req.Owner)
	}
	if req.SetPermissions.View.Users == nil || req.SetPermissions.Change.Groups == nil {
		t.Errorf("permission lists must be non-nil: %+v", req.SetPermissions)
	}
}

func TestOwnerPermissionsFromAPI(t *testing.T) {
	ctx := context.Background()
	owner := int64(3)
	read := api.Ownership{
		Owner: &owner,
		Permissions: &api.Permissions{
			View:   api.PermissionSet{Users: []int64{5, 4}, Groups: []int64{1, 2}},
			Change: api.PermissionSet{Users: []int64{4}, Groups: []int64{1, 2}},
		},
	}

	t.Run("import", func(t *testing.T) {
		var m ownerPermissionsModel
		if diags := m.fromAPI(ctx, read, ownerPermissionsModel{}); diags.HasError() {
			t.Fatal(diags)
		}
		want := ownerPermissionsModel{
			Owner:        types.Int64Value(3),
			ViewUsers:    ids(5),
			ViewGroups:   ids(),
			ChangeUsers:  ids(4),
			ChangeGroups: ids(1, 2),
		}
		if !m.Owner.Equal(want.Owner) || !m.ViewUsers.Equal(want.ViewUsers) || !m.ViewGroups.Equal(want.ViewGroups) ||
			!m.ChangeUsers.Equal(want.ChangeUsers) || !m.ChangeGroups.Equal(want.ChangeGroups) {
			t.Errorf("got %+v, want %+v", m, want)
		}
	})

	t.Run("overlap in config stays stable", func(t *testing.T) {
		var m ownerPermissionsModel
		prior := ownerPermissionsModel{ViewGroups: ids(1)}
		if diags := m.fromAPI(ctx, read, prior); diags.HasError() {
			t.Fatal(diags)
		}
		if !m.ViewGroups.Equal(ids(1)) {
			t.Errorf("view_groups = %v, want [1] (listed in prior)", m.ViewGroups)
		}
	})

	t.Run("change without view is drift", func(t *testing.T) {
		// A set_permissions that only replaces "view" leaves change grants
		// without their view grant; Paperless-ngx then hides the object from
		// group 1 and user 4 entirely. They must not read back as change
		// grants, so a configuration with change_groups = [1] shows a diff.
		partial := api.Ownership{
			Owner: &owner,
			Permissions: &api.Permissions{
				View:   api.PermissionSet{Users: []int64{5}, Groups: []int64{2}},
				Change: api.PermissionSet{Users: []int64{4}, Groups: []int64{1, 2}},
			},
		}
		var m ownerPermissionsModel
		prior := ownerPermissionsModel{ChangeUsers: ids(4), ChangeGroups: ids(1, 2)}
		if diags := m.fromAPI(ctx, partial, prior); diags.HasError() {
			t.Fatal(diags)
		}
		if !m.ChangeUsers.Equal(ids()) || !m.ChangeGroups.Equal(ids(2)) {
			t.Errorf("change = users %v groups %v, want users [] groups [2]", m.ChangeUsers, m.ChangeGroups)
		}
		if !m.ViewUsers.Equal(ids(5)) || !m.ViewGroups.Equal(ids()) {
			t.Errorf("view = users %v groups %v, want users [5] groups []", m.ViewUsers, m.ViewGroups)
		}
	})

	t.Run("unowned without permissions", func(t *testing.T) {
		var m ownerPermissionsModel
		if diags := m.fromAPI(ctx, api.Ownership{}, ownerPermissionsModel{}); diags.HasError() {
			t.Fatal(diags)
		}
		if !m.Owner.IsNull() || !m.ViewUsers.Equal(ids()) || !m.ChangeGroups.Equal(ids()) {
			t.Errorf("got %+v, want null owner and empty sets", m)
		}
	})
}

// TestOwnerPermissionsEmbedded makes sure the framework reads and writes the
// embedded model with a merged schema, which every resource relies on.
func TestOwnerPermissionsEmbedded(t *testing.T) {
	ctx := context.Background()
	type model struct {
		ID types.Int64 `tfsdk:"id"`
		ownerPermissionsModel
	}
	s := schema.Schema{Attributes: mergeAttributes(
		map[string]schema.Attribute{"id": schema.Int64Attribute{Computed: true}},
		ownerPermissionsResourceAttributes("thing"),
	)}
	state := tfsdk.State{Schema: s, Raw: tftypes.NewValue(s.Type().TerraformType(ctx), nil)}

	in := model{ID: types.Int64Value(7), ownerPermissionsModel: ownerPermissionsModel{
		Owner: types.Int64Value(3), ViewUsers: ids(5), ViewGroups: ids(), ChangeUsers: ids(), ChangeGroups: ids(1),
	}}
	if diags := state.Set(ctx, &in); diags.HasError() {
		t.Fatal(diags)
	}
	var out model
	if diags := state.Get(ctx, &out); diags.HasError() {
		t.Fatal(diags)
	}
	if !out.ID.Equal(in.ID) || !out.Owner.Equal(in.Owner) || !out.ViewUsers.Equal(in.ViewUsers) || !out.ChangeGroups.Equal(in.ChangeGroups) {
		t.Errorf("round trip: got %+v, want %+v", out, in)
	}
}

func TestMergeAttributesPanicsOnDuplicate(t *testing.T) {
	defer func() {
		if recover() == nil {
			t.Error("expected a panic for a duplicate attribute")
		}
	}()
	mergeAttributes(ownerPermissionsResourceAttributes("a"), ownerPermissionsResourceAttributes("b"))
}
