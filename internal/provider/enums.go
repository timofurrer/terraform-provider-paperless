// Copyright Timo Furrer 2026
// SPDX-License-Identifier: MPL-2.0

package provider

import (
	"fmt"
	"slices"
	"strings"

	"github.com/hashicorp/terraform-plugin-framework-validators/stringvalidator"
	"github.com/hashicorp/terraform-plugin-framework/diag"
	"github.com/hashicorp/terraform-plugin-framework/schema/validator"
	"github.com/hashicorp/terraform-plugin-framework/types"
)

// enumValue is one value of an intEnum: the lower-case name used in HCL and
// the integer used by the API.
type enumValue struct {
	Name  string
	Value int64
}

// intEnum maps an API enum (integers) to lower-case strings in HCL. Define
// each enum once as a package variable with newIntEnum.
type intEnum struct {
	// what is a human-readable name of the enum for error messages, e.g.
	// "matching algorithm".
	what   string
	values []enumValue
}

func newIntEnum(what string, values ...enumValue) intEnum {
	names := map[string]bool{}
	ints := map[int64]bool{}
	for _, v := range values {
		if names[v.Name] || ints[v.Value] {
			panic(fmt.Sprintf("duplicate value in enum %s: %v", what, v))
		}
		names[v.Name] = true
		ints[v.Value] = true
	}
	return intEnum{what: what, values: values}
}

// Names returns the HCL names in definition order.
func (e intEnum) Names() []string {
	names := make([]string, 0, len(e.values))
	for _, v := range e.values {
		names = append(names, v.Name)
	}
	return names
}

// Validator validates that a string attribute holds one of the names.
func (e intEnum) Validator() validator.String {
	return stringvalidator.OneOf(e.Names()...)
}

// Markdown returns the names as a Markdown list for attribute descriptions:
// "`none`, `any`, `all`".
func (e intEnum) Markdown() string {
	quoted := make([]string, 0, len(e.values))
	for _, n := range e.Names() {
		quoted = append(quoted, "`"+n+"`")
	}
	return strings.Join(quoted, ", ")
}

// Int returns the API value of name.
func (e intEnum) Int(name string) (int64, bool) {
	i := slices.IndexFunc(e.values, func(v enumValue) bool { return v.Name == name })
	if i < 0 {
		return 0, false
	}
	return e.values[i].Value, true
}

// Name returns the HCL name of the API value v.
func (e intEnum) Name(v int64) (string, bool) {
	i := slices.IndexFunc(e.values, func(ev enumValue) bool { return ev.Value == v })
	if i < 0 {
		return "", false
	}
	return e.values[i].Name, true
}

// ToAPI converts a known string value to its API integer, with an error
// diagnostic for unknown names (which the validator normally prevents).
func (e intEnum) ToAPI(s types.String) (int64, diag.Diagnostics) {
	var diags diag.Diagnostics
	v, ok := e.Int(s.ValueString())
	if !ok {
		diags.AddError(
			fmt.Sprintf("Invalid %s", e.what),
			fmt.Sprintf("%q is not a valid %s, expected one of %s.", s.ValueString(), e.what, e.Markdown()),
		)
	}
	return v, diags
}

// FromAPI converts an API integer to a string value, with an error diagnostic
// for values this provider version does not know.
func (e intEnum) FromAPI(v int64) (types.String, diag.Diagnostics) {
	var diags diag.Diagnostics
	name, ok := e.Name(v)
	if !ok {
		diags.AddError(
			fmt.Sprintf("Unknown %s", e.what),
			fmt.Sprintf("The API returned %s %d, which this provider version does not know. A newer provider version may support it.", e.what, v),
		)
		return types.StringNull(), diags
	}
	return types.StringValue(name), diags
}

// matchingAlgorithmEnum is the matching algorithm of tags, correspondents,
// document types and storage paths (MatchingAlgorithmEnum in the schema).
var matchingAlgorithmEnum = newIntEnum("matching algorithm",
	enumValue{"none", 0},
	enumValue{"any", 1},
	enumValue{"all", 2},
	enumValue{"exact", 3},
	enumValue{"regex", 4},
	enumValue{"fuzzy", 5},
	enumValue{"auto", 6},
)

// matchingAlgorithmDescription documents the matching_algorithm attribute.
func matchingAlgorithmDescription(objectName string) string {
	return fmt.Sprintf("How Paperless-ngx decides to assign the %s to a new document: one of %s. "+
		"`none` never assigns it automatically; `any`, `all` and `fuzzy` match the words in `match`; "+
		"`exact` matches `match` as a phrase; `regex` matches `match` as a regular expression; "+
		"`auto` learns from the documents the %s is assigned to. "+
		"See [matching](https://docs.paperless-ngx.com/advanced_usage/#matching).", objectName, matchingAlgorithmEnum.Markdown(), objectName)
}
