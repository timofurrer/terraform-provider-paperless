// Copyright Timo Furrer 2026
// SPDX-License-Identifier: MPL-2.0

package provider

import (
	"cmp"
	"context"
	"errors"
	"fmt"
	"slices"
	"strings"

	"github.com/hashicorp/terraform-plugin-framework-validators/int64validator"
	"github.com/hashicorp/terraform-plugin-framework-validators/stringvalidator"
	"github.com/hashicorp/terraform-plugin-framework/attr"
	"github.com/hashicorp/terraform-plugin-framework/datasource"
	dsschema "github.com/hashicorp/terraform-plugin-framework/datasource/schema"
	"github.com/hashicorp/terraform-plugin-framework/diag"
	"github.com/hashicorp/terraform-plugin-framework/path"
	"github.com/hashicorp/terraform-plugin-framework/resource"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/booldefault"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/int64planmodifier"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/planmodifier"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/stringdefault"
	"github.com/hashicorp/terraform-plugin-framework/schema/validator"
	"github.com/hashicorp/terraform-plugin-framework/types"
	"github.com/timofurrer/terraform-provider-paperless/internal/api"
)

// Correspondents, document types and storage paths are the same kind of
// object: a named label with a matching rule and an owner with permissions,
// served by an endpoint of its own. This file implements the resource, the
// data source and the list data source once; matchingKind holds what differs.
// Storage paths are defined in storage_path.go.

// matchingKind describes one kind of matching object.
type matchingKind struct {
	// typeName is the suffix of the resource and data source type name,
	// e.g. "correspondent" for paperless_correspondent.
	typeName string
	// plural is the type name suffix of the list data source, which is also
	// the name of its list attribute, e.g. "correspondents".
	plural string
	// label is the human readable singular, e.g. "document type".
	label string
	// path is the API collection path.
	path string
	// newModel returns an empty model for the attributes of this kind.
	newModel func() matchingObjectModel
	// resourceAttributes and dataSourceAttributes are the attributes only
	// this kind has, if any.
	resourceAttributes   map[string]schema.Attribute
	dataSourceAttributes map[string]dsschema.Attribute
	// The schema descriptions of the resource, data source and list data source.
	resourceDescription   string
	dataSourceDescription string
	listDescription       string
}

var correspondentKind = matchingKind{
	typeName: "correspondent",
	plural:   "correspondents",
	label:    "correspondent",
	path:     api.CorrespondentsPath,
	newModel: func() matchingObjectModel { return &matchingModel{} },
	resourceDescription: "Manages a [correspondent](https://docs.paperless-ngx.com/usage/#terms-and-definitions) in Paperless-ngx.\n\n" +
		"A correspondent is the person or organization a document comes from or goes to: the bank that sent a statement, " +
		"the tax office, an insurer. Every document has at most one. Paperless-ngx assigns a correspondent to new documents " +
		"automatically according to `matching_algorithm` and `match`. This provider defaults to `none`, so a managed " +
		"correspondent is only assigned automatically when you ask for it.\n\n" +
		"`owner` and the `view_*`/`change_*` attributes decide who can see and edit the correspondent: its owner, " +
		"superusers, and the users and groups listed there (who also need the global correspondent permissions, see " +
		"`paperless_group` and `paperless_user`). Other users do not see the correspondent at all, and a document that " +
		"has it shows no correspondent to them. Members of a group that should see shared documents therefore need " +
		"view permission on the correspondents of those documents as well.",
	dataSourceDescription: "Looks up a [correspondent](https://docs.paperless-ngx.com/usage/#terms-and-definitions) in Paperless-ngx " +
		"by its exact, case-sensitive name, e.g. to use a correspondent managed in the web UI in a workflow or mail rule.\n\n" +
		"Only correspondents the provider's user may view are found. Names are unique per owner, so when several users have a " +
		"correspondent with the same name, set `owner` as well.",
	listDescription: "Lists all [correspondents](https://docs.paperless-ngx.com/usage/#terms-and-definitions) in Paperless-ngx " +
		"that the provider's user may view (all of them for a superuser).\n\n" +
		"Use it to find the IDs of existing correspondents to import, or in a `check` block to notice correspondents " +
		"that were created outside of Terraform, e.g. in the web UI.",
}

