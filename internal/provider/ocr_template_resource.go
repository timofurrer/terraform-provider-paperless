// Copyright Timo Furrer 2026
// SPDX-License-Identifier: MPL-2.0

package provider

import (
	"context"
	"fmt"
	"regexp"

	"github.com/hashicorp/terraform-plugin-framework-validators/int64validator"
	"github.com/hashicorp/terraform-plugin-framework-validators/mapvalidator"
	"github.com/hashicorp/terraform-plugin-framework-validators/stringvalidator"
	"github.com/hashicorp/terraform-plugin-framework/path"
	"github.com/hashicorp/terraform-plugin-framework/resource"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/booldefault"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/int64default"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/int64planmodifier"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/planmodifier"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/stringdefault"
	"github.com/hashicorp/terraform-plugin-framework/schema/validator"
	"github.com/hashicorp/terraform-plugin-framework/types"
	"github.com/timofurrer/terraform-provider-paperless/internal/api"
)

var (
	_ resource.Resource                   = (*ocrTemplateResource)(nil)
	_ resource.ResourceWithConfigure      = (*ocrTemplateResource)(nil)
	_ resource.ResourceWithImportState    = (*ocrTemplateResource)(nil)
	_ resource.ResourceWithIdentity       = (*ocrTemplateResource)(nil)
	_ resource.ResourceWithValidateConfig = (*ocrTemplateResource)(nil)
)

// ocrTemplateResource manages an OCR template (/api/ocr_templates/). The
// conversion from and to the API and the validation are in
// ocr_template_model.go.
type ocrTemplateResource struct {
	identifiedByID
	client *api.Client
}

// NewOcrTemplateResource returns the paperless_ocr_template resource.
func NewOcrTemplateResource() resource.Resource { return &ocrTemplateResource{} }

func (r *ocrTemplateResource) Metadata(_ context.Context, req resource.MetadataRequest, resp *resource.MetadataResponse) {
	resp.TypeName = req.ProviderTypeName + "_ocr_template"
}

// ocrTrimmed matches strings the API stores unchanged: it strips white space at
// the start and end.
var ocrTrimmed = stringvalidator.RegexMatches(regexp.MustCompile(`^(\S(?s:.*\S)?)?$`), "must not start or end with white space")

// ocrMaxPixels is the largest value of the size and position columns.
const ocrMaxPixels = 2147483647

