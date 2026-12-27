// Copyright Timo Furrer 2026
// SPDX-License-Identifier: MPL-2.0

package provider

import (
	"fmt"
	"strconv"
	"strings"
	"testing"

	tfresource "github.com/hashicorp/terraform-plugin-testing/helper/resource"
	"github.com/timofurrer/terraform-provider-paperless/internal/api"
)

// TestAccCustomFieldDataSource looks up custom fields created outside of
// Terraform, one by one and all together. Two of the names differ only in
// case.
func TestAccCustomFieldDataSource(t *testing.T) {
	c := testAccClient(t)
	name := testAccName(t, "field")
	upper := strings.ToUpper(name)
	eur := "EUR"
	status := testAccCustomFieldCreate(t, c, api.CustomFieldRequest{
		Name: name, DataType: api.CustomFieldTypeSelect, ExtraData: &api.CustomFieldExtraData{
			SelectOptions: []api.CustomFieldSelectOption{{Label: "Open"}, {ID: "paid", Label: "Paid"}},
		},
	})
	total := testAccCustomFieldCreate(t, c, api.CustomFieldRequest{
		Name: upper, DataType: api.CustomFieldTypeMonetary, ExtraData: &api.CustomFieldExtraData{DefaultCurrency: &eur},
	})

	statusAttrs := map[string]string{
		"id":                     strconv.FormatInt(status.ID, 10),
		"name":                   name,
		"data_type":              "select",
		"select_options.#":       "2",
		"select_options.0.id":    status.ExtraData.SelectOptions[0].ID,
		"select_options.0.label": "Open",
		"select_options.1.id":    "paid",
		"select_options.1.label": "Paid",
	}
	totalAttrs := map[string]string{
		"id":               strconv.FormatInt(total.ID, 10),
		"name":             upper,
		"data_type":        "monetary",
		"default_currency": "EUR",
	}
	var checks []tfresource.TestCheckFunc
	for ds, attrs := range map[string]map[string]string{"status": statusAttrs, "total": totalAttrs} {
		checks = append(checks, tfresource.TestCheckTypeSetElemNestedAttrs("data.paperless_custom_fields.all", "custom_fields.*", attrs))
		for k, v := range attrs {
			checks = append(checks, tfresource.TestCheckResourceAttr("data.paperless_custom_field."+ds, k, v))
		}
	}

	tfresource.ParallelTest(t, tfresource.TestCase{
		PreCheck:                 func() { testAccPreCheck(t) },
		ProtoV6ProviderFactories: testAccProtoV6ProviderFactories,
		Steps: []tfresource.TestStep{
			{
				Config: testAccProviderConfig + fmt.Sprintf(`
data "paperless_custom_field" "status" {
  name = %q
}

data "paperless_custom_field" "total" {
  name = %q
}

data "paperless_custom_fields" "all" {}
`, name, upper),
				Check: tfresource.ComposeAggregateTestCheckFunc(checks...),
			},
			{
				Config:      testAccProviderConfig + fmt.Sprintf("data \"paperless_custom_field\" \"none\" {\n  name = \"%s-none\"\n}\n", name),
				ExpectError: testAccTagErrorRegexp(fmt.Sprintf("No custom field named %q found", name+"-none")),
			},
		},
	})
}
