// Copyright Timo Furrer 2026
// SPDX-License-Identifier: MPL-2.0

package provider

import (
	"context"
	"fmt"
	"os"
	"testing"
	"time"

	"github.com/hashicorp/terraform-plugin-testing/compare"
	tfresource "github.com/hashicorp/terraform-plugin-testing/helper/resource"
	"github.com/hashicorp/terraform-plugin-testing/knownvalue"
	"github.com/hashicorp/terraform-plugin-testing/plancheck"
	"github.com/hashicorp/terraform-plugin-testing/statecheck"
	"github.com/hashicorp/terraform-plugin-testing/terraform"
	"github.com/hashicorp/terraform-plugin-testing/tfjsonpath"
	"github.com/timofurrer/terraform-provider-paperless/internal/api"
)

func testAccCustomFieldConfig(body string) string {
	return testAccProviderConfig + "\nresource \"paperless_custom_field\" \"test\" {\n" + body + "\n}\n"
}

// testAccCustomFieldCreate creates a custom field outside of Terraform and
// deletes it after the test unless Terraform did already.
func testAccCustomFieldCreate(t *testing.T, c *api.Client, req api.CustomFieldRequest) api.CustomField {
	t.Helper()
	var f api.CustomField
	if err := c.Post(t.Context(), api.CustomFieldsPath, req, &f); err != nil {
		t.Fatalf("creating custom field: %s", err)
	}
	t.Cleanup(func() {
		_ = c.Delete(context.WithoutCancel(t.Context()), objectPath(api.CustomFieldsPath, f.ID))
	})
	return f
}

// testAccCustomFieldPatch changes a custom field outside of Terraform.
func testAccCustomFieldPatch(t *testing.T, id *int64, body map[string]any) func() {
	return func() {
		if err := testAccClient(t).Patch(t.Context(), objectPath(api.CustomFieldsPath, *id), body, nil); err != nil {
			t.Fatalf("changing custom field outside of Terraform: %s", err)
		}
	}
}

func testAccCustomFieldOption(i int, attr string) tfjsonpath.Path {
	return tfjsonpath.New("select_options").AtSliceIndex(i).AtMapKey(attr)
}

func testAccCustomFieldPlanAction(action plancheck.ResourceActionType) tfresource.ConfigPlanChecks {
	return tfresource.ConfigPlanChecks{PreApply: []plancheck.PlanCheck{plancheck.ExpectResourceAction("paperless_custom_field.test", action)}}
}

// TestAccCustomFieldResource_dataTypes creates a field of each type without
// further settings, and renames all of them in place.
func TestAccCustomFieldResource_dataTypes(t *testing.T) {
	name := testAccName(t, "field")
	config := func(suffix string) string {
		s := testAccProviderConfig
		for _, dataType := range customFieldDataTypes {
			options := ""
			if dataType == api.CustomFieldTypeSelect {
				options = `select_options = [{ label = "A" }]`
			}
			s += fmt.Sprintf(`
resource "paperless_custom_field" %[1]q {
  name      = "%[2]s-%[1]s%[3]s"
  data_type = %[1]q
  %[4]s
}
`, dataType, name, suffix, options)
		}
		return s
	}
	var created []statecheck.StateCheck
	var renamed []plancheck.PlanCheck
	for _, dataType := range customFieldDataTypes {
		addr := "paperless_custom_field." + dataType
		created = append(created,
			statecheck.ExpectKnownValue(addr, tfjsonpath.New("data_type"), knownvalue.StringExact(dataType)),
			statecheck.ExpectKnownValue(addr, tfjsonpath.New("default_currency"), knownvalue.Null()))
		if dataType != api.CustomFieldTypeSelect {
			created = append(created, statecheck.ExpectKnownValue(addr, tfjsonpath.New("select_options"), knownvalue.Null()))
		}
		renamed = append(renamed, plancheck.ExpectResourceAction(addr, plancheck.ResourceActionUpdate))
	}

	tfresource.ParallelTest(t, tfresource.TestCase{
		PreCheck:                 func() { testAccPreCheck(t) },
		ProtoV6ProviderFactories: testAccProtoV6ProviderFactories,
		CheckDestroy:             testAccCheckDestroyed(t, "paperless_custom_field", api.CustomFieldsPath),
		Steps: []tfresource.TestStep{
			{Config: config(""), ConfigStateChecks: created},
			{Config: config("-renamed"), ConfigPlanChecks: tfresource.ConfigPlanChecks{PreApply: renamed}},
		},
	})
}