var documentTypeKind = matchingKind{
	typeName: "document_type",
	plural:   "document_types",
	label:    "document type",
	path:     api.DocumentTypesPath,
	newModel: func() matchingObjectModel { return &matchingModel{} },
	resourceDescription: "Manages a [document type](https://docs.paperless-ngx.com/usage/#terms-and-definitions) in Paperless-ngx.\n\n" +
		"A document type says what kind of document something is: invoice, contract, payslip, letter. Every document has " +
		"at most one. Paperless-ngx assigns a document type to new documents automatically according to " +
		"`matching_algorithm` and `match`. This provider defaults to `none`, so a managed document type is only " +
		"assigned automatically when you ask for it.\n\n" +
		"`owner` and the `view_*`/`change_*` attributes decide who can see and edit the document type: its owner, " +
		"superusers, and the users and groups listed there (who also need the global document type permissions, see " +
		"`paperless_group` and `paperless_user`). Other users do not see the document type at all, and a document that " +
		"has it shows no document type to them. Members of a group that should see shared documents therefore need " +
		"view permission on the document types of those documents as well.",
	dataSourceDescription: "Looks up a [document type](https://docs.paperless-ngx.com/usage/#terms-and-definitions) in Paperless-ngx " +
		"by its exact, case-sensitive name, e.g. to use a document type managed in the web UI in a workflow or mail rule.\n\n" +
		"Only document types the provider's user may view are found. Names are unique per owner, so when several users have a " +
		"document type with the same name, set `owner` as well.",
	listDescription: "Lists all [document types](https://docs.paperless-ngx.com/usage/#terms-and-definitions) in Paperless-ngx " +
		"that the provider's user may view (all of them for a superuser).\n\n" +
		"Use it to find the IDs of existing document types to import, or in a `check` block to notice document types " +
		"that were created outside of Terraform, e.g. in the web UI.",
}

// matchingObjectModel is the model of the resource and data sources of a kind:
// matchingModel, or a struct that embeds it and adds attributes.
type matchingObjectModel interface {
	// common returns the attributes all kinds have.
	common() *matchingModel
	// toRequest converts the model into the request body for creating or
	// updating the object.
	toRequest(ctx context.Context) (api.MatchingObjectRequest, diag.Diagnostics)
	// fromObject sets the model from an object read with ?full_perms=true.
	// The current values of the model are the prior ones (from the plan or
	// state), see ownerPermissionsModel.fromAPI.
	fromObject(ctx context.Context, o api.MatchingObject) diag.Diagnostics
}

// matchingModel is the model of the correspondent and document type
// resources and data sources.
type matchingModel struct {
	ID                types.Int64  `tfsdk:"id"`
	Name              types.String `tfsdk:"name"`
	Match             types.String `tfsdk:"match"`
	MatchingAlgorithm types.String `tfsdk:"matching_algorithm"`
	IsInsensitive     types.Bool   `tfsdk:"is_insensitive"`
	ownerPermissionsModel
}

func (m *matchingModel) common() *matchingModel { return m }

func (m *matchingModel) toRequest(ctx context.Context) (api.MatchingObjectRequest, diag.Diagnostics) {
	var diags diag.Diagnostics

	algorithm, d := matchingAlgorithmEnum.ToAPI(m.MatchingAlgorithm)
	diags.Append(d...)
	ownership, d := m.toAPI(ctx)
	diags.Append(d...)

	return api.MatchingObjectRequest{
		Name:              m.Name.ValueString(),
		Match:             m.Match.ValueString(),
		MatchingAlgorithm: algorithm,
		IsInsensitive:     m.IsInsensitive.ValueBool(),
		OwnershipRequest:  ownership,
	}, diags
}

func (m *matchingModel) fromObject(ctx context.Context, o api.MatchingObject) diag.Diagnostics {
	var diags diag.Diagnostics

	m.ID = types.Int64Value(o.ID)
	m.Name = types.StringValue(o.Name)
	m.Match = types.StringValue(o.Match)
	algorithm, d := matchingAlgorithmEnum.FromAPI(o.MatchingAlgorithm)
	diags.Append(d...)
	m.MatchingAlgorithm = algorithm
	m.IsInsensitive = types.BoolValue(o.IsInsensitive)
	diags.Append(m.fromAPI(ctx, o.Ownership, m.ownerPermissionsModel)...)
	return diags
}

// getMatchingObject reads an object with its full permissions.
func getMatchingObject(ctx context.Context, c *api.Client, collection string, id int64) (*api.MatchingObject, error) {
	var o api.MatchingObject
	if err := c.Get(ctx, objectPath(collection, id), api.FullPerms(), &o); err != nil {
		return nil, err
	}
	return &o, nil
}

