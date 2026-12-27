// Copyright Timo Furrer 2026
// SPDX-License-Identifier: MPL-2.0

package provider

import (
	"encoding/json"
	"fmt"
	"reflect"
	"strconv"
	"strings"
	"testing"

	"github.com/hashicorp/terraform-plugin-framework/attr"
	"github.com/hashicorp/terraform-plugin-framework/path"
	"github.com/hashicorp/terraform-plugin-framework/types"
	"github.com/hashicorp/terraform-plugin-testing/helper/resource"
	"github.com/hashicorp/terraform-plugin-testing/knownvalue"
	"github.com/hashicorp/terraform-plugin-testing/plancheck"
	"github.com/hashicorp/terraform-plugin-testing/statecheck"
	"github.com/hashicorp/terraform-plugin-testing/terraform"
	"github.com/timofurrer/terraform-provider-paperless/internal/api"
)

func TestCustomFieldValueToAPI(t *testing.T) {
	options := &api.CustomFieldExtraData{SelectOptions: []api.CustomFieldSelectOption{{ID: "open", Label: "Open"}}}
	for _, tc := range []struct {
		dataType, value string
		want            string // JSON
		err             string
	}{
		{"string", "true", `"true"`, ""},
		{"string", strings.Repeat("ü", 128), `"` + strings.Repeat("ü", 128) + `"`, ""},
		{"string", strings.Repeat("x", 129), "", "at most 128"},
		{"longtext", strings.Repeat("x", 129), `"` + strings.Repeat("x", 129) + `"`, ""},
		{"url", "https://example.com/?a=1", `"https://example.com/?a=1"`, ""},
		{"url", "https://example.com/" + strings.Repeat("x", 200), "", "at most 200"},
		{"date", "2026-01-31", `"2026-01-31"`, ""},
		{"date", "31.01.2026", "", "YYYY-MM-DD"},
		{"date", "2026-02-30", "", "YYYY-MM-DD"},
		{"boolean", "true", "true", ""},
		{"boolean", "false", "false", ""},
		{"boolean", "yes", "", "true or false"},
		{"integer", "-7", "-7", ""},
		{"integer", "2147483648", "", "whole number"},
		{"integer", "1.5", "", "whole number"},
		{"integer", "+7", "", "whole number"},
		{"integer", "007", "", "whole number"},
		{"float", "1.50", "1.50", ""},
		{"float", "NaN", "", "must be a number"},
		{"float", "0x10", "", "must be a number"},
		{"monetary", "12.3", `"12.3"`, ""},
		{"monetary", "EUR-12.30", `"EUR-12.30"`, ""},
		{"monetary", "EUR12", "", "must be an amount"},
		{"monetary", "eur12.30", "", "must be an amount"},
		{"monetary", "12.345", "", "must be an amount"},
		{"documentlink", "[1, 2]", "[1,2]", ""},
		{"documentlink", "1", "", "JSON list"},
		{"documentlink", "[]", "", "JSON list"},
		{"select", "open", `"open"`, ""},
		{"select", "Open", "", `the ID of this option is "open"`},
		{"select", "paid", "", "one of the select options"},
		{"future", "x", "", "does not know the data type"},
	} {
		got, err := customFieldValueToAPI(api.CustomField{DataType: tc.dataType, ExtraData: options}, tc.value)
		switch {
		case tc.err != "":
			if err == nil || !strings.Contains(err.Error(), tc.err) {
				t.Errorf("%s %q: error = %v, want %q", tc.dataType, tc.value, err, tc.err)
			}
		case err != nil:
			t.Errorf("%s %q: %s", tc.dataType, tc.value, err)
		case string(got) != tc.want:
			t.Errorf("%s %q = %s, want %s", tc.dataType, tc.value, got, tc.want)
		}
	}
}

