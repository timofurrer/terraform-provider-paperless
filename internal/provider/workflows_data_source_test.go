// Copyright Timo Furrer 2026
// SPDX-License-Identifier: MPL-2.0

package provider

import (
	"fmt"
	"strings"
	"testing"

	tfresource "github.com/hashicorp/terraform-plugin-testing/helper/resource"
	"github.com/hashicorp/terraform-plugin-testing/terraform"
	"github.com/timofurrer/terraform-provider-paperless/internal/api"
)

// TestAccWorkflowsDataSource lists managed workflows; what their actions
// contain must not reach the state of the data source.
func TestAccWorkflowsDataSource(t *testing.T) {
	name := testAccName(t, "wf-list")
	const list = "data.paperless_workflows.all"

	tfresource.ParallelTest(t, tfresource.TestCase{
		PreCheck:                 func() { testAccPreCheck(t) },
		ProtoV6ProviderFactories: testAccProtoV6ProviderFactories,
		CheckDestroy:             testAccCheckDestroyed(t, "paperless_workflow", api.WorkflowsPath),
		Steps: []tfresource.TestStep{{
			Config: testAccProviderConfig + fmt.Sprintf(`
resource "paperless_workflow" "b" {
  name    = "%[1]s-b"
  order   = 3
  enabled = false
  trigger {
    type = "document_added"
  }
  action {
    type      = "password_removal"
    passwords = ["not-for-the-list"]
  }
}

resource "paperless_workflow" "a" {
  name  = "%[1]s-a"
  order = 4
  trigger {
    type = "manual"
  }
  action {
    type         = "assignment"
    assign_title = "x"
  }
}

data "paperless_workflows" "all" {
  depends_on = [paperless_workflow.a, paperless_workflow.b]
}
`, name),
			Check: tfresource.ComposeAggregateTestCheckFunc(
				tfresource.TestCheckTypeSetElemAttrPair(list, "workflows.*.id", "paperless_workflow.a", "id"),
				tfresource.TestCheckTypeSetElemNestedAttrs(list, "workflows.*", map[string]string{
					"name": name + "-a", "order": "4", "enabled": "true",
				}),
				tfresource.TestCheckTypeSetElemNestedAttrs(list, "workflows.*", map[string]string{
					"name": name + "-b", "order": "3", "enabled": "false",
				}),
				testAccCheckSorted(list, "workflows", "name"),
				func(s *terraform.State) error {
					for k, v := range s.RootModule().Resources[list].Primary.Attributes {
						if strings.Contains(v, "not-for-the-list") {
							return fmt.Errorf("%s contains a password", k)
						}
					}
					return nil
				},
			),
		}},
	})
}
