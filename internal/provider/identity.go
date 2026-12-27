// Copyright Timo Furrer 2026
// SPDX-License-Identifier: MPL-2.0

package provider

import (
	"context"
	"strconv"

	"github.com/hashicorp/terraform-plugin-framework/diag"
	"github.com/hashicorp/terraform-plugin-framework/path"
	"github.com/hashicorp/terraform-plugin-framework/resource"
	"github.com/hashicorp/terraform-plugin-framework/resource/identityschema"
	"github.com/hashicorp/terraform-plugin-framework/tfsdk"
	"github.com/hashicorp/terraform-plugin-framework/types"
)

// identifiedByID is embedded in the resources whose objects are identified by
// their numeric ID. It implements import, by `id` or `identity`, and the
// resource identity that list resources need. The resource has to call
// setIdentity wherever it sets the state.
type identifiedByID struct{}

func (identifiedByID) IdentitySchema(_ context.Context, _ resource.IdentitySchemaRequest, resp *resource.IdentitySchemaResponse) {
	resp.IdentitySchema = identityschema.Schema{
		Attributes: map[string]identityschema.Attribute{
			"id": identityschema.Int64Attribute{
				Description:       "Numeric ID of the object.",
				RequiredForImport: true,
			},
		},
	}
}

func (identifiedByID) ImportState(ctx context.Context, req resource.ImportStateRequest, resp *resource.ImportStateResponse) {
	importID := req.ID
	if importID == "" && req.Identity != nil {
		// An import block with an identity instead of an ID.
		var id types.Int64
		resp.Diagnostics.Append(req.Identity.GetAttribute(ctx, path.Root("id"), &id)...)
		if resp.Diagnostics.HasError() {
			return
		}
		importID = strconv.FormatInt(id.ValueInt64(), 10)
	}
	id, err := parseImportID(importID)
	if err != nil {
		resp.Diagnostics.AddError("Invalid import ID", err.Error())
		return
	}
	resp.Diagnostics.Append(resp.State.SetAttribute(ctx, path.Root("id"), id)...)
}

// setIdentity sets the identity of a resource that embeds identifiedByID to the
// ID in its new state.
func setIdentity(ctx context.Context, state tfsdk.State, identity *tfsdk.ResourceIdentity) diag.Diagnostics {
	var id types.Int64
	diags := state.GetAttribute(ctx, path.Root("id"), &id)
	diags.Append(identity.SetAttribute(ctx, path.Root("id"), id)...)
	return diags
}