// Every data type of the resource can have a value.
func TestCustomFieldValueToAPI_allDataTypes(t *testing.T) {
	for _, dataType := range customFieldDataTypes {
		if _, err := customFieldValueToAPI(api.CustomField{DataType: dataType}, "x"); err != nil && strings.Contains(err.Error(), "does not know") {
			t.Errorf("%s: %s", dataType, err)
		}
	}
}

func TestWorkflowCustomFieldValuesFromAPI(t *testing.T) {
	strs := func(kv ...string) types.Map {
		elems := map[string]attr.Value{}
		for i := 0; i < len(kv); i += 2 {
			elems[kv[i]] = types.StringValue(kv[i+1])
		}
		return types.MapValueMust(types.StringType, elems)
	}
	null := types.MapNull(types.StringType)
	for name, tc := range map[string]struct {
		json        string
		prior, want types.Map
	}{
		"empty":                          {`{}`, null, null},
		"explicitly empty":               {`{}`, strs(), strs()},
		"removed outside":                {`{}`, strs("1", "a"), null},
		"types":                          {`{"1": "a", "2": false, "3": [1, 2]}`, null, strs("1", "a", "2", "false", "3", "[1,2]")},
		"no value or not assigned":       {`{"1": null, "2": "", "9": "x"}`, null, null},
		"same value written differently": {`{"1": 1.5, "2": [1,2]}`, strs("1", "1.50", "2", "[1, 2]"), strs("1", "1.50", "2", "[1, 2]")},
		"changed":                        {`{"1": 2.5}`, strs("1", "1.50"), strs("1", "2.5")},
		// Text is compared as is.
		"text that looks like a number": {`{"1": "1.5"}`, strs("1", "1.50"), strs("1", "1.5")},
	} {
		t.Run(name, func(t *testing.T) {
			var values map[string]json.RawMessage
			if err := json.Unmarshal([]byte(tc.json), &values); err != nil {
				t.Fatal(err)
			}
			if got := workflowCustomFieldValuesFromAPI(values, []int64{1, 2, 3}, tc.prior); !got.Equal(tc.want) {
				t.Errorf("got %s, want %s", got, tc.want)
			}
		})
	}
}

func TestValidateWorkflowCustomFieldValues_unknown(t *testing.T) {
	values := types.MapValueMust(types.StringType, map[string]attr.Value{"1": types.StringValue("a")})
	for name, tc := range map[string]struct {
		fields    types.Set
		wantError bool
	}{
		"unknown fields": {types.SetUnknown(types.Int64Type), false},
		"unknown field":  {types.SetValueMust(types.Int64Type, []attr.Value{types.Int64Value(2), types.Int64Unknown()}), false},
		"assigned":       {int64SetValue([]int64{1, 2}), false},
		"not assigned":   {int64SetValue([]int64{2}), true},
		"no fields":      {types.SetNull(types.Int64Type), true},
	} {
		a := workflowActionModel{AssignCustomFields: tc.fields, AssignCustomFieldsValues: values}
		if diags := validateWorkflowCustomFieldValues(a, path.Root("action")); diags.HasError() != tc.wantError {
			t.Errorf("%s: %v", name, diags)
		}
	}
}

// testAccWorkflowValuesFields declares a custom field of every type, named
// after the type (the test framework does not support for_each).
func testAccWorkflowValuesFields(name string) string {
	var b strings.Builder
	b.WriteString(testAccProviderConfig)
	for _, dataType := range customFieldDataTypes {
		options := ""
		if dataType == api.CustomFieldTypeSelect {
			options = `select_options = [{ id = "open", label = "Open" }, { id = "paid", label = "Paid" }]`
		}
		fmt.Fprintf(&b, `
resource "paperless_custom_field" %[1]q {
  name      = "%[2]s-%[1]s"
  data_type = %[1]q
  %[3]s
}
`, dataType, name, options)
	}
	return b.String()
}