// ---- resource ----

var (
	_ resource.Resource                = (*matchingResource)(nil)
	_ resource.ResourceWithConfigure   = (*matchingResource)(nil)
	_ resource.ResourceWithImportState = (*matchingResource)(nil)
)

type matchingResource struct {
	kind   matchingKind
	client *api.Client
}

// NewCorrespondentResource returns the paperless_correspondent resource.
func NewCorrespondentResource() resource.Resource {
	return &matchingResource{kind: correspondentKind}
}

// NewDocumentTypeResource returns the paperless_document_type resource.
func NewDocumentTypeResource() resource.Resource {
	return &matchingResource{kind: documentTypeKind}
}

func (r *matchingResource) Metadata(_ context.Context, req resource.MetadataRequest, resp *resource.MetadataResponse) {
	resp.TypeName = req.ProviderTypeName + "_" + r.kind.typeName
}

func (r *matchingResource) Schema(_ context.Context, _ resource.SchemaRequest, resp *resource.SchemaResponse) {
	label := r.kind.label
	resp.Schema = schema.Schema{
		MarkdownDescription: r.kind.resourceDescription,
		Attributes: mergeAttributes(
			map[string]schema.Attribute{
				"id": schema.Int64Attribute{
					MarkdownDescription: fmt.Sprintf("Numeric ID of the %s, used to reference it in other resources.", label),
					Computed:            true,
					PlanModifiers:       []planmodifier.Int64{int64planmodifier.UseStateForUnknown()},
				},
				"name": schema.StringAttribute{
					MarkdownDescription: fmt.Sprintf("Name of the %s. Names are case-sensitive and unique per owner.", label),
					Required:            true,
					Validators:          []validator.String{stringvalidator.LengthBetween(1, 128)},
				},
				"match": schema.StringAttribute{
					MarkdownDescription: "Words, phrase or regular expression matched against the content of new documents, " +
						"depending on `matching_algorithm`. Defaults to empty.",
					Optional:   true,
					Computed:   true,
					Default:    stringdefault.StaticString(""),
					Validators: []validator.String{stringvalidator.LengthAtMost(256)},
				},
				"matching_algorithm": schema.StringAttribute{
					MarkdownDescription: matchingAlgorithmDescription(label) + " Defaults to `none` (the Paperless-ngx API " +
						"and web UI default to `any`).",
					Optional:   true,
					Computed:   true,
					Default:    stringdefault.StaticString("none"),
					Validators: []validator.String{matchingAlgorithmEnum.Validator()},
				},
				"is_insensitive": schema.BoolAttribute{
					MarkdownDescription: "Whether `match` ignores upper and lower case. Defaults to `true`.",
					Optional:            true,
					Computed:            true,
					Default:             booldefault.StaticBool(true),
				},
			},
			r.kind.resourceAttributes,
			ownerPermissionsResourceAttributes(label),
		),
	}
}

func (r *matchingResource) Configure(_ context.Context, req resource.ConfigureRequest, resp *resource.ConfigureResponse) {
	client, diags := clientFromProviderData(req.ProviderData)
	resp.Diagnostics.Append(diags...)
	r.client = client
}

func (r *matchingResource) Create(ctx context.Context, req resource.CreateRequest, resp *resource.CreateResponse) {
	plan := r.kind.newModel()
	resp.Diagnostics.Append(req.Plan.Get(ctx, plan)...)
	if resp.Diagnostics.HasError() {
		return
	}

	body, diags := plan.toRequest(ctx)
	resp.Diagnostics.Append(diags...)
	if resp.Diagnostics.HasError() {
		return
	}

	label := r.kind.label
	var created api.MatchingObject
	if err := r.client.Post(ctx, r.kind.path, body, &created); err != nil {
		resp.Diagnostics.AddError(fmt.Sprintf("Error creating %s", label), fmt.Sprintf("Could not create %s %q: %s", label, plan.common().Name.ValueString(), err))
		return
	}
	// Record the ID first, so the object is tracked (as tainted) if reading
	// it back fails.
	resp.Diagnostics.Append(resp.State.SetAttribute(ctx, path.Root("id"), created.ID)...)

	// The create response has no permissions; read the object back with them.
	obj, err := getMatchingObject(ctx, r.client, r.kind.path, created.ID)
	if err != nil {
		resp.Diagnostics.AddError(fmt.Sprintf("Error reading %s", label), fmt.Sprintf("Could not read %s %d after creating it: %s", label, created.ID, err))
		return
	}
	resp.Diagnostics.Append(plan.fromObject(ctx, *obj)...)
	if resp.Diagnostics.HasError() {
		return
	}
	resp.Diagnostics.Append(resp.State.Set(ctx, plan)...)
}

