// Copyright Timo Furrer 2026
// SPDX-License-Identifier: MPL-2.0

package provider

import (
	"context"
	"fmt"
	"slices"

	"github.com/hashicorp/terraform-plugin-framework-validators/int64validator"
	"github.com/hashicorp/terraform-plugin-framework-validators/setvalidator"
	"github.com/hashicorp/terraform-plugin-framework/attr"
	dsschema "github.com/hashicorp/terraform-plugin-framework/datasource/schema"
	"github.com/hashicorp/terraform-plugin-framework/diag"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/int64planmodifier"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/planmodifier"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/setdefault"
	"github.com/hashicorp/terraform-plugin-framework/schema/validator"
	"github.com/hashicorp/terraform-plugin-framework/types"
	"github.com/timofurrer/terraform-provider-paperless/internal/api"
)

// ownerPermissionsModel holds the owner and object permissions shared by all
// objects that have them (tags, correspondents, document types, saved views,
// ...). Embed it in the resource or data source model:
//
//	type tagResourceModel struct {
//		ID   types.Int64  `tfsdk:"id"`
//		Name types.String `tfsdk:"name"`
//		ownerPermissionsModel
//	}
//
// and merge ownerPermissionsResourceAttributes / ownerPermissionsDataSourceAttributes
// into the schema.
//
// Paperless-ngx treats change permission as implying view permission: an
// object read back with ?full_perms=true lists every user and group with
// change permission under view as well. In Terraform, view_users and
// view_groups hold the view-only grants; toAPI sends view ∪ change and fromAPI
// removes the change grants from view again (see fromAPI for the details).
type ownerPermissionsModel struct {
	Owner        types.Int64 `tfsdk:"owner"`
	ViewUsers    types.Set   `tfsdk:"view_users"`
	ViewGroups   types.Set   `tfsdk:"view_groups"`
	ChangeUsers  types.Set   `tfsdk:"change_users"`
	ChangeGroups types.Set   `tfsdk:"change_groups"`
}

func emptyInt64Set() types.Set {
	return types.SetValueMust(types.Int64Type, []attr.Value{})
}

func idSetValidators() []validator.Set {
	return []validator.Set{setvalidator.ValueInt64sAre(int64validator.AtLeast(1))}
}

// ownerPermissionsResourceAttributes returns the owner and permission
// attributes for the resource schema of an object, e.g. objectName "tag".
func ownerPermissionsResourceAttributes(objectName string) map[string]schema.Attribute {
	return map[string]schema.Attribute{
		"owner": schema.Int64Attribute{
			MarkdownDescription: fmt.Sprintf("ID of the user who owns the %[1]s. Defaults to the user the provider authenticates as. "+
				"Removing the attribute keeps the current owner. Owners and superusers can always view and change the %[1]s.", objectName),
			Optional:      true,
			Computed:      true,
			Validators:    []validator.Int64{int64validator.AtLeast(1)},
			PlanModifiers: []planmodifier.Int64{int64planmodifier.UseStateForUnknown()},
		},
		"view_users": schema.SetAttribute{
			MarkdownDescription: fmt.Sprintf("IDs of users who may view the %s. Users in `change_users` may view it as well and need not be listed here. "+
				"Defaults to none.", objectName),
			ElementType: types.Int64Type,
			Optional:    true,
			Computed:    true,
			Default:     setdefault.StaticValue(emptyInt64Set()),
			Validators:  idSetValidators(),
		},
		"view_groups": schema.SetAttribute{
			MarkdownDescription: fmt.Sprintf("IDs of groups whose members may view the %s. Groups in `change_groups` may view it as well and need not be listed here. "+
				"Defaults to none.", objectName),
			ElementType: types.Int64Type,
			Optional:    true,
			Computed:    true,
			Default:     setdefault.StaticValue(emptyInt64Set()),
			Validators:  idSetValidators(),
		},
		"change_users": schema.SetAttribute{
			MarkdownDescription: fmt.Sprintf("IDs of users who may view and change the %s. Defaults to none.", objectName),
			ElementType:         types.Int64Type,
			Optional:            true,
			Computed:            true,
			Default:             setdefault.StaticValue(emptyInt64Set()),
			Validators:          idSetValidators(),
		},
		"change_groups": schema.SetAttribute{
			MarkdownDescription: fmt.Sprintf("IDs of groups whose members may view and change the %s. Defaults to none.", objectName),
			ElementType:         types.Int64Type,
			Optional:            true,
			Computed:            true,
			Default:             setdefault.StaticValue(emptyInt64Set()),
			Validators:          idSetValidators(),
		},
	}
}

// ownerPermissionsDataSourceAttributes returns the computed owner and
// permission attributes for the data source schema of an object.
func ownerPermissionsDataSourceAttributes(objectName string) map[string]dsschema.Attribute {
	return map[string]dsschema.Attribute{
		"owner": dsschema.Int64Attribute{
			MarkdownDescription: fmt.Sprintf("ID of the user who owns the %s, null if it has no owner.", objectName),
			Computed:            true,
		},
		"view_users": dsschema.SetAttribute{
			MarkdownDescription: fmt.Sprintf("IDs of users who may only view the %s (users who may change it are in `change_users`).", objectName),
			ElementType:         types.Int64Type,
			Computed:            true,
		},
		"view_groups": dsschema.SetAttribute{
			MarkdownDescription: fmt.Sprintf("IDs of groups whose members may only view the %s (groups who may change it are in `change_groups`).", objectName),
			ElementType:         types.Int64Type,
			Computed:            true,
		},
		"change_users": dsschema.SetAttribute{
			MarkdownDescription: fmt.Sprintf("IDs of users who may view and change the %s.", objectName),
			ElementType:         types.Int64Type,
			Computed:            true,
		},
		"change_groups": dsschema.SetAttribute{
			MarkdownDescription: fmt.Sprintf("IDs of groups whose members may view and change the %s.", objectName),
			ElementType:         types.Int64Type,
			Computed:            true,
		},
	}
}

