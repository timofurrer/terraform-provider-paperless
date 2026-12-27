// Copyright Timo Furrer 2026
// SPDX-License-Identifier: MPL-2.0

package provider

import (
	"github.com/hashicorp/terraform-plugin-framework/attr"
	"github.com/hashicorp/terraform-plugin-framework/types"
	"github.com/timofurrer/terraform-provider-paperless/internal/api"
)

// customFieldDataTypes are the data types of custom fields (DataTypeEnum in
// the schema). Unlike other enums they are strings in the API, used as is.
var customFieldDataTypes = []string{
	"string", "longtext", "url", "date", "boolean", "integer", "float",
	api.CustomFieldTypeMonetary, "documentlink", api.CustomFieldTypeSelect,
}

// customFieldModel is the model of the paperless_custom_field resource and
// data source.
type customFieldModel struct {
	ID              types.Int64  `tfsdk:"id"`
	Name            types.String `tfsdk:"name"`
	DataType        types.String `tfsdk:"data_type"`
	SelectOptions   types.List   `tfsdk:"select_options"`
	DefaultCurrency types.String `tfsdk:"default_currency"`
}

// customFieldOption is an element of select_options.
type customFieldOption struct {
	ID    types.String
	Label types.String
}

var customFieldOptionType = types.ObjectType{AttrTypes: map[string]attr.Type{
	"id":    types.StringType,
	"label": types.StringType,
}}

// customFieldOptions returns the elements of select_options; none for a null
// list. ok is false when the list or one of its elements is not known yet.
// The ID and label of a returned option may still be unknown.
func customFieldOptions(list types.List) (options []customFieldOption, ok bool) {
	if list.IsUnknown() {
		return nil, false
	}
	for _, e := range list.Elements() {
		object, isObject := e.(types.Object)
		if !isObject || object.IsNull() || object.IsUnknown() {
			return nil, false
		}
		id, _ := object.Attributes()["id"].(types.String)
		label, _ := object.Attributes()["label"].(types.String)
		options = append(options, customFieldOption{ID: id, Label: label})
	}
	return options, true
}

func customFieldOptionsValue(options []customFieldOption) types.List {
	elems := make([]attr.Value, 0, len(options))
	for _, o := range options {
		elems = append(elems, types.ObjectValueMust(customFieldOptionType.AttrTypes, map[string]attr.Value{
			"id":    o.ID,
			"label": o.Label,
		}))
	}
	return types.ListValueMust(customFieldOptionType, elems)
}

// keepCustomFieldOptionIDs gives options without an ID (null) the ID of the
// prior option with the same label. Options without such a prior option get an
// unknown ID, for the server to generate.
//
// Documents store the option's ID, so an option must keep it when options are
// added, removed or reordered around it: see api.CustomFieldSelectOption.
func keepCustomFieldOptionIDs(options, prior []customFieldOption) []customFieldOption {
	taken := map[string]bool{}
	for _, o := range options {
		if !o.ID.IsNull() && !o.ID.IsUnknown() {
			taken[o.ID.ValueString()] = true
		}
	}

	out := make([]customFieldOption, 0, len(options))
	for _, o := range options {
		if o.ID.IsNull() {
			o.ID = types.StringUnknown()
			for _, p := range prior {
				if !taken[p.ID.ValueString()] && !o.Label.IsUnknown() && o.Label.Equal(p.Label) {
					o.ID = p.ID
					taken[p.ID.ValueString()] = true
					break
				}
			}
		}
		out = append(out, o)
	}
	return out
}

// removedCustomFieldOptions returns the prior options whose ID is not among
// options. It returns none while an ID or label is unknown because of the
// configuration, as the option may turn out to be kept.
func removedCustomFieldOptions(config, planned, prior []customFieldOption) []customFieldOption {
	ids := map[string]bool{}
	for i, o := range planned {
		if config[i].ID.IsUnknown() || config[i].Label.IsUnknown() {
			return nil
		}
		ids[o.ID.ValueString()] = true
	}
	var removed []customFieldOption
	for _, p := range prior {
		if !ids[p.ID.ValueString()] {
			removed = append(removed, p)
		}
	}
	return removed
}

// toRequest converts the model into the request body for creating or updating
// the custom field. prior are the options in the state, none on creation.
func (m customFieldModel) toRequest(prior []customFieldOption) api.CustomFieldRequest {
	req := api.CustomFieldRequest{
		Name:     m.Name.ValueString(),
		DataType: m.DataType.ValueString(),
	}
	switch req.DataType {
	case api.CustomFieldTypeMonetary:
		req.ExtraData = &api.CustomFieldExtraData{DefaultCurrency: m.DefaultCurrency.ValueStringPointer()}
	case api.CustomFieldTypeSelect:
		req.ExtraData = &api.CustomFieldExtraData{}
		// Everything but computed IDs is known when applying. Look those up
		// again: a label that was unknown in the plan may be an existing one.
		options, _ := customFieldOptions(m.SelectOptions)
		for i := range options {
			if options[i].ID.IsUnknown() {
				options[i].ID = types.StringNull()
			}
		}
		for _, o := range keepCustomFieldOptionIDs(options, prior) {
			req.ExtraData.SelectOptions = append(req.ExtraData.SelectOptions, api.CustomFieldSelectOption{
				ID:    o.ID.ValueString(),
				Label: o.Label.ValueString(),
			})
		}
	}
	return req
}

// fromCustomField sets the model from a custom field returned by the API.
// Extra data that does not belong to the data type is ignored: fields can have
// leftovers, e.g. after their type was changed through the API.
func (m *customFieldModel) fromCustomField(f api.CustomField) {
	m.ID = types.Int64Value(f.ID)
	m.Name = types.StringValue(f.Name)
	m.DataType = types.StringValue(f.DataType)
	m.SelectOptions = types.ListNull(customFieldOptionType)
	m.DefaultCurrency = types.StringNull()

	extra := api.CustomFieldExtraData{}
	if f.ExtraData != nil {
		extra = *f.ExtraData
	}
	switch f.DataType {
	case api.CustomFieldTypeMonetary:
		// The API also accepts an empty string for no currency.
		if extra.DefaultCurrency != nil && *extra.DefaultCurrency != "" {
			m.DefaultCurrency = types.StringValue(*extra.DefaultCurrency)
		}
	case api.CustomFieldTypeSelect:
		options := make([]customFieldOption, 0, len(extra.SelectOptions))
		for _, o := range extra.SelectOptions {
			options = append(options, customFieldOption{ID: types.StringValue(o.ID), Label: types.StringValue(o.Label)})
		}
		m.SelectOptions = customFieldOptionsValue(options)
	}
}
