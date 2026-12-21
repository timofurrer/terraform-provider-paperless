// Copyright Timo Furrer 2026
// SPDX-License-Identifier: MPL-2.0

package provider

import (
	"testing"

	"github.com/hashicorp/terraform-plugin-framework/types"
)

func TestMatchingAlgorithmEnum(t *testing.T) {
	for name, want := range map[string]int64{"none": 0, "any": 1, "exact": 3, "auto": 6} {
		got, diags := matchingAlgorithmEnum.ToAPI(types.StringValue(name))
		if diags.HasError() || got != want {
			t.Errorf("ToAPI(%q) = %d, %v; want %d", name, got, diags, want)
		}
		back, diags := matchingAlgorithmEnum.FromAPI(want)
		if diags.HasError() || back.ValueString() != name {
			t.Errorf("FromAPI(%d) = %v, %v; want %q", want, back, diags, name)
		}
	}

	if _, diags := matchingAlgorithmEnum.ToAPI(types.StringValue("literal")); !diags.HasError() {
		t.Error("ToAPI(literal) should fail")
	}
	if _, diags := matchingAlgorithmEnum.FromAPI(99); !diags.HasError() {
		t.Error("FromAPI(99) should fail")
	}
	if got := matchingAlgorithmEnum.Markdown(); got != "`none`, `any`, `all`, `exact`, `regex`, `fuzzy`, `auto`" {
		t.Errorf("Markdown() = %s", got)
	}
}

func TestNewIntEnumPanicsOnDuplicate(t *testing.T) {
	defer func() {
		if recover() == nil {
			t.Error("expected a panic for a duplicate value")
		}
	}()
	newIntEnum("test", enumValue{"a", 1}, enumValue{"b", 1})
}