// TestAccCustomFieldResource_monetary covers the default currency, import,
// drift, and replacement when the type changes.
func TestAccCustomFieldResource_monetary(t *testing.T) {
	name := testAccName(t, "field")
	const addr = "paperless_custom_field.test"
	var id int64
	idSame := statecheck.CompareValue(compare.ValuesSame())
	currency := func(c string) string {
		return testAccCustomFieldConfig(fmt.Sprintf("name = %q\ndata_type = \"monetary\"\ndefault_currency = %q", name, c))
	}
	wantCurrency := func(c knownvalue.Check) []statecheck.StateCheck {
		return []statecheck.StateCheck{
			idSame.AddStateValue(addr, tfjsonpath.New("id")),
			statecheck.ExpectKnownValue(addr, tfjsonpath.New("default_currency"), c),
		}
	}

	tfresource.ParallelTest(t, tfresource.TestCase{
		PreCheck:                 func() { testAccPreCheck(t) },
		ProtoV6ProviderFactories: testAccProtoV6ProviderFactories,
		CheckDestroy:             testAccCheckDestroyed(t, "paperless_custom_field", api.CustomFieldsPath),
		Steps: []tfresource.TestStep{
			{
				Config:            currency("EUR"),
				ConfigStateChecks: wantCurrency(knownvalue.StringExact("EUR")),
				Check:             testAccTagStoreID(addr, &id),
			},
			{ResourceName: addr, ImportState: true, ImportStateVerify: true},
			{
				Config:            currency("CHF"),
				ConfigPlanChecks:  testAccCustomFieldPlanAction(plancheck.ResourceActionUpdate),
				ConfigStateChecks: wantCurrency(knownvalue.StringExact("CHF")),
			},
			{
				PreConfig:         testAccCustomFieldPatch(t, &id, map[string]any{"extra_data": map[string]any{"default_currency": "USD"}}),
				Config:            currency("CHF"),
				ConfigPlanChecks:  testAccCustomFieldPlanAction(plancheck.ResourceActionUpdate),
				ConfigStateChecks: wantCurrency(knownvalue.StringExact("CHF")),
			},
			{
				Config:            testAccCustomFieldConfig(fmt.Sprintf("name = %q\ndata_type = \"monetary\"", name)),
				ConfigPlanChecks:  testAccCustomFieldPlanAction(plancheck.ResourceActionUpdate),
				ConfigStateChecks: wantCurrency(knownvalue.Null()),
			},
			{
				Config:           testAccCustomFieldConfig(fmt.Sprintf("name = %q\ndata_type = \"float\"", name)),
				ConfigPlanChecks: testAccCustomFieldPlanAction(plancheck.ResourceActionReplace),
			},
			{
				Config: testAccCustomFieldConfig(fmt.Sprintf(
					"name = %q\ndata_type = \"select\"\nselect_options = [{ label = \"A\" }]", name)),
				ConfigPlanChecks: testAccCustomFieldPlanAction(plancheck.ResourceActionReplace),
			},
		},
	})
}

// testAccCustomFieldUploadDocument adds a document, which is deleted after the
// test.
func testAccCustomFieldUploadDocument(t *testing.T, c *api.Client, name string) int64 {
	t.Helper()
	taskID, err := testAccUploadDocument(t.Context(), os.Getenv("PAPERLESS_TOKEN"), name+".txt", "Custom field test document "+name)
	if err != nil {
		t.Fatal(err)
	}
	id, err := testAccWaitForDocument(t.Context(), c, taskID)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = c.Delete(context.WithoutCancel(t.Context()), objectPath("/documents/", id)) })
	return id
}

