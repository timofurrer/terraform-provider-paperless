// Copyright Timo Furrer 2026
// SPDX-License-Identifier: MPL-2.0

package provider

import (
	"cmp"
	"context"
	"slices"

	"github.com/hashicorp/terraform-plugin-framework/datasource"
	"github.com/hashicorp/terraform-plugin-framework/datasource/schema"
	"github.com/hashicorp/terraform-plugin-framework/types"
	"github.com/timofurrer/terraform-provider-paperless/internal/api"
)

var (
	_ datasource.DataSource              = (*workflowsDataSource)(nil)
	_ datasource.DataSourceWithConfigure = (*workflowsDataSource)(nil)
)

// workflowsDataSource lists the workflows without their triggers and actions:
// these can hold secrets (PDF passwords, webhook headers), which would end up in
// the state of every configuration that lists the workflows.
//
// There is no data source for a single workflow, as no other object refers to
// a workflow by its ID.
type workflowsDataSource struct {
	client *api.Client
}

type workflowsDataSourceModel struct {
	Workflows []workflowSummaryModel `tfsdk:"workflows"`
}

type workflowSummaryModel struct {
	ID      types.Int64  `tfsdk:"id"`
	Name    types.String `tfsdk:"name"`
	Order   types.Int64  `tfsdk:"order"`
	Enabled types.Bool   `tfsdk:"enabled"`
}

// NewWorkflowsDataSource returns the paperless_workflows data source.
func NewWorkflowsDataSource() datasource.DataSource { return &workflowsDataSource{} }

func (d *workflowsDataSource) Metadata(_ context.Context, req datasource.MetadataRequest, resp *datasource.MetadataResponse) {
	resp.TypeName = req.ProviderTypeName + "_workflows"
}

func (d *workflowsDataSource) Schema(_ context.Context, _ datasource.SchemaRequest, resp *datasource.SchemaResponse) {
	resp.Schema = schema.Schema{
		MarkdownDescription: "Lists all [workflows](https://docs.paperless-ngx.com/usage/#workflows) in Paperless-ngx.\n\n" +
			"Use it to find the IDs of existing workflows to import, or in a `check` block to notice workflows that were " +
			"created outside of Terraform, e.g. in the web UI. Triggers and actions are not included, because they can " +
			"contain secrets such as PDF passwords and webhook headers.",
		Attributes: map[string]schema.Attribute{
			"workflows": schema.ListNestedAttribute{
				MarkdownDescription: "The workflows, sorted by name.",
				Computed:            true,
				NestedObject: schema.NestedAttributeObject{Attributes: map[string]schema.Attribute{
					"id": schema.Int64Attribute{
						MarkdownDescription: "ID of the workflow.",
						Computed:            true,
					},
					"name": schema.StringAttribute{
						MarkdownDescription: "Name of the workflow.",
						Computed:            true,
					},
					"order": schema.Int64Attribute{
						MarkdownDescription: "Position of the workflow when several workflows run on the same document: lower values run first.",
						Computed:            true,
					},
					"enabled": schema.BoolAttribute{
						MarkdownDescription: "Whether the workflow runs.",
						Computed:            true,
					},
				}},
			},
		},
	}
}

func (d *workflowsDataSource) Configure(_ context.Context, req datasource.ConfigureRequest, resp *datasource.ConfigureResponse) {
	client, diags := clientFromProviderData(req.ProviderData)
	resp.Diagnostics.Append(diags...)
	d.client = client
}

func (d *workflowsDataSource) Read(ctx context.Context, _ datasource.ReadRequest, resp *datasource.ReadResponse) {
	workflows, err := api.ListAll[api.Workflow](ctx, d.client, api.WorkflowsPath, nil)
	if err != nil {
		resp.Diagnostics.AddError("Error listing workflows", err.Error())
		return
	}
	slices.SortFunc(workflows, func(a, b api.Workflow) int { return cmp.Compare(a.Name, b.Name) })

	state := workflowsDataSourceModel{Workflows: make([]workflowSummaryModel, len(workflows))}
	for i, wf := range workflows {
		state.Workflows[i] = workflowSummaryModel{
			ID:      types.Int64Value(wf.ID),
			Name:    types.StringValue(wf.Name),
			Order:   types.Int64Value(wf.Order),
			Enabled: types.BoolValue(wf.Enabled),
		}
	}
	resp.Diagnostics.Append(resp.State.Set(ctx, state)...)
}