func (r *matchingResource) Read(ctx context.Context, req resource.ReadRequest, resp *resource.ReadResponse) {
	state := r.kind.newModel()
	resp.Diagnostics.Append(req.State.Get(ctx, state)...)
	if resp.Diagnostics.HasError() {
		return
	}

	label := r.kind.label
	id := state.common().ID.ValueInt64()
	obj, err := getMatchingObject(ctx, r.client, r.kind.path, id)
	if api.IsNotFound(err) {
		resp.State.RemoveResource(ctx)
		return
	}
	if err != nil {
		resp.Diagnostics.AddError(fmt.Sprintf("Error reading %s", label), fmt.Sprintf("Could not read %s %d: %s", label, id, err))
		return
	}
	resp.Diagnostics.Append(state.fromObject(ctx, *obj)...)
	if resp.Diagnostics.HasError() {
		return
	}
	resp.Diagnostics.Append(resp.State.Set(ctx, state)...)
}

func (r *matchingResource) Update(ctx context.Context, req resource.UpdateRequest, resp *resource.UpdateResponse) {
	plan := r.kind.newModel()
	var stateID types.Int64
	resp.Diagnostics.Append(req.Plan.Get(ctx, plan)...)
	resp.Diagnostics.Append(req.State.GetAttribute(ctx, path.Root("id"), &stateID)...)
	if resp.Diagnostics.HasError() {
		return
	}

	// The owner is sent on every update (plan.Owner is known: it keeps the
	// state value), see api.OwnershipRequest.
	body, diags := plan.toRequest(ctx)
	resp.Diagnostics.Append(diags...)
	if resp.Diagnostics.HasError() {
		return
	}

	label := r.kind.label
	id := stateID.ValueInt64()
	if err := r.client.Patch(ctx, objectPath(r.kind.path, id), body, nil); err != nil {
		resp.Diagnostics.AddError(fmt.Sprintf("Error updating %s", label), fmt.Sprintf("Could not update %s %d: %s", label, id, err))
		return
	}

	obj, err := getMatchingObject(ctx, r.client, r.kind.path, id)
	if err != nil {
		resp.Diagnostics.AddError(fmt.Sprintf("Error reading %s", label), fmt.Sprintf("Could not read %s %d after updating it: %s", label, id, err))
		return
	}
	resp.Diagnostics.Append(plan.fromObject(ctx, *obj)...)
	if resp.Diagnostics.HasError() {
		return
	}
	resp.Diagnostics.Append(resp.State.Set(ctx, plan)...)
}

func (r *matchingResource) Delete(ctx context.Context, req resource.DeleteRequest, resp *resource.DeleteResponse) {
	var stateID types.Int64
	resp.Diagnostics.Append(req.State.GetAttribute(ctx, path.Root("id"), &stateID)...)
	if resp.Diagnostics.HasError() {
		return
	}

	id := stateID.ValueInt64()
	if err := r.client.Delete(ctx, objectPath(r.kind.path, id)); err != nil && !api.IsNotFound(err) {
		resp.Diagnostics.AddError(fmt.Sprintf("Error deleting %s", r.kind.label), fmt.Sprintf("Could not delete %s %d: %s", r.kind.label, id, err))
	}
}

func (r *matchingResource) ImportState(ctx context.Context, req resource.ImportStateRequest, resp *resource.ImportStateResponse) {
	id, err := parseImportID(req.ID)
	if err != nil {
		resp.Diagnostics.AddError("Invalid import ID", err.Error())
		return
	}
	resp.Diagnostics.Append(resp.State.SetAttribute(ctx, path.Root("id"), id)...)
}

// ---- data source ----

