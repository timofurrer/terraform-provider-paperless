// Copyright Timo Furrer 2026
// SPDX-License-Identifier: MPL-2.0

package provider

import (
	"slices"
	"testing"

	"github.com/hashicorp/terraform-plugin-framework/datasource"
	"github.com/hashicorp/terraform-plugin-framework/resource"
	"github.com/hashicorp/terraform-plugin-framework/types"
	"github.com/timofurrer/terraform-provider-paperless/internal/api"
)

func TestCustomFieldSchemas(t *testing.T) {
	var rresp resource.SchemaResponse
	NewCustomFieldResource().Schema(t.Context(), resource.SchemaRequest{}, &rresp)
	if diags := rresp.Schema.ValidateImplementation(t.Context()); diags.HasError() {
		t.Fatal(diags)
	}
	for _, d := range []datasource.DataSource{NewCustomFieldDataSource(), NewCustomFieldsDataSource()} {
		var dresp datasource.SchemaResponse
		d.Schema(t.Context(), datasource.SchemaRequest{}, &dresp)
		if diags := dresp.Schema.ValidateImplementation(t.Context()); diags.HasError() {
			t.Fatal(diags)
		}
	}
	// The data sources return every attribute of the resource.
	attrs := customFieldDataSourceAttributes()
	for name := range rresp.Schema.Attributes {
		if _, ok := attrs[name]; !ok {
			t.Errorf("data source lacks resource attribute %q", name)
		}
	}
}

func TestKeepCustomFieldOptionIDs(t *testing.T) {
	str, null, unknown := types.StringValue, types.StringNull(), types.StringUnknown()
	prior := []customFieldOption{{str("1"), str("Open")}, {str("2"), str("Paid")}}

	for name, tc := range map[string]struct {
		config, prior []customFieldOption
		want          []types.String
		removed       []string
	}{
		"new field": {
			config: []customFieldOption{{null, str("Open")}, {str("own"), str("Paid")}},
			want:   []types.String{unknown, str("own")},
		},
		"unchanged": {
			config: []customFieldOption{{null, str("Open")}, {null, str("Paid")}},
			prior:  prior,
			want:   []types.String{str("1"), str("2")},
		},
		"reordered with a new option first": {
			config: []customFieldOption{{null, str("New")}, {null, str("Paid")}, {null, str("Open")}},
			prior:  prior,
			want:   []types.String{unknown, str("2"), str("1")},
		},
		"renamed by ID": {
			config: []customFieldOption{{null, str("Open")}, {str("2"), str("Settled")}},
			prior:  prior,
			want:   []types.String{str("1"), str("2")},
		},
		"renamed without ID": {
			config:  []customFieldOption{{null, str("Open")}, {null, str("Settled")}},
			prior:   prior,
			want:    []types.String{str("1"), unknown},
			removed: []string{"2"},
		},
		"ID changed": {
			config:  []customFieldOption{{null, str("Open")}, {str("own"), str("Paid")}},
			prior:   prior,
			want:    []types.String{str("1"), str("own")},
			removed: []string{"2"},
		},
		// The ID set explicitly further down is not given to the first option.
		"labels swapped by ID": {
			config: []customFieldOption{{null, str("Paid")}, {str("2"), str("Open")}},
			prior:  prior,
			want:   []types.String{unknown, str("2")}, removed: []string{"1"},
		},
		"same label twice": {
			config: []customFieldOption{{null, str("A")}, {null, str("A")}, {null, str("A")}},
			prior:  []customFieldOption{{str("1"), str("A")}, {str("2"), str("A")}},
			want:   []types.String{str("1"), str("2"), unknown},
		},
		// Not reported as removed: the label may turn out to be "Paid".
		"unknown label": {
			config: []customFieldOption{{null, str("Open")}, {null, unknown}},
			prior:  prior,
			want:   []types.String{str("1"), unknown},
		},
		"unknown ID": {
			config: []customFieldOption{{null, str("Open")}, {unknown, str("Paid")}},
			prior:  prior,
			want:   []types.String{str("1"), unknown},
		},
	} {
		t.Run(name, func(t *testing.T) {
			planned := keepCustomFieldOptionIDs(tc.config, tc.prior)
			got := make([]types.String, 0, len(planned))
			for i, o := range planned {
				got = append(got, o.ID)
				if !o.Label.Equal(tc.config[i].Label) {
					t.Errorf("label %d changed from %s to %s", i, tc.config[i].Label, o.Label)
				}
			}
			if !slices.EqualFunc(got, tc.want, func(a, b types.String) bool { return a.Equal(b) }) {
				t.Errorf("IDs = %v, want %v", got, tc.want)
			}
			var removed []string
			for _, o := range removedCustomFieldOptions(tc.config, planned, tc.prior) {
				removed = append(removed, o.ID.ValueString())
			}
			if !slices.Equal(removed, tc.removed) {
				t.Errorf("removed = %v, want %v", removed, tc.removed)
			}
		})
	}
}

// A label that was unknown in the plan is matched when applying.
func TestCustomFieldToRequest_labelKnownAfterPlan(t *testing.T) {
	str := types.StringValue
	m := customFieldModel{
		Name:     str("Status"),
		DataType: str(api.CustomFieldTypeSelect),
		SelectOptions: customFieldOptionsValue([]customFieldOption{
			{types.StringUnknown(), str("Paid")}, {types.StringUnknown(), str("New")},
		}),
	}
	got := m.toRequest([]customFieldOption{{str("1"), str("Open")}, {str("2"), str("Paid")}}).ExtraData.SelectOptions
	want := []api.CustomFieldSelectOption{{ID: "2", Label: "Paid"}, {Label: "New"}}
	if !slices.Equal(got, want) {
		t.Errorf("options = %v, want %v", got, want)
	}
}

func TestCustomFieldFromAPI_extraData(t *testing.T) {
	empty, eur := "", "EUR"
	for name, tc := range map[string]struct {
		field        api.CustomField
		wantCurrency types.String
	}{
		"no extra data":            {api.CustomField{DataType: "monetary"}, types.StringNull()},
		"empty currency":           {api.CustomField{DataType: "monetary", ExtraData: &api.CustomFieldExtraData{DefaultCurrency: &empty}}, types.StringNull()},
		"currency":                 {api.CustomField{DataType: "monetary", ExtraData: &api.CustomFieldExtraData{DefaultCurrency: &eur}}, types.StringValue(eur)},
		"leftover of another type": {api.CustomField{DataType: "string", ExtraData: &api.CustomFieldExtraData{DefaultCurrency: &eur, SelectOptions: []api.CustomFieldSelectOption{{ID: "1"}}}}, types.StringNull()},
	} {
		t.Run(name, func(t *testing.T) {
			var m customFieldModel
			m.fromCustomField(tc.field)
			if !m.DefaultCurrency.Equal(tc.wantCurrency) {
				t.Errorf("default_currency = %s, want %s", m.DefaultCurrency, tc.wantCurrency)
			}
			if !m.SelectOptions.IsNull() {
				t.Errorf("select_options = %s, want null", m.SelectOptions)
			}
		})
	}
}