// testAccWorkflowValuesFieldIDs is an HCL list of the IDs of all these fields.
func testAccWorkflowValuesFieldIDs() string {
	return "[paperless_custom_field." + strings.Join(customFieldDataTypes, ".id, paperless_custom_field.") + ".id]"
}

// TestAccWorkflow_customFieldValues assigns a value of every type to a
// document that is added after the workflow was created.
func TestAccWorkflow_customFieldValues(t *testing.T) {
	c := testAccClient(t)
	name := testAccName(t, "wf-values")
	linked := testAccCustomFieldUploadDocument(t, c, testAccName(t, "wf-linked"))
	var id int64

	config := func(values string) string {
		return testAccWorkflowValuesFieldsConfig(name, testAccWorkflowValuesFieldIDs(), values)
	}
	allValues := fmt.Sprintf(`
      (paperless_custom_field.string.id)       = "42"
      (paperless_custom_field.longtext.id)     = "two\nlines"
      (paperless_custom_field.url.id)          = "https://example.com/"
      (paperless_custom_field.date.id)         = "2026-01-31"
      (paperless_custom_field.boolean.id)      = false
      (paperless_custom_field.integer.id)      = 7
      (paperless_custom_field.float.id)        = 1.5
      (paperless_custom_field.monetary.id)     = "EUR12.30"
      (paperless_custom_field.documentlink.id) = jsonencode([%d])
      (paperless_custom_field.select.id)       = paperless_custom_field.select.select_options[1].id
`, linked)
	want := map[string]string{
		"string": `"42"`, "longtext": `"two\nlines"`, "url": `"https://example.com/"`, "date": `"2026-01-31"`,
		"boolean": "false", "integer": "7", "float": "1.5", "monetary": `"EUR12.30"`,
		"documentlink": fmt.Sprintf("[%d]", linked), "select": `"paid"`,
	}
	expectUpdate := resource.ConfigPlanChecks{
		PreApply: []plancheck.PlanCheck{plancheck.ExpectResourceAction(testAccWorkflowAddr, plancheck.ResourceActionUpdate)},
	}
	valuesPath := workflowAttrPath("action", 0, "assign_custom_fields_values")

	resource.ParallelTest(t, resource.TestCase{
		PreCheck:                 func() { testAccPreCheck(t) },
		ProtoV6ProviderFactories: testAccProtoV6ProviderFactories,
		CheckDestroy:             testAccWorkflowCheckDestroy(t, nil),
		Steps: []resource.TestStep{
			{
				Config:            config(allValues),
				ConfigStateChecks: []statecheck.StateCheck{statecheck.ExpectKnownValue(testAccWorkflowAddr, valuesPath, knownvalue.MapSizeExact(10))},
				Check: func(s *terraform.State) error {
					var err error
					if id, err = testAccWorkflowID(s, testAccWorkflowAddr); err != nil {
						return err
					}
					document := testAccCustomFieldUploadDocument(t, c, name)
					var d struct {
						CustomFields []struct {
							Field int64           `json:"field"`
							Value json.RawMessage `json:"value"`
						} `json:"custom_fields"`
					}
					if err := c.Get(t.Context(), objectPath("/documents/", document), nil, &d); err != nil {
						return err
					}
					got := map[string]string{}
					for _, f := range d.CustomFields {
						got[strconv.FormatInt(f.Field, 10)] = string(f.Value)
					}
					wantByID := map[string]string{}
					for dataType, value := range want {
						wantByID[s.RootModule().Resources["paperless_custom_field."+dataType].Primary.ID] = value
					}
					if !reflect.DeepEqual(got, wantByID) {
						return fmt.Errorf("document has custom field values %v, want %v", got, wantByID)
					}
					return nil
				},
			},
			{ResourceName: testAccWorkflowAddr, ImportState: true, ImportStateVerify: true},
			{
				// Fewer values, one of them written differently than the
				// server returns it. The test fails if the next plan is not
				// empty.
				Config: config(`
      (paperless_custom_field.float.id)  = "2.50"
      (paperless_custom_field.string.id) = "changed"
`),
				ConfigPlanChecks: expectUpdate,
				ConfigStateChecks: []statecheck.StateCheck{
					statecheck.ExpectKnownValue(testAccWorkflowAddr, valuesPath, knownvalue.MapSizeExact(2)),
				},
			},
			{
				// A value changed outside of Terraform.
				PreConfig: func() {
					wf, err := c.GetWorkflow(t.Context(), id)
					if err != nil {
						t.Fatal(err)
					}
					for key := range wf.Actions[0].AssignCustomFieldsValues {
						wf.Actions[0].AssignCustomFieldsValues[key] = json.RawMessage(`"drift"`)
					}
					if err := c.UpdateWorkflow(t.Context(), id, *wf); err != nil {
						t.Fatal(err)
					}
				},
				Config: config(`
      (paperless_custom_field.float.id)  = "2.50"
      (paperless_custom_field.string.id) = "changed"
`),
				ConfigPlanChecks: expectUpdate,
			},
			{
				Config:            config(""),
				ConfigPlanChecks:  expectUpdate,
				ConfigStateChecks: []statecheck.StateCheck{statecheck.ExpectKnownValue(testAccWorkflowAddr, valuesPath, knownvalue.MapSizeExact(0))},
			},
		},
	})
}

