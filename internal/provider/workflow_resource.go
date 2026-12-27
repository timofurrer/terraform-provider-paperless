// Copyright Timo Furrer 2026
// SPDX-License-Identifier: MPL-2.0

package provider

import (
	"context"
	"fmt"

	"github.com/hashicorp/terraform-plugin-framework/diag"
	"github.com/hashicorp/terraform-plugin-framework/path"
	"github.com/hashicorp/terraform-plugin-framework/resource"
	"github.com/hashicorp/terraform-plugin-framework/tfsdk"
	"github.com/hashicorp/terraform-plugin-framework/types"
	"github.com/timofurrer/terraform-provider-paperless/internal/api"
)

var (
	_ resource.Resource                   = (*workflowResource)(nil)
	_ resource.ResourceWithConfigure      = (*workflowResource)(nil)
	_ resource.ResourceWithImportState    = (*workflowResource)(nil)
	_ resource.ResourceWithValidateConfig = (*workflowResource)(nil)
)

// workflowResource manages a workflow (/api/workflows/). The schema is in
// workflow_resource_schema.go, the conversion from and to the API in
// workflow_model.go and the validation in workflow_validate.go.
type workflowResource struct {
	client *api.Client
}

func NewWorkflowResource() resource.Resource { return &workflowResource{} }

func (r *workflowResource) Metadata(_ context.Context, req resource.MetadataRequest, resp *resource.MetadataResponse) {
	resp.TypeName = req.ProviderTypeName + "_workflow"
}

func (r *workflowResource) Schema(_ context.Context, _ resource.SchemaRequest, resp *resource.SchemaResponse) {
	resp.Schema = workflowResourceSchema()
}

func (r *workflowResource) Configure(_ context.Context, req resource.ConfigureRequest, resp *resource.ConfigureResponse) {
	client, diags := clientFromProviderData(req.ProviderData)
	resp.Diagnostics.Append(diags...)
	r.client = client
}

func (r *workflowResource) Create(ctx context.Context, req resource.CreateRequest, resp *resource.CreateResponse) {
	var plan workflowResourceModel
	resp.Diagnostics.Append(req.Plan.Get(ctx, &plan)...)
	if resp.Diagnostics.HasError() {
		return
	}

	body, diags := r.request(ctx, plan)
	resp.Diagnostics.Append(diags...)
	if resp.Diagnostics.HasError() {
		return
	}

	id, err := r.client.CreateWorkflow(ctx, body)
	if err != nil {
		resp.Diagnostics.AddError("Error creating workflow", err.Error())
		return
	}
	// Keep the ID in the state even if reading the workflow back fails, so
	// it is not lost (Terraform then marks it as tainted).
	resp.Diagnostics.Append(resp.State.SetAttribute(ctx, path.Root("id"), types.Int64Value(id))...)

	resp.Diagnostics.Append(r.readInto(ctx, id, plan, &resp.State, "creating")...)
}

func (r *workflowResource) Read(ctx context.Context, req resource.ReadRequest, resp *resource.ReadResponse) {
	var state workflowResourceModel
	resp.Diagnostics.Append(req.State.Get(ctx, &state)...)
	if resp.Diagnostics.HasError() {
		return
	}

	wf, err := r.client.GetWorkflow(ctx, state.ID.ValueInt64())
	if api.IsNotFound(err) {
		resp.State.RemoveResource(ctx)
		return
	}
	if err != nil {
		resp.Diagnostics.AddError("Error reading workflow", err.Error())
		return
	}

	var m workflowResourceModel
	resp.Diagnostics.Append(m.fromAPI(ctx, wf, state)...)
	if resp.Diagnostics.HasError() {
		return
	}
	resp.Diagnostics.Append(resp.State.Set(ctx, &m)...)
}

func (r *workflowResource) Update(ctx context.Context, req resource.UpdateRequest, resp *resource.UpdateResponse) {
	var plan, state workflowResourceModel
	resp.Diagnostics.Append(req.Plan.Get(ctx, &plan)...)
	resp.Diagnostics.Append(req.State.Get(ctx, &state)...)
	if resp.Diagnostics.HasError() {
		return
	}

	body, diags := r.request(ctx, plan)
	resp.Diagnostics.Append(diags...)
	if resp.Diagnostics.HasError() {
		return
	}

	id := state.ID.ValueInt64()
	if err := r.client.UpdateWorkflow(ctx, id, body); err != nil {
		resp.Diagnostics.AddError("Error updating workflow", err.Error())
		return
	}

	resp.Diagnostics.Append(r.readInto(ctx, id, plan, &resp.State, "updating")...)
}

func (r *workflowResource) Delete(ctx context.Context, req resource.DeleteRequest, resp *resource.DeleteResponse) {
	var state workflowResourceModel
	resp.Diagnostics.Append(req.State.Get(ctx, &state)...)
	if resp.Diagnostics.HasError() {
		return
	}

	if err := r.client.DeleteWorkflow(ctx, state.ID.ValueInt64()); err != nil {
		resp.Diagnostics.AddError("Error deleting workflow", err.Error())
	}
}

func (r *workflowResource) ImportState(ctx context.Context, req resource.ImportStateRequest, resp *resource.ImportStateResponse) {
	id, err := parseImportID(req.ID)
	if err != nil {
		resp.Diagnostics.AddError("Invalid import ID", err.Error())
		return
	}
	resp.Diagnostics.Append(resp.State.SetAttribute(ctx, path.Root("id"), types.Int64Value(id))...)
}

// request converts the plan into the request for creating or updating the
// workflow.
func (r *workflowResource) request(ctx context.Context, plan workflowResourceModel) (api.Workflow, diag.Diagnostics) {
	body, diags := plan.toAPI(ctx)
	values, d := workflowCustomFieldValues(ctx, r.client, plan.Actions)
	diags.Append(d...)
	for i := range body.Actions {
		body.Actions[i].AssignCustomFieldsValues = values[i]
	}
	return body, diags
}

// readInto reads the workflow back after create or update and stores it in
// state, with the plan as the prior model (see "Null handling" in
// workflow_model.go).
func (r *workflowResource) readInto(ctx context.Context, id int64, plan workflowResourceModel, state *tfsdk.State, op string) diag.Diagnostics {
	var diags diag.Diagnostics
	wf, err := r.client.GetWorkflow(ctx, id)
	if err != nil {
		diags.AddError(fmt.Sprintf("Error reading workflow after %s it", op), err.Error())
		return diags
	}
	var m workflowResourceModel
	diags.Append(m.fromAPI(ctx, wf, plan)...)
	if diags.HasError() {
		return diags
	}
	diags.Append(state.Set(ctx, &m)...)
	return diags
}