// testAccCustomFieldDocumentOption returns the ID of the select option the
// document has, empty for none. The document must have only this field.
func testAccCustomFieldDocumentOption(ctx context.Context, c *api.Client, document, field int64) (string, error) {
	var d struct {
		CustomFields []struct {
			Field int64   `json:"field"`
			Value *string `json:"value"`
		} `json:"custom_fields"`
	}
	if err := c.Get(ctx, objectPath("/documents/", document), nil, &d); err != nil {
		return "", err
	}
	if len(d.CustomFields) != 1 || d.CustomFields[0].Field != field {
		return "", fmt.Errorf("document %d has custom fields %+v, want only field %d", document, d.CustomFields, field)
	}
	if d.CustomFields[0].Value == nil {
		return "", nil
	}
	return *d.CustomFields[0].Value, nil
}

// TestAccCustomFieldResource_selectOptions checks that options keep their IDs
// while others are added, reordered, renamed and removed around them, so that
// documents keep their values.
func TestAccCustomFieldResource_selectOptions(t *testing.T) {
	ctx := t.Context()
	c := testAccClient(t)
	name := testAccName(t, "field")
	const addr = "paperless_custom_field.test"
	var id int64
	var openID string
	openDocument := testAccCustomFieldUploadDocument(t, c, name+"-open")
	paidDocument := testAccCustomFieldUploadDocument(t, c, name+"-paid")

	config := func(options string) string {
		return testAccCustomFieldConfig(fmt.Sprintf("name = %q\ndata_type = \"select\"\nselect_options = [%s]", name, options))
	}
	openSame := statecheck.CompareValue(compare.ValuesSame())
	paidSame := statecheck.CompareValue(compare.ValuesSame())

	tfresource.ParallelTest(t, tfresource.TestCase{
		PreCheck:                 func() { testAccPreCheck(t) },
		ProtoV6ProviderFactories: testAccProtoV6ProviderFactories,
		CheckDestroy:             testAccCheckDestroyed(t, "paperless_custom_field", api.CustomFieldsPath),
		Steps: []tfresource.TestStep{
			{
				Config: config(`{ label = "Open" }, { id = "paid", label = "Paid" }`),
				ConfigStateChecks: []statecheck.StateCheck{
					openSame.AddStateValue(addr, testAccCustomFieldOption(0, "id")),
					paidSame.AddStateValue(addr, testAccCustomFieldOption(1, "id")),
					statecheck.ExpectKnownValue(addr, testAccCustomFieldOption(0, "id"), knownvalue.NotNull()),
					statecheck.ExpectKnownValue(addr, testAccCustomFieldOption(1, "id"), knownvalue.StringExact("paid")),
				},
				Check: tfresource.ComposeTestCheckFunc(
					testAccTagStoreID(addr, &id),
					func(s *terraform.State) error {
						openID = s.RootModule().Resources[addr].Primary.Attributes["select_options.0.id"]
						for document, option := range map[int64]string{openDocument: openID, paidDocument: "paid"} {
							body := map[string]any{"custom_fields": []map[string]any{{"field": id, "value": option}}}
							if err := c.Patch(ctx, objectPath("/documents/", document), body, nil); err != nil {
								return err
							}
						}
						return nil
					},
				),
			},
			{ResourceName: addr, ImportState: true, ImportStateVerify: true},
			{
				// A new option in front, the others reordered. The IDs of
				// existing options are known in the plan.
				Config: config(`{ label = "New" }, { label = "Paid" }, { label = "Open" }`),
				ConfigPlanChecks: tfresource.ConfigPlanChecks{PreApply: []plancheck.PlanCheck{
					plancheck.ExpectResourceAction(addr, plancheck.ResourceActionUpdate),
					plancheck.ExpectUnknownValue(addr, testAccCustomFieldOption(0, "id")),
					plancheck.ExpectKnownValue(addr, testAccCustomFieldOption(1, "id"), knownvalue.StringExact("paid")),
					plancheck.ExpectKnownValue(addr, testAccCustomFieldOption(2, "id"), knownvalue.NotNull()),
				}},
				ConfigStateChecks: []statecheck.StateCheck{
					paidSame.AddStateValue(addr, testAccCustomFieldOption(1, "id")),
					openSame.AddStateValue(addr, testAccCustomFieldOption(2, "id")),
				},
			},
			{
				// Renaming only the field keeps the options.
				Config: testAccCustomFieldConfig(fmt.Sprintf(`
  name           = "%s-renamed"
  data_type      = "select"
  select_options = [{ label = "New" }, { label = "Paid" }, { label = "Open" }]
`, name)),
				ConfigPlanChecks:  testAccCustomFieldPlanAction(plancheck.ResourceActionUpdate),
				ConfigStateChecks: []statecheck.StateCheck{openSame.AddStateValue(addr, testAccCustomFieldOption(2, "id"))},
			},
			{
				// Reordered and extended outside of Terraform: restored with
				// the same IDs.
				PreConfig: func() {
					testAccCustomFieldPatch(t, &id, map[string]any{"extra_data": map[string]any{"select_options": []map[string]any{
						{"id": openID, "label": "Open"}, {"id": "paid", "label": "Paid"}, {"label": "Extra"},
					}}})()
				},
				Config:           config(`{ id = "paid", label = "Settled" }, { label = "Open" }`),
				ConfigPlanChecks: testAccCustomFieldPlanAction(plancheck.ResourceActionUpdate),
				ConfigStateChecks: []statecheck.StateCheck{
					statecheck.ExpectKnownValue(addr, tfjsonpath.New("select_options"), knownvalue.ListSizeExact(2)),
					paidSame.AddStateValue(addr, testAccCustomFieldOption(0, "id")),
					statecheck.ExpectKnownValue(addr, testAccCustomFieldOption(0, "label"), knownvalue.StringExact("Settled")),
					openSame.AddStateValue(addr, testAccCustomFieldOption(1, "id")),
				},
			},
			{
				// The renamed option keeps its ID without repeating it.
				Config:           config(`{ label = "Settled" }, { label = "Open" }`),
				ConfigPlanChecks: tfresource.ConfigPlanChecks{PreApply: []plancheck.PlanCheck{plancheck.ExpectEmptyPlan()}},
			},
			{
				Config:            config(`{ label = "Open" }`),
				ConfigPlanChecks:  testAccCustomFieldPlanAction(plancheck.ResourceActionUpdate),
				ConfigStateChecks: []statecheck.StateCheck{openSame.AddStateValue(addr, testAccCustomFieldOption(0, "id"))},
				// The server clears values of removed options in background
				// tasks, several seconds later. Once the document with the
				// option removed last is cleared, the tasks of the earlier
				// steps ran as well, and the other document must still have
				// its value.
				Check: func(*terraform.State) error {
					deadline := time.Now().Add(time.Minute)
					for {
						option, err := testAccCustomFieldDocumentOption(ctx, c, paidDocument, id)
						if err != nil {
							return err
						}
						if option == "" {
							break
						}
						if time.Now().After(deadline) {
							return fmt.Errorf("document still has the removed option %q", option)
						}
						time.Sleep(500 * time.Millisecond)
					}
					option, err := testAccCustomFieldDocumentOption(ctx, c, openDocument, id)
					if err != nil {
						return err
					}
					if option != openID {
						return fmt.Errorf("document has option %q, want it to keep %q", option, openID)
					}
					return nil
				},
			},
		},
	})
}

