// Copyright Timo Furrer 2026
// SPDX-License-Identifier: MPL-2.0

package provider

import (
	"strconv"
	"testing"

	"github.com/hashicorp/terraform-plugin-testing/helper/resource"
)

func TestAccTagsDataSource(t *testing.T) {
	c := testAccClient(t)
	group := testAccTagCreateGroup(t, c)
	shared := testAccName(t, "tags-shared")
	inbox := testAccName(t, "tags-inbox")
	sharedID := testAccTagCreateTag(t, c, map[string]any{
		"name":               shared,
		"color":              "#123456",
		"match":              "invoice bill",
		"matching_algorithm": 1,
		"set_permissions": map[string]any{
			"view":   map[string]any{"users": []int64{}, "groups": []int64{group}},
			"change": map[string]any{"users": []int64{}, "groups": []int64{group}},
		},
	})
	inboxID := testAccTagCreateTag(t, c, map[string]any{
		"name":               inbox,
		"is_inbox_tag":       true,
		"matching_algorithm": 0,
	})

	groupID := strconv.FormatInt(group, 10)
	resource.ParallelTest(t, resource.TestCase{
		PreCheck:                 func() { testAccPreCheck(t) },
		ProtoV6ProviderFactories: testAccProtoV6ProviderFactories,
		Steps: []resource.TestStep{{
			Config: testAccProviderConfig + `data "paperless_tags" "all" {}`,
			Check: resource.ComposeAggregateTestCheckFunc(
				resource.TestCheckTypeSetElemNestedAttrs("data.paperless_tags.all", "tags.*", map[string]string{
					"id":                 strconv.FormatInt(sharedID, 10),
					"name":               shared,
					"color":              "#123456",
					"match":              "invoice bill",
					"matching_algorithm": "any",
					"is_inbox_tag":       "false",
					"change_groups.#":    "1",
					"change_groups.0":    groupID,
					"view_groups.#":      "0",
				}),
				resource.TestCheckTypeSetElemNestedAttrs("data.paperless_tags.all", "tags.*", map[string]string{
					"id":                 strconv.FormatInt(inboxID, 10),
					"name":               inbox,
					"matching_algorithm": "none",
					"is_inbox_tag":       "true",
					"change_groups.#":    "0",
				}),
			),
		}},
	})
}
