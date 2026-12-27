// Copyright Timo Furrer 2026
// SPDX-License-Identifier: MPL-2.0

package provider

import (
	"context"
	"fmt"
	"regexp"
	"testing"

	"github.com/hashicorp/terraform-plugin-framework/path"
	"github.com/hashicorp/terraform-plugin-framework/types"
	"github.com/hashicorp/terraform-plugin-testing/helper/resource"
	"github.com/hashicorp/terraform-plugin-testing/plancheck"
	"github.com/hashicorp/terraform-plugin-testing/terraform"
	"github.com/timofurrer/terraform-provider-paperless/internal/api"
)

func TestOcrTemplateValidateZone(t *testing.T) {
	str, null, unknown := types.StringValue, types.StringNull(), types.StringUnknown()
	field, noField := types.Int64Value(1), types.Int64Null()
	for name, tc := range map[string]struct {
		zone ocrZoneModel
		want string
	}{
		"default target":           {ocrZoneModel{Target: null, CustomField: field}, ""},
		"unknown field":            {ocrZoneModel{Target: null, CustomField: types.Int64Unknown()}, ""},
		"no field":                 {ocrZoneModel{Target: null, CustomField: noField}, "Missing custom field"},
		"no field, custom_field":   {ocrZoneModel{Target: str("custom_field"), CustomField: noField}, "Missing custom field"},
		"no field, unknown target": {ocrZoneModel{Target: unknown, CustomField: noField}, ""},
		"title":                    {ocrZoneModel{Target: str("title"), CustomField: noField}, ""},
		"title with field":         {ocrZoneModel{Target: str("title"), CustomField: field}, "Custom field not used"},
		"date":                     {ocrZoneModel{Target: str("created"), Transform: str("date"), DateFormat: str("%d.%m.%Y")}, ""},
		"date, unknown transform":  {ocrZoneModel{Target: str("created"), Transform: unknown, DateFormat: str("%d.%m.%Y")}, ""},
		"date format, strip":       {ocrZoneModel{Target: str("created"), Transform: null, DateFormat: str("%d.%m.%Y")}, "Date format not used"},
		"empty date format, strip": {ocrZoneModel{Target: str("created"), Transform: null, DateFormat: str("")}, ""},
	} {
		t.Run(name, func(t *testing.T) {
			diags := validateOcrZone(tc.zone, path.Root("zones").AtListIndex(0))
			got := ""
			if len(diags) > 0 {
				got = diags[0].Summary()
			}
			if len(diags) > 1 || got != tc.want {
				t.Errorf("got %v, want %q", diags, tc.want)
			}
		})
	}
}

// TestOcrTemplateFromAPI covers values that the web UI or API can store but the
// provider does not send.
func TestOcrTemplateFromAPI(t *testing.T) {
	zero := int64(0)
	var m ocrTemplateModel
	diags := m.fromAPI(t.Context(), api.OcrTemplate{MatchingAlgorithm: 1, Zones: []api.OcrTemplateZone{
		{ID: 3, Name: "c", Order: 2},
		{ID: 2, Name: "b", Order: 0, ZoneSourceWidth: &zero},
		{ID: 1, Name: "a", Order: 0},
	}})
	if diags.HasError() {
		t.Fatal(diags)
	}
	for i, want := range []string{"a", "b", "c"} {
		z := m.Zones[i]
		if z.Name.ValueString() != want || z.Page.ValueInt64() != 1 || !z.ZoneSourceWidth.IsNull() {
			t.Errorf("zone %d: name %s, page %s, zone_source_width %s; want %q, 1, null", i, z.Name, z.Page, z.ZoneSourceWidth, want)
		}
	}
	if !m.CombineFormats.IsNull() {
		t.Errorf("combine_formats: got %s, want null", m.CombineFormats)
	}
}

func testAccOcrTemplateConfig(name, body string) string {
	return testAccProviderConfig + fmt.Sprintf(`
resource "paperless_custom_field" "number" {
  name      = "%[1]s-number"
  data_type = "string"
}

resource "paperless_custom_field" "due" {
  name      = "%[1]s-due"
  data_type = "date"
}

resource "paperless_ocr_template" "test" {
  name          = %[1]q
  source_width  = 1000
  source_height = 1400
%[2]s
}
`, name, body)
}

