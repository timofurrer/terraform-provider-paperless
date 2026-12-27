// Copyright Timo Furrer 2026
// SPDX-License-Identifier: MPL-2.0

package provider

import (
	"cmp"
	"context"
	"fmt"
	"slices"

	"github.com/hashicorp/terraform-plugin-framework/diag"
	"github.com/hashicorp/terraform-plugin-framework/path"
	"github.com/hashicorp/terraform-plugin-framework/types"
	"github.com/timofurrer/terraform-provider-paperless/internal/api"
)

const (
	ocrZoneTargetCustomField = "custom_field"
	ocrZoneTransformDate     = "date"
	ocrZoneFirstPage         = 1
)

// ocrZoneTargets are the fields a zone can fill (OcrTemplateZone.TargetType).
var ocrZoneTargets = []string{ocrZoneTargetCustomField, "title", "asn", "created"}

// ocrZoneTransforms are the ways to process the text of a zone
// (OcrTemplateZone.TransformType).
var ocrZoneTransforms = []string{
	"none", "strip", "uppercase", "lowercase", "numeric", "strip_punctuation", ocrZoneTransformDate, "qr_code",
}

// ocrTemplateModel is the paperless_ocr_template resource.
type ocrTemplateModel struct {
	ID                types.Int64    `tfsdk:"id"`
	Name              types.String   `tfsdk:"name"`
	Match             types.String   `tfsdk:"match"`
	MatchingAlgorithm types.String   `tfsdk:"matching_algorithm"`
	IsInsensitive     types.Bool     `tfsdk:"is_insensitive"`
	Enabled           types.Bool     `tfsdk:"enabled"`
	SourceWidth       types.Int64    `tfsdk:"source_width"`
	SourceHeight      types.Int64    `tfsdk:"source_height"`
	Zones             []ocrZoneModel `tfsdk:"zones"`
	CombineFormats    types.Map      `tfsdk:"combine_formats"`
	ownerPermissionsModel
}

type ocrZoneModel struct {
	Name             types.String `tfsdk:"name"`
	Target           types.String `tfsdk:"target"`
	CustomField      types.Int64  `tfsdk:"custom_field"`
	Page             types.Int64  `tfsdk:"page"`
	X                types.Int64  `tfsdk:"x"`
	Y                types.Int64  `tfsdk:"y"`
	Width            types.Int64  `tfsdk:"width"`
	Height           types.Int64  `tfsdk:"height"`
	ZoneSourceWidth  types.Int64  `tfsdk:"zone_source_width"`
	ZoneSourceHeight types.Int64  `tfsdk:"zone_source_height"`
	OcrLanguage      types.String `tfsdk:"ocr_language"`
	Transform        types.String `tfsdk:"transform"`
	DateFormat       types.String `tfsdk:"date_format"`
	ValidationRegex  types.String `tfsdk:"validation_regex"`
}

// toRequest converts the model into the request body for creating or updating
// the template. The order of the zones is their position in the list.
func (m ocrTemplateModel) toRequest(ctx context.Context) (api.OcrTemplateRequest, diag.Diagnostics) {
	var diags diag.Diagnostics

	algorithm, d := workflowTriggerMatchingAlgorithmEnum.ToAPI(m.MatchingAlgorithm)
	diags.Append(d...)
	ownership, d := m.toAPI(ctx)
	diags.Append(d...)
	formats := map[string]string{}
	if wfIsSet(m.CombineFormats) {
		diags.Append(m.CombineFormats.ElementsAs(ctx, &formats, false)...)
	}

	zones := make([]api.OcrTemplateZone, len(m.Zones))
	for i, z := range m.Zones {
		zones[i] = api.OcrTemplateZone{
			Name:             z.Name.ValueString(),
			Target:           z.Target.ValueString(),
			CustomField:      z.CustomField.ValueInt64Pointer(),
			Page:             z.Page.ValueInt64Pointer(),
			X:                z.X.ValueInt64(),
			Y:                z.Y.ValueInt64(),
			Width:            z.Width.ValueInt64(),
			Height:           z.Height.ValueInt64(),
			OcrLanguage:      z.OcrLanguage.ValueString(),
			Transform:        z.Transform.ValueString(),
			DateFormat:       z.DateFormat.ValueString(),
			ValidationRegex:  z.ValidationRegex.ValueString(),
			Order:            int64(i),
			ZoneSourceWidth:  z.ZoneSourceWidth.ValueInt64Pointer(),
			ZoneSourceHeight: z.ZoneSourceHeight.ValueInt64Pointer(),
		}
	}

	return api.OcrTemplateRequest{
		Name:              m.Name.ValueString(),
		Match:             m.Match.ValueString(),
		MatchingAlgorithm: algorithm,
		IsInsensitive:     m.IsInsensitive.ValueBool(),
		SourceWidth:       m.SourceWidth.ValueInt64(),
		SourceHeight:      m.SourceHeight.ValueInt64(),
		Enabled:           m.Enabled.ValueBool(),
		CombineFormats:    formats,
		Zones:             zones,
		OwnershipRequest:  ownership,
	}, diags
}