// TestAccCustomFieldResource_renameOption renames the option of an imported
// field through its generated ID.
func TestAccCustomFieldResource_renameOption(t *testing.T) {
	c := testAccClient(t)
	name := testAccName(t, "field")
	const addr = "paperless_custom_field.test"
	field := testAccCustomFieldCreate(t, c, api.CustomFieldRequest{
		Name: name, DataType: api.CustomFieldTypeSelect, ExtraData: &api.CustomFieldExtraData{
			SelectOptions: []api.CustomFieldSelectOption{{Label: "Open"}, {Label: "Paid"}},
		},
	})
	open := field.ExtraData.SelectOptions[0].ID
	config := func(options string) string {
		return testAccCustomFieldConfig(fmt.Sprintf("name = %q\ndata_type = \"select\"\nselect_options = [%s]", name, options))
	}
	openID := statecheck.ExpectKnownValue(addr, testAccCustomFieldOption(0, "id"), knownvalue.StringExact(open))

	tfresource.ParallelTest(t, tfresource.TestCase{
		PreCheck:                 func() { testAccPreCheck(t) },
		ProtoV6ProviderFactories: testAccProtoV6ProviderFactories,
		CheckDestroy:             testAccCheckDestroyed(t, "paperless_custom_field", api.CustomFieldsPath),
		Steps: []tfresource.TestStep{
			{
				Config: config(`{ label = "Open" }, { label = "Paid" }`) +
					fmt.Sprintf("\nimport {\n  to = %s\n  id = \"%d\"\n}\n", addr, field.ID),
				ConfigPlanChecks:  testAccCustomFieldPlanAction(plancheck.ResourceActionNoop),
				ConfigStateChecks: []statecheck.StateCheck{openID},
			},
			{
				Config:            config(fmt.Sprintf(`{ id = %q, label = "To do" }, { label = "Paid" }`, open)),
				ConfigPlanChecks:  testAccCustomFieldPlanAction(plancheck.ResourceActionUpdate),
				ConfigStateChecks: []statecheck.StateCheck{openID},
			},
		},
	})
}