func TestAccOcrTemplateResource_basic(t *testing.T) {
	name := testAccName(t, "ocr")
	const addr = "paperless_ocr_template.test"
	var id string
	sameID := func(s *terraform.State) error {
		got := s.RootModule().Resources[addr].Primary.ID
		if id != "" && got != id {
			return fmt.Errorf("template was replaced: ID %s, before %s", got, id)
		}
		id = got
		return nil
	}

	resource.ParallelTest(t, resource.TestCase{
		PreCheck:                 func() { testAccPreCheck(t) },
		ProtoV6ProviderFactories: testAccProtoV6ProviderFactories,
		CheckDestroy:             testAccCheckDestroyed(t, "paperless_ocr_template", api.OcrTemplatesPath),
		Steps: []resource.TestStep{
			{
				Config: testAccOcrTemplateConfig(name, `
  zones = [{
    name         = "Number"
    custom_field = paperless_custom_field.number.id
    x            = 0
    y            = 0
    width        = 1000
    height       = 1400
  }]`),
				Check: resource.ComposeAggregateTestCheckFunc(
					sameID,
					resource.TestCheckResourceAttr(addr, "match", ""),
					resource.TestCheckResourceAttr(addr, "matching_algorithm", "none"),
					resource.TestCheckResourceAttr(addr, "is_insensitive", "true"),
					resource.TestCheckResourceAttr(addr, "enabled", "true"),
					resource.TestCheckResourceAttrSet(addr, "owner"),
					resource.TestCheckNoResourceAttr(addr, "combine_formats.%"),
					resource.TestCheckResourceAttr(addr, "zones.0.target", "custom_field"),
					resource.TestCheckResourceAttr(addr, "zones.0.page", "1"),
					resource.TestCheckResourceAttr(addr, "zones.0.ocr_language", "eng"),
					resource.TestCheckResourceAttr(addr, "zones.0.transform", "strip"),
					resource.TestCheckResourceAttr(addr, "zones.0.date_format", ""),
					resource.TestCheckNoResourceAttr(addr, "zones.0.zone_source_width"),
				),
			},
			{
				// Zones are not sorted by name, so the order must be kept.
				Config: testAccOcrTemplateConfig(name+"-renamed", `
  match              = "Example Energy"
  matching_algorithm = "exact"
  is_insensitive     = false
  enabled            = false
  zones = [
    {
      name             = "Start"
      custom_field     = paperless_custom_field.number.id
      x                = 10
      y                = 20
      width            = 300
      height           = 40
      validation_regex = "\\d+"
      transform        = "numeric"
    },
    {
      name         = "End"
      custom_field = paperless_custom_field.number.id
      page         = -1
      x            = 10
      y            = 70
      width        = 300
      height       = 40
    },
    {
      name               = "Due"
      custom_field       = paperless_custom_field.due.id
      page               = 2
      x                  = 1200
      y                  = 1500
      width              = 300
      height             = 40
      zone_source_width  = 2000
      zone_source_height = 2800
      ocr_language       = "deu+eng"
      transform          = "date"
      date_format        = "%d.%m.%Y"
    },
    {
      name   = "Code"
      target = "asn"
      x      = 900
      y      = 0
      width  = 100
      height = 100
      transform        = "qr_code"
    },
  ]
  combine_formats = {
    (paperless_custom_field.number.id) = " {Start} - {End}"
    asn                                = "{Code}"
  }`),
				ConfigPlanChecks: resource.ConfigPlanChecks{PreApply: []plancheck.PlanCheck{
					plancheck.ExpectResourceAction(addr, plancheck.ResourceActionUpdate),
				}},
				Check: resource.ComposeAggregateTestCheckFunc(
					sameID,
					resource.TestCheckResourceAttr(addr, "name", name+"-renamed"),
					resource.TestCheckResourceAttr(addr, "matching_algorithm", "exact"),
					resource.TestCheckResourceAttr(addr, "enabled", "false"),
					resource.TestCheckResourceAttr(addr, "zones.#", "4"),
					resource.TestCheckResourceAttr(addr, "zones.0.name", "Start"),
					resource.TestCheckResourceAttr(addr, "zones.1.name", "End"),
					resource.TestCheckResourceAttr(addr, "zones.1.page", "-1"),
					resource.TestCheckResourceAttr(addr, "zones.2.zone_source_width", "2000"),
					resource.TestCheckResourceAttr(addr, "zones.3.target", "asn"),
					resource.TestCheckResourceAttr(addr, "combine_formats.%", "2"),
				),
			},
			{ResourceName: addr, ImportState: true, ImportStateVerify: true},
			{
				// Back to the defaults, without the field a format was for.
				Config: testAccOcrTemplateConfig(name, `
  zones           = []
  combine_formats = {}`),
				Check: resource.ComposeAggregateTestCheckFunc(
					sameID,
					resource.TestCheckResourceAttr(addr, "zones.#", "0"),
					resource.TestCheckResourceAttr(addr, "combine_formats.%", "0"),
					resource.TestCheckResourceAttr(addr, "match", ""),
					resource.TestCheckResourceAttr(addr, "enabled", "true"),
				),
			},
		},
	})
}

