// Copyright Timo Furrer 2026
// SPDX-License-Identifier: MPL-2.0

package api

import (
	"encoding/json"
	"testing"
)

func TestCustomFieldRequestJSON(t *testing.T) {
	eur := "EUR"
	for name, tc := range map[string]struct {
		req  CustomFieldRequest
		want string
	}{
		"no extra data": {
			CustomFieldRequest{Name: "Due", DataType: "date"},
			`{"name":"Due","data_type":"date","extra_data":null}`,
		},
		"monetary without currency": {
			CustomFieldRequest{Name: "Total", DataType: CustomFieldTypeMonetary, ExtraData: &CustomFieldExtraData{}},
			`{"name":"Total","data_type":"monetary","extra_data":{}}`,
		},
		"monetary with currency": {
			CustomFieldRequest{Name: "Total", DataType: CustomFieldTypeMonetary, ExtraData: &CustomFieldExtraData{DefaultCurrency: &eur}},
			`{"name":"Total","data_type":"monetary","extra_data":{"default_currency":"EUR"}}`,
		},
		"select": {
			CustomFieldRequest{Name: "Status", DataType: CustomFieldTypeSelect, ExtraData: &CustomFieldExtraData{
				SelectOptions: []CustomFieldSelectOption{{ID: "abc", Label: "Open"}, {Label: "Paid"}},
			}},
			`{"name":"Status","data_type":"select","extra_data":{"select_options":[{"id":"abc","label":"Open"},{"label":"Paid"}]}}`,
		},
	} {
		t.Run(name, func(t *testing.T) {
			b, err := json.Marshal(tc.req)
			if err != nil {
				t.Fatal(err)
			}
			if string(b) != tc.want {
				t.Errorf("request JSON:\n got %s\nwant %s", b, tc.want)
			}
		})
	}
}