// TestAccCustomFieldResource_unknownLabel takes a label from another resource
// that changes in the same plan.
func TestAccCustomFieldResource_unknownLabel(t *testing.T) {
	name := testAccName(t, "field")
	const addr = "paperless_custom_field.test"
	config := func(input string) string {
		return fmt.Sprintf(`
resource "terraform_data" "label" {
  input = %q
}
`, input) + testAccCustomFieldConfig(fmt.Sprintf(`
  name           = %q
  data_type      = "select"
  select_options = [{ label = "Fixed" }, { label = terraform_data.label.output }]
`, name))
	}
	fixedSame := statecheck.CompareValue(compare.ValuesSame())

	tfresource.ParallelTest(t, tfresource.TestCase{
		PreCheck:                 func() { testAccPreCheck(t) },
		ProtoV6ProviderFactories: testAccProtoV6ProviderFactories,
		CheckDestroy:             testAccCheckDestroyed(t, "paperless_custom_field", api.CustomFieldsPath),
		Steps: []tfresource.TestStep{
			{
				Config:            config("one"),
				ConfigStateChecks: []statecheck.StateCheck{fixedSame.AddStateValue(addr, testAccCustomFieldOption(0, "id"))},
			},
			{
				Config: config("two"),
				ConfigStateChecks: []statecheck.StateCheck{
					fixedSame.AddStateValue(addr, testAccCustomFieldOption(0, "id")),
					statecheck.ExpectKnownValue(addr, testAccCustomFieldOption(1, "label"), knownvalue.StringExact("two")),
				},
			},
		},
	})
}