// computedAttributes returns the computed attributes of the object, shared by
// the single-object and the list data source.
func (k matchingKind) computedAttributes() map[string]dsschema.Attribute {
	label := k.label
	return mergeAttributes(
		map[string]dsschema.Attribute{
			"id": dsschema.Int64Attribute{
				MarkdownDescription: fmt.Sprintf("Numeric ID of the %s.", label),
				Computed:            true,
			},
			"name": dsschema.StringAttribute{
				MarkdownDescription: fmt.Sprintf("Name of the %s.", label),
				Computed:            true,
			},
			"match": dsschema.StringAttribute{
				MarkdownDescription: "Words, phrase or regular expression matched against the content of new documents, " +
					"depending on `matching_algorithm`.",
				Computed: true,
			},
			"matching_algorithm": dsschema.StringAttribute{
				MarkdownDescription: matchingAlgorithmDescription(label),
				Computed:            true,
			},
			"is_insensitive": dsschema.BoolAttribute{
				MarkdownDescription: "Whether `match` ignores upper and lower case.",
				Computed:            true,
			},
		},
		k.dataSourceAttributes,
		ownerPermissionsDataSourceAttributes(label),
	)
}

var (
	_ datasource.DataSource              = (*matchingDataSource)(nil)
	_ datasource.DataSourceWithConfigure = (*matchingDataSource)(nil)
)

type matchingDataSource struct {
	kind   matchingKind
	client *api.Client
}

// NewCorrespondentDataSource returns the paperless_correspondent data source.
func NewCorrespondentDataSource() datasource.DataSource {
	return &matchingDataSource{kind: correspondentKind}
}

// NewDocumentTypeDataSource returns the paperless_document_type data source.
func NewDocumentTypeDataSource() datasource.DataSource {
	return &matchingDataSource{kind: documentTypeKind}
}

func (d *matchingDataSource) Metadata(_ context.Context, req datasource.MetadataRequest, resp *datasource.MetadataResponse) {
	resp.TypeName = req.ProviderTypeName + "_" + d.kind.typeName
}

func (d *matchingDataSource) Schema(_ context.Context, _ datasource.SchemaRequest, resp *datasource.SchemaResponse) {
	label := d.kind.label
	attrs := d.kind.computedAttributes()
	attrs["name"] = dsschema.StringAttribute{
		MarkdownDescription: fmt.Sprintf("Exact name of the %s (case-sensitive).", label),
		Required:            true,
		Validators:          []validator.String{stringvalidator.LengthBetween(1, 128)},
	}
	// owner is also an optional argument here, to pick one of several
	// objects with the same name.
	attrs["owner"] = dsschema.Int64Attribute{
		MarkdownDescription: fmt.Sprintf("ID of the user who owns the %[1]s. %[2]s names are only unique per owner: set `owner` to pick "+
			"one of several %[3]s with the same name owned by different users.", label, capitalize(label), d.kind.pluralLabel()),
		Optional:   true,
		Computed:   true,
		Validators: []validator.Int64{int64validator.AtLeast(1)},
	}

	resp.Schema = dsschema.Schema{
		MarkdownDescription: d.kind.dataSourceDescription,
		Attributes:          attrs,
	}
}

func (d *matchingDataSource) Configure(_ context.Context, req datasource.ConfigureRequest, resp *datasource.ConfigureResponse) {
	client, diags := clientFromProviderData(req.ProviderData)
	resp.Diagnostics.Append(diags...)
	d.client = client
}

func (d *matchingDataSource) Read(ctx context.Context, req datasource.ReadRequest, resp *datasource.ReadResponse) {
	model := d.kind.newModel()
	resp.Diagnostics.Append(req.Config.Get(ctx, model)...)
	if resp.Diagnostics.HasError() {
		return
	}

	config := model.common()
	name := config.Name.ValueString()
	query := api.FullPerms()
	query.Set("name__iexact", name)
	ownerSet := !config.Owner.IsNull() && !config.Owner.IsUnknown()
	owner := config.Owner.ValueInt64()

	// name__iexact is case-insensitive; names are case-sensitive.
	obj, err := api.FindOne(ctx, d.client, d.kind.path, query, func(o api.MatchingObject) bool {
		if o.Name != name {
			return false
		}
		return !ownerSet || (o.Owner != nil && *o.Owner == owner)
	})
	if err != nil {
		resp.Diagnostics.AddError(fmt.Sprintf("Error looking up %s", d.kind.label), d.kind.lookupError(name, ownerSet, owner, err))
		return
	}

	state := d.kind.newModel()
	resp.Diagnostics.Append(state.fromObject(ctx, *obj)...)
	if resp.Diagnostics.HasError() {
		return
	}
	resp.Diagnostics.Append(resp.State.Set(ctx, state)...)
}