// mergeAttributes returns a new map with the attributes of all given maps. It
// panics on duplicate attribute names, which is a programming error.
func mergeAttributes[A any](attrs ...map[string]A) map[string]A {
	out := map[string]A{}
	for _, m := range attrs {
		for name, a := range m {
			if _, exists := out[name]; exists {
				panic(fmt.Sprintf("duplicate schema attribute %q", name))
			}
			out[name] = a
		}
	}
	return out
}

// toAPI converts the model into the owner and set_permissions request fields.
// An unknown or null owner is omitted (create: the calling user becomes the
// owner; update: unchanged). Permissions are always sent in full, so grants
// made outside of Terraform are removed.
func (m ownerPermissionsModel) toAPI(ctx context.Context) (api.OwnershipRequest, diag.Diagnostics) {
	var diags diag.Diagnostics
	var req api.OwnershipRequest

	if !m.Owner.IsNull() && !m.Owner.IsUnknown() {
		owner := m.Owner.ValueInt64()
		req.Owner = &owner
	}

	viewUsers, d := int64SetToSlice(ctx, m.ViewUsers)
	diags.Append(d...)
	viewGroups, d := int64SetToSlice(ctx, m.ViewGroups)
	diags.Append(d...)
	changeUsers, d := int64SetToSlice(ctx, m.ChangeUsers)
	diags.Append(d...)
	changeGroups, d := int64SetToSlice(ctx, m.ChangeGroups)
	diags.Append(d...)

	req.SetPermissions = &api.Permissions{
		View: api.PermissionSet{
			Users:  union(viewUsers, changeUsers),
			Groups: union(viewGroups, changeGroups),
		},
		Change: api.PermissionSet{
			Users:  changeUsers,
			Groups: changeGroups,
		},
	}
	return req, diags
}

// fromAPI sets the model from an object read with ?full_perms=true.
//
// prior is the model from the plan (after create/update) or the state (on
// read); pass a zero ownerPermissionsModel on import and in data sources.
// view_users/view_groups get the view grants that are not also change grants,
// except for IDs that prior already lists in view_*: a configuration listing
// the same group under view_groups and change_groups therefore stays free of
// diffs.
//
// change_users/change_groups only get IDs that hold both the change and the
// view grant. The API can leave a change grant without its view grant (a
// set_permissions that only replaces "view"), and Paperless-ngx then hides the
// object from that user or group entirely. Leaving such an ID out shows up as
// drift, and the next apply sends view ∪ change again.
func (m *ownerPermissionsModel) fromAPI(ctx context.Context, o api.Ownership, prior ownerPermissionsModel) diag.Diagnostics {
	var diags diag.Diagnostics

	if o.Owner != nil {
		m.Owner = types.Int64Value(*o.Owner)
	} else {
		m.Owner = types.Int64Null()
	}

	var perms api.Permissions
	if o.Permissions != nil {
		perms = *o.Permissions
	}

	priorViewUsers, d := int64SetToSlice(ctx, prior.ViewUsers)
	diags.Append(d...)
	priorViewGroups, d := int64SetToSlice(ctx, prior.ViewGroups)
	diags.Append(d...)

	changeUsers := intersect(perms.Change.Users, perms.View.Users)
	changeGroups := intersect(perms.Change.Groups, perms.View.Groups)

	m.ViewUsers = int64SetValue(viewOnly(perms.View.Users, changeUsers, priorViewUsers))
	m.ViewGroups = int64SetValue(viewOnly(perms.View.Groups, changeGroups, priorViewGroups))
	m.ChangeUsers = int64SetValue(changeUsers)
	m.ChangeGroups = int64SetValue(changeGroups)
	return diags
}

// intersect returns the IDs of a that are also in b.
func intersect(a, b []int64) []int64 {
	bSet := setOf(b)
	out := []int64{}
	for _, id := range a {
		if _, ok := bSet[id]; ok {
			out = append(out, id)
		}
	}
	return out
}

// union returns the sorted union of a and b without duplicates.
func union(a, b []int64) []int64 {
	out := slices.Concat(a, b)
	slices.Sort(out)
	out = slices.Compact(out)
	if out == nil {
		return []int64{}
	}
	return out
}

// viewOnly returns the IDs in view that are not in change, plus the IDs in
// both view and keep.
func viewOnly(view, change, keep []int64) []int64 {
	changeSet := setOf(change)
	keepSet := setOf(keep)
	out := []int64{}
	for _, id := range view {
		if _, isChange := changeSet[id]; !isChange {
			out = append(out, id)
			continue
		}
		if _, isKept := keepSet[id]; isKept {
			out = append(out, id)
		}
	}
	return out
}

func setOf(ids []int64) map[int64]struct{} {
	m := make(map[int64]struct{}, len(ids))
	for _, id := range ids {
		m[id] = struct{}{}
	}
	return m
}