func (r *ocrTemplateResource) Schema(_ context.Context, _ resource.SchemaRequest, resp *resource.SchemaResponse) {
	resp.Schema = schema.Schema{
		MarkdownDescription: "Manages an [OCR template](https://docs.paperless-ngx.com/usage/#ocr-templates) in Paperless-ngx.\n\n" +
			"An OCR template reads text from fixed areas (`zones`) of documents that share a layout, such as the bills of one " +
			"company, and writes it to custom fields or to the title, archive serial number or created date. Paperless-ngx " +
			"runs all enabled templates that match a new document, according to `matching_algorithm` and `match`. This provider " +
			"defaults to `none`, so a template only runs automatically when you ask for it.\n\n" +
			"Positions and sizes are in pixels of an image of the page that is `source_width` by `source_height` pixels large; " +
			"Paperless-ngx scales them to the actual page. The easiest way to find them is to draw the zones in the web UI, " +
			"where they can also be tested. The sample document selected there is not managed by this resource.\n\n" +
			"A template is only used for a document if the owner of the document may view the template and the owner of the " +
			"template may change the document. `owner` and the `view_*`/`change_*` attributes therefore also decide which " +
			"documents a template applies to.",
		Attributes: mergeAttributes(
			map[string]schema.Attribute{
				"id": schema.Int64Attribute{
					MarkdownDescription: "Numeric ID of the OCR template.",
					Computed:            true,
					PlanModifiers:       []planmodifier.Int64{int64planmodifier.UseStateForUnknown()},
				},
				"name": schema.StringAttribute{
					MarkdownDescription: "Name of the OCR template, unique per owner. If several templates fill the same field of a " +
						"document, the first one by name does.",
					Required:   true,
					Validators: []validator.String{stringvalidator.LengthBetween(1, 128), ocrTrimmed},
				},
				"match": schema.StringAttribute{
					MarkdownDescription: "Words, phrase or regular expression matched against the content of new documents, " +
						"depending on `matching_algorithm`. Defaults to empty.",
					Optional:   true,
					Computed:   true,
					Default:    stringdefault.StaticString(""),
					Validators: []validator.String{stringvalidator.LengthAtMost(256), ocrTrimmed},
				},
				"matching_algorithm": schema.StringAttribute{
					MarkdownDescription: "How Paperless-ngx decides to run the template on a new document: one of " +
						workflowTriggerMatchingAlgorithmEnum.Markdown() + ". With `none`, it only runs when started by hand. " +
						"See [matching](https://docs.paperless-ngx.com/advanced_usage/#matching). Defaults to `none` (the " +
						"Paperless-ngx API and web UI default to `any`).",
					Optional:   true,
					Computed:   true,
					Default:    stringdefault.StaticString("none"),
					Validators: []validator.String{workflowTriggerMatchingAlgorithmEnum.Validator()},
				},
				"is_insensitive": schema.BoolAttribute{
					MarkdownDescription: "Whether `match` ignores upper and lower case. Defaults to `true`.",
					Optional:            true,
					Computed:            true,
					Default:             booldefault.StaticBool(true),
				},
				"enabled": schema.BoolAttribute{
					MarkdownDescription: "Whether the template runs on new documents. Defaults to `true`.",
					Optional:            true,
					Computed:            true,
					Default:             booldefault.StaticBool(true),
				},
				"source_width": schema.Int64Attribute{
					MarkdownDescription: "Width in pixels of the page image the positions of the zones refer to.",
					Required:            true,
					Validators:          []validator.Int64{int64validator.Between(1, ocrMaxPixels)},
				},
				"source_height": schema.Int64Attribute{
					MarkdownDescription: "Height in pixels of the page image the positions of the zones refer to.",
					Required:            true,
					Validators:          []validator.Int64{int64validator.Between(1, ocrMaxPixels)},
				},
				"zones": schema.ListNestedAttribute{
					MarkdownDescription: "Areas to read, each with the field to write the value to. The values of several zones " +
						"for the same field are joined in the order of the list, see `combine_formats`.",
					Required:     true,
					NestedObject: schema.NestedAttributeObject{Attributes: ocrZoneAttributes()},
				},
				"combine_formats": schema.MapAttribute{
					MarkdownDescription: "How to combine the values of zones that write to the same field, by custom field ID " +
						"(`(paperless_custom_field.example.id) = \"{Start} - {End}\"`) or `title`, `asn` or `created`. `{Zone name}` " +
						"is replaced by the value of that zone. Without a format, the values are joined with spaces.",
					ElementType: types.StringType,
					Optional:    true,
					Validators: []validator.Map{
						mapvalidator.NoNullValues(),
						mapvalidator.ValueStringsAre(stringvalidator.LengthAtLeast(1)),
					},
				},
			},
			ownerPermissionsResourceAttributes("OCR template"),
		),
	}
}