func TestAccOcrTemplateResource_validation(t *testing.T) {
	zone := func(attrs string) string {
		return fmt.Sprintf(`
  zones = [{
    name   = "Zone"
    x      = 0
    y      = 0
    width  = 100
    height = 100
    %s
  }]`, attrs)
	}
	name := testAccName(t, "ocr")
	step := func(attrs, want string) resource.TestStep {
		return resource.TestStep{
			Config: testAccOcrTemplateConfig(name, zone(attrs)), PlanOnly: true, ExpectError: regexp.MustCompile(want),
		}
	}
	resource.ParallelTest(t, resource.TestCase{
		PreCheck:                 func() { testAccPreCheck(t) },
		ProtoV6ProviderFactories: testAccProtoV6ProviderFactories,
		Steps: []resource.TestStep{
			step(``, "Missing custom field"),
			step(`target = "summary"`, "value must be one of"),
			step("target = \"title\"\n custom_field = paperless_custom_field.number.id", "Custom field not used"),
			step("target = \"created\"\n date_format = \"%d.%m.%Y\"", "Date format not used"),
			step("target = \"title\"\n page = 0", "zones\\[0\\].page"),
			step("target = \"title\"\n validation_regex = \"a \"", "must not start or end with white"),
		},
	})
}

// TestAccOcrTemplateResource_drift changes and then deletes the template
// outside Terraform.
func TestAccOcrTemplateResource_drift(t *testing.T) {
	c := testAccClient(t)
	name := testAccName(t, "ocr")
	const addr = "paperless_ocr_template.test"
	config := testAccOcrTemplateConfig(name, `
  zones = [{ name = "Title", target = "title", x = 1, y = 2, width = 3, height = 4 }]`)
	var id int64
	getID := resource.TestCheckResourceAttrWith(addr, "id", func(v string) (err error) {
		id, err = parseImportID(v)
		return err
	})
	ctx := context.WithoutCancel(t.Context())

	resource.ParallelTest(t, resource.TestCase{
		PreCheck:                 func() { testAccPreCheck(t) },
		ProtoV6ProviderFactories: testAccProtoV6ProviderFactories,
		CheckDestroy:             testAccCheckDestroyed(t, "paperless_ocr_template", api.OcrTemplatesPath),
		Steps: []resource.TestStep{
			{Config: config, Check: getID},
			{
				PreConfig: func() {
					body := map[string]any{"zones": []map[string]any{
						{"name": "Other", "target": "created", "x": 1, "y": 2, "width": 3, "height": 4},
						{"name": "Title", "target": "title", "x": 9, "y": 2, "width": 3, "height": 4, "order": 1},
					}}
					if err := c.Patch(ctx, objectPath(api.OcrTemplatesPath, id), body, nil); err != nil {
						t.Fatal(err)
					}
				},
				Config: config,
				ConfigPlanChecks: resource.ConfigPlanChecks{PreApply: []plancheck.PlanCheck{
					plancheck.ExpectResourceAction(addr, plancheck.ResourceActionUpdate),
				}},
				Check: resource.ComposeAggregateTestCheckFunc(
					resource.TestCheckResourceAttr(addr, "zones.#", "1"),
					resource.TestCheckResourceAttr(addr, "zones.0.x", "1"),
				),
			},
			{
				PreConfig: func() {
					if err := c.Delete(ctx, objectPath(api.OcrTemplatesPath, id)); err != nil {
						t.Fatal(err)
					}
				},
				Config: config,
				ConfigPlanChecks: resource.ConfigPlanChecks{PreApply: []plancheck.PlanCheck{
					plancheck.ExpectResourceAction(addr, plancheck.ResourceActionCreate),
				}},
				Check: getID,
			},
		},
	})
}

func TestAccOcrTemplateResource_ownerAndPermissions(t *testing.T) {
	name := testAccName(t, "ocr")
	const addr = "paperless_ocr_template.test"
	config := func(attrs string) string {
		return testAccOcrTemplateConfig(name, "  zones = []\n"+attrs) + fmt.Sprintf(`
resource "paperless_user" "owner" {
  username = "%[1]s-owner"
}

resource "paperless_group" "viewers" {
  name        = "%[1]s-viewers"
  permissions = ["view_ocrtemplate"]
}
`, name)
	}
	resource.ParallelTest(t, resource.TestCase{
		PreCheck:                 func() { testAccPreCheck(t) },
		ProtoV6ProviderFactories: testAccProtoV6ProviderFactories,
		CheckDestroy:             testAccCheckDestroyed(t, "paperless_ocr_template", api.OcrTemplatesPath),
		Steps: []resource.TestStep{
			{
				Config: config("  owner = paperless_user.owner.id\n  view_groups = [paperless_group.viewers.id]"),
				Check: resource.ComposeAggregateTestCheckFunc(
					resource.TestCheckResourceAttrPair(addr, "owner", "paperless_user.owner", "id"),
					resource.TestCheckTypeSetElemAttrPair(addr, "view_groups.*", "paperless_group.viewers", "id"),
				),
			},
			{ResourceName: addr, ImportState: true, ImportStateVerify: true},
			{
				Config: config("  owner = paperless_user.owner.id\n  view_groups = []"),
				Check:  resource.TestCheckResourceAttr(addr, "view_groups.#", "0"),
			},
		},
	})
}