func testAccWorkflowValuesFieldsConfig(name, fields, values string) string {
	return testAccWorkflowValuesFields(name) + fmt.Sprintf(`
resource "paperless_workflow" "test" {
  name = %[1]q
  trigger {
    type            = "document_added"
    filter_filename = "%[1]s*"
  }
  action {
    type                 = "assignment"
    assign_custom_fields = %[2]s
    assign_custom_fields_values = {
%[3]s
    }
  }
}
`, name, fields, values)
}

// TestAccWorkflow_customFieldValuesInvalid checks that invalid values are
// rejected, and that no workflow is created with values that only turn out to
// be invalid when applying.
func TestAccWorkflow_customFieldValuesInvalid(t *testing.T) {
	c := testAccClient(t)
	name := testAccName(t, "wf-values")
	fields := testAccWorkflowValuesFieldIDs()
	step := func(fields, values string, phrases ...string) resource.TestStep {
		return resource.TestStep{
			Config:      testAccWorkflowValuesFieldsConfig(name, fields, values),
			ExpectError: testAccTagErrorRegexp(phrases...),
		}
	}

	resource.ParallelTest(t, resource.TestCase{
		PreCheck:                 func() { testAccPreCheck(t) },
		ProtoV6ProviderFactories: testAccProtoV6ProviderFactories,
		CheckDestroy:             testAccWorkflowCheckDestroy(t, nil),
		Steps: []resource.TestStep{
			step(fields, `"1" = null`, "Null Map Value"),
			step(fields, `"1" = ""`, "string length must be at least 1"),
			step("[1]", `"paperless_custom_field.string" = "x"`, "Invalid custom field ID"),
			step("[1]", `"2" = "x"`, "Value of a custom field that is not assigned"),
			// These fields only get their IDs in the same apply.
			step(fields, `(paperless_custom_field.boolean.id) = "yes"`, "Invalid custom field value", "must be true or false"),
			step(fields, `(paperless_custom_field.select.id) = "Paid"`, "Invalid custom field value", `the ID of this option is "paid"`),
			step("[2147483647]", `"2147483647" = "x"`, "Error reading custom field"),
			{
				Config: testAccWorkflowValuesFields(name),
				Check: func(*terraform.State) error {
					workflows, err := api.ListAll[api.Workflow](t.Context(), c, api.WorkflowsPath, nil)
					if err != nil {
						return err
					}
					for _, wf := range workflows {
						if wf.Name == name {
							return fmt.Errorf("workflow %d was created with invalid values", wf.ID)
						}
					}
					return nil
				},
			},
		},
	})
}