func ocrZoneAttributes() map[string]schema.Attribute {
	pixels := func(description string, minimum int64) schema.Int64Attribute {
		return schema.Int64Attribute{
			MarkdownDescription: description,
			Required:            true,
			Validators:          []validator.Int64{int64validator.Between(minimum, ocrMaxPixels)},
		}
	}
	source := func(what string) schema.Int64Attribute {
		return schema.Int64Attribute{
			MarkdownDescription: fmt.Sprintf("%[1]s in pixels of the page image this zone refers to, if its page has another size "+
				"than the others. Omit to use `source_%[2]s` of the template.", capitalize(what), what),
			Optional:   true,
			Validators: []validator.Int64{int64validator.Between(1, ocrMaxPixels)},
		}
	}
	str := func(description, def string, validators ...validator.String) schema.StringAttribute {
		return schema.StringAttribute{
			MarkdownDescription: description,
			Optional:            true,
			Computed:            true,
			Default:             stringdefault.StaticString(def),
			Validators:          validators,
		}
	}
	return map[string]schema.Attribute{
		"name": schema.StringAttribute{
			MarkdownDescription: "Name of the zone, unique in the template.",
			Required:            true,
			Validators:          []validator.String{stringvalidator.LengthBetween(1, 128), ocrTrimmed},
		},
		"target": str("Field to write the value to: `custom_field`, `title`, `asn` (archive serial number) or `created` "+
			"(date created). Defaults to `custom_field`.", ocrZoneTargetCustomField, stringvalidator.OneOf(ocrZoneTargets...)),
		"custom_field": schema.Int64Attribute{
			MarkdownDescription: "ID of the custom field to write the value to. Required if `target` is `custom_field`, not allowed " +
				"otherwise. Custom fields of type `select` and `documentlink` are not supported.",
			Optional:   true,
			Validators: []validator.Int64{int64validator.AtLeast(1)},
		},
		"page": schema.Int64Attribute{
			MarkdownDescription: "Page the zone is on: `1` for the first page, `-1` for the last one. Defaults to `1`.",
			Optional:            true,
			Computed:            true,
			Default:             int64default.StaticInt64(ocrZoneFirstPage),
			Validators:          []validator.Int64{int64validator.Any(int64validator.OneOf(-1), int64validator.Between(1, ocrMaxPixels))},
		},
		"x":                  pixels("Distance in pixels from the left edge of the page.", 0),
		"y":                  pixels("Distance in pixels from the top edge of the page.", 0),
		"width":              pixels("Width of the zone in pixels.", 1),
		"height":             pixels("Height of the zone in pixels.", 1),
		"zone_source_width":  source("width"),
		"zone_source_height": source("height"),
		"ocr_language": str("Languages of the text, as Tesseract language codes such as `deu` or `deu+eng`. They must be installed "+
			"on the server. Defaults to `eng`.", "eng", stringvalidator.LengthBetween(1, 32), ocrTrimmed),
		"transform": str("How to process the text: `none`, `strip` (remove surrounding white space), `uppercase`, `lowercase`, "+
			"`numeric` (keep only the number), `strip_punctuation` (remove surrounding punctuation), `date` (parse a date) or "+
			"`qr_code` (read a QR code or barcode instead of text). Defaults to `strip`.", "strip", stringvalidator.OneOf(ocrZoneTransforms...)),
		"date_format": str("Format of the date for the `date` transform, in "+
			"[Python date codes](https://docs.python.org/3/library/datetime.html#format-codes) such as `%d.%m.%Y`. It must have a day, "+
			"month and year. Defaults to empty, which detects the format.", "", stringvalidator.LengthAtMost(64), ocrTrimmed),
		"validation_regex": str("Regular expression the whole value must match; other values are not written. Defaults to empty, "+
			"which accepts every value.", "", stringvalidator.LengthAtMost(256), ocrTrimmed),
	}
}

func (r *ocrTemplateResource) Configure(_ context.Context, req resource.ConfigureRequest, resp *resource.ConfigureResponse) {
	client, diags := clientFromProviderData(req.ProviderData)
	resp.Diagnostics.Append(diags...)
	r.client = client
}

// ValidateConfig checks the zones, see validateOcrZone.
func (r *ocrTemplateResource) ValidateConfig(ctx context.Context, req resource.ValidateConfigRequest, resp *resource.ValidateConfigResponse) {
	// The list and its elements can be unknown, e.g. with a for expression.
	var zones types.List
	resp.Diagnostics.Append(req.Config.GetAttribute(ctx, path.Root("zones"), &zones)...)
	for i, v := range zones.Elements() {
		object, ok := v.(types.Object)
		if !ok || !wfIsSet(object) {
			continue
		}
		var zone ocrZoneModel
		p := path.Root("zones").AtListIndex(i)
		resp.Diagnostics.Append(req.Config.GetAttribute(ctx, p, &zone)...)
		resp.Diagnostics.Append(validateOcrZone(zone, p)...)
	}
}

// getOcrTemplate reads an OCR template with its full permissions.
func getOcrTemplate(ctx context.Context, c *api.Client, id int64) (*api.OcrTemplate, error) {
	var t api.OcrTemplate
	if err := c.Get(ctx, objectPath(api.OcrTemplatesPath, id), api.FullPerms(), &t); err != nil {
		return nil, err
	}
	return &t, nil
}