// TestAccCustomFieldResource_references uses a custom field in a workflow and
// a saved view.
func TestAccCustomFieldResource_references(t *testing.T) {
	name := testAccName(t, "field")
	tfresource.ParallelTest(t, tfresource.TestCase{
		PreCheck:                 func() { testAccPreCheck(t) },
		ProtoV6ProviderFactories: testAccProtoV6ProviderFactories,
		CheckDestroy:             testAccCheckDestroyed(t, "paperless_custom_field", api.CustomFieldsPath),
		Steps: []tfresource.TestStep{{
			Config: testAccCustomFieldConfig(fmt.Sprintf("name = %q\ndata_type = \"date\"", name)) + fmt.Sprintf(`
resource "paperless_workflow" "test" {
  name = %[1]q

  trigger {
    type            = "document_added"
    filter_filename = "%[1]s*"
  }

  action {
    type                 = "assignment"
    assign_custom_fields = [paperless_custom_field.test.id]
  }
}

resource "paperless_saved_view" "test" {
  name           = %[1]q
  display_mode   = "table"
  display_fields = ["title", "custom_field_${paperless_custom_field.test.id}"]
  sort_field     = "custom_field_${paperless_custom_field.test.id}"
}
`, name),
			ConfigStateChecks: []statecheck.StateCheck{
				statecheck.CompareValuePairs(
					"paperless_workflow.test", tfjsonpath.New("action").AtSliceIndex(0).AtMapKey("assign_custom_fields").AtSliceIndex(0),
					"paperless_custom_field.test", tfjsonpath.New("id"), compare.ValuesSame()),
			},
		}},
	})
}

func TestAccCustomFieldResource_disappears(t *testing.T) {
	name := testAccName(t, "field")
	const addr = "paperless_custom_field.test"
	var id int64
	config := testAccCustomFieldConfig(fmt.Sprintf("name = %q\ndata_type = \"string\"", name))

	tfresource.ParallelTest(t, tfresource.TestCase{
		PreCheck:                 func() { testAccPreCheck(t) },
		ProtoV6ProviderFactories: testAccProtoV6ProviderFactories,
		CheckDestroy:             testAccCheckDestroyed(t, "paperless_custom_field", api.CustomFieldsPath),
		Steps: []tfresource.TestStep{
			{Config: config, Check: testAccTagStoreID(addr, &id)},
			{
				PreConfig: func() {
					if err := testAccClient(t).Delete(t.Context(), objectPath(api.CustomFieldsPath, id)); err != nil {
						t.Fatalf("deleting custom field outside of Terraform: %s", err)
					}
				},
				Config:           config,
				ConfigPlanChecks: testAccCustomFieldPlanAction(plancheck.ResourceActionCreate),
			},
		},
	})
}

func TestAccCustomFieldResource_validation(t *testing.T) {
	step := func(body string, phrases ...string) tfresource.TestStep {
		return tfresource.TestStep{
			Config:      testAccCustomFieldConfig("name = \"tf-acc-invalid\"\n" + body),
			PlanOnly:    true,
			ExpectError: testAccTagErrorRegexp(phrases...),
		}
	}
	tfresource.ParallelTest(t, tfresource.TestCase{
		PreCheck:                 func() { testAccPreCheck(t) },
		ProtoV6ProviderFactories: testAccProtoV6ProviderFactories,
		Steps: []tfresource.TestStep{
			step(`data_type = "text"`, "Invalid Attribute Value Match"),
			step(`data_type = "select"`, "Missing select options"),
			step("data_type = \"select\"\nselect_options = []", "at least 1 elements"),
			step("data_type = \"select\"\nselect_options = [null]", "Null List Value"),
			step("data_type = \"select\"\nselect_options = [{ label = \"\" }]", "string length must be at least 1"),
			step("data_type = \"select\"\nselect_options = [{ id = \"12345678901234567\", label = \"A\" }]", "string length must be between 1 and 16"),
			step("data_type = \"select\"\nselect_options = [{ id = \"a\", label = \"A\" }, { id = \"a\", label = \"B\" }]", "Duplicate select option ID"),
			step("data_type = \"string\"\nselect_options = [{ label = \"A\" }]", "Select options not allowed"),
			step("data_type = \"float\"\ndefault_currency = \"EUR\"", "Default currency not allowed"),
			step("data_type = \"monetary\"\ndefault_currency = \"eur\"", "three-letter upper-case currency code"),
		},
	})
}