// fromAPI sets the model from a template read with ?full_perms=true. The current
// values of the model are the prior ones (from the plan or state).
func (m *ocrTemplateModel) fromAPI(ctx context.Context, t api.OcrTemplate) diag.Diagnostics {
	var diags diag.Diagnostics

	algorithm, d := workflowTriggerMatchingAlgorithmEnum.FromAPI(t.MatchingAlgorithm)
	diags.Append(d...)
	m.ID = types.Int64Value(t.ID)
	m.Name = types.StringValue(t.Name)
	m.Match = types.StringValue(t.Match)
	m.MatchingAlgorithm = algorithm
	m.IsInsensitive = types.BoolValue(t.IsInsensitive)
	m.Enabled = types.BoolValue(t.Enabled)
	m.SourceWidth = types.Int64Value(t.SourceWidth)
	m.SourceHeight = types.Int64Value(t.SourceHeight)
	m.CombineFormats = wfNestedStringMap(t.CombineFormats, m.CombineFormats)

	// Zones with the same order run in the order they were created.
	zones := slices.Clone(t.Zones)
	slices.SortFunc(zones, func(a, b api.OcrTemplateZone) int {
		return cmp.Or(cmp.Compare(a.Order, b.Order), cmp.Compare(a.ID, b.ID))
	})
	m.Zones = make([]ocrZoneModel, len(zones))
	for i, z := range zones {
		page := int64(ocrZoneFirstPage)
		if z.Page != nil {
			page = *z.Page
		}
		m.Zones[i] = ocrZoneModel{
			Name:             types.StringValue(z.Name),
			Target:           types.StringValue(z.Target),
			CustomField:      types.Int64PointerValue(z.CustomField),
			Page:             types.Int64Value(page),
			X:                types.Int64Value(z.X),
			Y:                types.Int64Value(z.Y),
			Width:            types.Int64Value(z.Width),
			Height:           types.Int64Value(z.Height),
			ZoneSourceWidth:  ocrZoneSource(z.ZoneSourceWidth),
			ZoneSourceHeight: ocrZoneSource(z.ZoneSourceHeight),
			OcrLanguage:      types.StringValue(z.OcrLanguage),
			Transform:        types.StringValue(z.Transform),
			DateFormat:       types.StringValue(z.DateFormat),
			ValidationRegex:  types.StringValue(z.ValidationRegex),
		}
	}
	diags.Append(m.ownerPermissionsModel.fromAPI(ctx, t.Ownership, m.ownerPermissionsModel)...)
	return diags
}

// ocrZoneSource converts the source size of a zone. The API also stores 0,
// which means the same as null: the size of the template.
func ocrZoneSource(v *int64) types.Int64 {
	if v == nil || *v == 0 {
		return types.Int64Null()
	}
	return types.Int64Value(*v)
}

// validateOcrZone checks that the attributes of a zone fit together. The server
// accepts a zone without a custom field and a date format without the date
// transform, although they have no effect. It checks the rest: unique zone
// names, the size of the zones, the date format, the regular expression and the
// keys of combine_formats.
func validateOcrZone(z ocrZoneModel, p path.Path) diag.Diagnostics {
	var diags diag.Diagnostics

	// Null is the default, custom_field.
	isCustomField := z.Target.IsNull() || z.Target.ValueString() == ocrZoneTargetCustomField
	if !z.Target.IsUnknown() && isCustomField && z.CustomField.IsNull() {
		diags.AddAttributeError(p.AtName("custom_field"), "Missing custom field",
			fmt.Sprintf("The zone needs a `custom_field` to write its value to, or another `target`: %s.", workflowMarkdownList(ocrZoneTargets[1:])))
	}
	if !z.Target.IsUnknown() && !isCustomField && !z.CustomField.IsNull() {
		diags.AddAttributeError(p.AtName("custom_field"), "Custom field not used",
			fmt.Sprintf("`custom_field` is only used with `target = %q`.", ocrZoneTargetCustomField))
	}
	if !z.Transform.IsUnknown() && z.Transform.ValueString() != ocrZoneTransformDate &&
		!z.DateFormat.IsUnknown() && z.DateFormat.ValueString() != "" {
		diags.AddAttributeError(p.AtName("date_format"), "Date format not used",
			fmt.Sprintf("`date_format` is only used with `transform = %q`.", ocrZoneTransformDate))
	}
	return diags
}