// pluralLabel is the human readable plural, e.g. "document types".
func (k matchingKind) pluralLabel() string { return k.label + "s" }

// capitalize upper-cases the first letter of s.
func capitalize(s string) string {
	if s == "" {
		return s
	}
	return strings.ToUpper(s[:1]) + s[1:]
}

// lookupError explains why the data source found no single object.
func (k matchingKind) lookupError(name string, ownerSet bool, owner int64, err error) string {
	what := fmt.Sprintf("%s named %q", k.label, name)
	if ownerSet {
		what += fmt.Sprintf(" owned by user %d", owner)
	}
	switch {
	case errors.Is(err, api.ErrNotFound):
		return fmt.Sprintf("No %s found. Names are case-sensitive, and only %s the provider's user may view are found.", what, k.pluralLabel())
	case errors.Is(err, api.ErrMultipleFound):
		return fmt.Sprintf("More than one %s found: %s names are only unique per owner. Set owner to the ID of the user who owns the %s.", what, k.label, k.label)
	default:
		return fmt.Sprintf("Could not look up %s: %s", what, err)
	}
}

// ---- list data source ----

var (
	_ datasource.DataSource              = (*matchingListDataSource)(nil)
	_ datasource.DataSourceWithConfigure = (*matchingListDataSource)(nil)
)

type matchingListDataSource struct {
	kind   matchingKind
	client *api.Client
}

// NewCorrespondentsDataSource returns the paperless_correspondents data source.
func NewCorrespondentsDataSource() datasource.DataSource {
	return &matchingListDataSource{kind: correspondentKind}
}

// NewDocumentTypesDataSource returns the paperless_document_types data source.
func NewDocumentTypesDataSource() datasource.DataSource {
	return &matchingListDataSource{kind: documentTypeKind}
}

func (d *matchingListDataSource) Metadata(_ context.Context, req datasource.MetadataRequest, resp *datasource.MetadataResponse) {
	resp.TypeName = req.ProviderTypeName + "_" + d.kind.plural
}

func (d *matchingListDataSource) Schema(_ context.Context, _ datasource.SchemaRequest, resp *datasource.SchemaResponse) {
	resp.Schema = dsschema.Schema{
		MarkdownDescription: d.kind.listDescription,
		Attributes: map[string]dsschema.Attribute{
			d.kind.plural: dsschema.ListNestedAttribute{
				MarkdownDescription: fmt.Sprintf("The %s, sorted by name (then ID).", d.kind.pluralLabel()),
				Computed:            true,
				NestedObject: dsschema.NestedAttributeObject{
					Attributes: d.kind.computedAttributes(),
				},
			},
		},
	}
}

func (d *matchingListDataSource) Configure(_ context.Context, req datasource.ConfigureRequest, resp *datasource.ConfigureResponse) {
	client, diags := clientFromProviderData(req.ProviderData)
	resp.Diagnostics.Append(diags...)
	d.client = client
}

func (d *matchingListDataSource) Read(ctx context.Context, _ datasource.ReadRequest, resp *datasource.ReadResponse) {
	objects, err := api.ListAll[api.MatchingObject](ctx, d.client, d.kind.path, api.FullPerms())
	if err != nil {
		resp.Diagnostics.AddError(fmt.Sprintf("Error listing %s", d.kind.pluralLabel()), err.Error())
		return
	}
	slices.SortFunc(objects, func(a, b api.MatchingObject) int {
		return cmp.Or(cmp.Compare(a.Name, b.Name), cmp.Compare(a.ID, b.ID))
	})

	elemType := types.ObjectType{AttrTypes: map[string]attr.Type{}}
	for name, a := range d.kind.computedAttributes() {
		elemType.AttrTypes[name] = a.GetType()
	}
	elems := make([]attr.Value, 0, len(objects))
	for _, o := range objects {
		model := d.kind.newModel()
		resp.Diagnostics.Append(model.fromObject(ctx, o)...)
		elem, diags := types.ObjectValueFrom(ctx, elemType.AttrTypes, model)
		resp.Diagnostics.Append(diags...)
		elems = append(elems, elem)
	}
	if resp.Diagnostics.HasError() {
		return
	}
	resp.Diagnostics.Append(resp.State.SetAttribute(ctx, path.Root(d.kind.plural), types.ListValueMust(elemType, elems))...)
}