func (r *ocrTemplateResource) Create(ctx context.Context, req resource.CreateRequest, resp *resource.CreateResponse) {
	var plan ocrTemplateModel
	resp.Diagnostics.Append(req.Plan.Get(ctx, &plan)...)
	if resp.Diagnostics.HasError() {
		return
	}

	body, diags := plan.toRequest(ctx)
	resp.Diagnostics.Append(diags...)
	if resp.Diagnostics.HasError() {
		return
	}

	var created api.OcrTemplate
	if err := r.client.Post(ctx, api.OcrTemplatesPath, body, &created); err != nil {
		resp.Diagnostics.AddError("Error creating OCR template", fmt.Sprintf("Could not create OCR template %q: %s", plan.Name.ValueString(), err))
		return
	}
	// Record the ID first, so the template is tracked (as tainted) if reading
	// it back fails.
	resp.Diagnostics.Append(resp.State.SetAttribute(ctx, path.Root("id"), created.ID)...)

	// The create response has no permissions; read the template back with them.
	template, err := getOcrTemplate(ctx, r.client, created.ID)
	if err != nil {
		resp.Diagnostics.AddError("Error reading OCR template", fmt.Sprintf("Could not read OCR template %d after creating it: %s", created.ID, err))
		return
	}
	resp.Diagnostics.Append(plan.fromAPI(ctx, *template)...)
	if resp.Diagnostics.HasError() {
		return
	}
	resp.Diagnostics.Append(resp.State.Set(ctx, plan)...)
	resp.Diagnostics.Append(setIdentity(ctx, resp.State, resp.Identity)...)
}

func (r *ocrTemplateResource) Read(ctx context.Context, req resource.ReadRequest, resp *resource.ReadResponse) {
	var state ocrTemplateModel
	resp.Diagnostics.Append(req.State.Get(ctx, &state)...)
	if resp.Diagnostics.HasError() {
		return
	}

	id := state.ID.ValueInt64()
	template, err := getOcrTemplate(ctx, r.client, id)
	if api.IsNotFound(err) {
		resp.State.RemoveResource(ctx)
		return
	}
	if err != nil {
		resp.Diagnostics.AddError("Error reading OCR template", fmt.Sprintf("Could not read OCR template %d: %s", id, err))
		return
	}
	resp.Diagnostics.Append(state.fromAPI(ctx, *template)...)
	if resp.Diagnostics.HasError() {
		return
	}
	resp.Diagnostics.Append(resp.State.Set(ctx, state)...)
	resp.Diagnostics.Append(setIdentity(ctx, resp.State, resp.Identity)...)
}

func (r *ocrTemplateResource) Update(ctx context.Context, req resource.UpdateRequest, resp *resource.UpdateResponse) {
	var plan, state ocrTemplateModel
	resp.Diagnostics.Append(req.Plan.Get(ctx, &plan)...)
	resp.Diagnostics.Append(req.State.Get(ctx, &state)...)
	if resp.Diagnostics.HasError() {
		return
	}

	body, diags := plan.toRequest(ctx)
	resp.Diagnostics.Append(diags...)
	if resp.Diagnostics.HasError() {
		return
	}

	id := state.ID.ValueInt64()
	if err := r.client.Patch(ctx, objectPath(api.OcrTemplatesPath, id), body, nil); err != nil {
		resp.Diagnostics.AddError("Error updating OCR template", fmt.Sprintf("Could not update OCR template %d: %s", id, err))
		return
	}

	template, err := getOcrTemplate(ctx, r.client, id)
	if err != nil {
		resp.Diagnostics.AddError("Error reading OCR template", fmt.Sprintf("Could not read OCR template %d after updating it: %s", id, err))
		return
	}
	resp.Diagnostics.Append(plan.fromAPI(ctx, *template)...)
	if resp.Diagnostics.HasError() {
		return
	}
	resp.Diagnostics.Append(resp.State.Set(ctx, plan)...)
	resp.Diagnostics.Append(setIdentity(ctx, resp.State, resp.Identity)...)
}

func (r *ocrTemplateResource) Delete(ctx context.Context, req resource.DeleteRequest, resp *resource.DeleteResponse) {
	var state ocrTemplateModel
	resp.Diagnostics.Append(req.State.Get(ctx, &state)...)
	if resp.Diagnostics.HasError() {
		return
	}

	id := state.ID.ValueInt64()
	if err := r.client.Delete(ctx, objectPath(api.OcrTemplatesPath, id)); err != nil && !api.IsNotFound(err) {
		resp.Diagnostics.AddError("Error deleting OCR template", fmt.Sprintf("Could not delete OCR template %d: %s", id, err))
	}
}
