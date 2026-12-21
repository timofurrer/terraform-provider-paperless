// Copyright Timo Furrer 2026
// SPDX-License-Identifier: MPL-2.0

package provider

import (
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"testing"

	"github.com/hashicorp/terraform-plugin-framework/attr"
	"github.com/hashicorp/terraform-plugin-framework/path"
	"github.com/hashicorp/terraform-plugin-framework/resource"
	"github.com/hashicorp/terraform-plugin-framework/types"
	"github.com/timofurrer/terraform-provider-paperless/internal/api"
)

func TestSavedViewSchema(t *testing.T) {
	var resp resource.SchemaResponse
	NewSavedViewResource().Schema(t.Context(), resource.SchemaRequest{}, &resp)
	if resp.Diagnostics.HasError() {
		t.Fatal(resp.Diagnostics)
	}
	if diags := resp.Schema.ValidateImplementation(t.Context()); diags.HasError() {
		t.Fatal(diags)
	}
	for name, a := range resp.Schema.Attributes {
		if a.GetMarkdownDescription() == "" {
			t.Errorf("attribute %q has no description", name)
		}
	}
	for _, name := range []string{"show_on_dashboard", "show_in_sidebar"} {
		if _, ok := resp.Schema.Attributes[name]; ok {
			t.Errorf("attribute %q is a per-user UI setting since API version 10", name)
		}
	}
}

// testOpenAPIEnum returns the values of an enum schema of the targeted
// Paperless-ngx version from openapi/.
func testOpenAPIEnum[T any](t *testing.T, name string) []T {
	t.Helper()
	files, err := filepath.Glob("../../openapi/paperless-ngx-v*.json")
	if err != nil || len(files) == 0 {
		t.Fatalf("no OpenAPI schema found: %v", err)
	}
	slices.Sort(files)
	b, err := os.ReadFile(files[len(files)-1])
	if err != nil {
		t.Fatal(err)
	}
	var doc struct {
		Components struct {
			Schemas map[string]json.RawMessage `json:"schemas"`
		} `json:"components"`
	}
	if err := json.Unmarshal(b, &doc); err != nil {
		t.Fatal(err)
	}
	raw, ok := doc.Components.Schemas[name]
	if !ok {
		t.Fatalf("schema %s not found in %s", name, files[len(files)-1])
	}
	var schema struct {
		Enum []T `json:"enum"`
	}
	if err := json.Unmarshal(raw, &schema); err != nil {
		t.Fatalf("schema %s: %s", name, err)
	}
	return schema.Enum
}

// TestSavedViewRuleTypes checks the mapping of rule type names against the
// OpenAPI schema: every API rule type has exactly one name.
func TestSavedViewRuleTypes(t *testing.T) {
	apiValues := testOpenAPIEnum[int64](t, "RuleTypeEnum")
	var ours []int64
	nameRe := regexp.MustCompile(`^[a-z]+(_[a-z]+)*$`)
	for _, rt := range savedViewRuleTypes {
		ours = append(ours, rt.value)
		if !nameRe.MatchString(rt.name) {
			t.Errorf("rule type name %q is not lower_snake_case", rt.name)
		}
		if rt.description == "" || strings.Contains(rt.description, "|") {
			t.Errorf("rule type %q: description must be set and not contain |", rt.name)
		}
		if _, ok := savedViewRuleValueFormats[rt.kind]; !ok && rt.kind != savedViewRuleText {
			t.Errorf("rule type %q: no value format for its kind", rt.name)
		}
	}
	slices.Sort(ours)
	slices.Sort(apiValues)
	if !slices.Equal(ours, apiValues) {
		t.Errorf("rule types = %v, OpenAPI RuleTypeEnum = %v", ours, apiValues)
	}

	// Round trip of common rule types.
	for name, want := range map[string]int64{
		"title": 0, "has_tags_all": 6, "has_any_tag": 7, "title_content": 19, "has_tags_any": 22,
		"correspondent": 3, "custom_fields_query": 42, "simple_text": 49, "has_duplicates": 50,
	} {
		got, diags := savedViewRuleTypeEnum.ToAPI(types.StringValue(name))
		if diags.HasError() || got != want {
			t.Errorf("ToAPI(%q) = %d, %v; want %d", name, got, diags, want)
		}
		back, diags := savedViewRuleTypeEnum.FromAPI(want)
		if diags.HasError() || back.ValueString() != name {
			t.Errorf("FromAPI(%d) = %v, %v; want %q", want, back, diags, name)
		}
	}
	if _, diags := savedViewRuleTypeEnum.ToAPI(types.StringValue("has_tag")); !diags.HasError() {
		t.Error("ToAPI(has_tag) should fail")
	}

	md := savedViewRuleTypesMarkdown()
	if lines := strings.Count(md, "\n"); lines != len(savedViewRuleTypes)+2 {
		t.Errorf("Markdown table has %d lines, want %d", lines, len(savedViewRuleTypes)+2)
	}
}

func TestSavedViewEnumsMatchOpenAPI(t *testing.T) {
	if got, want := savedViewIcons, testOpenAPIEnum[string](t, "IconEnum"); !slices.Equal(got, want) {
		t.Errorf("icons = %v, OpenAPI IconEnum = %v", got, want)
	}
	if got, want := savedViewDisplayModes, testOpenAPIEnum[string](t, "DisplayModeEnum"); !slices.Equal(got, want) {
		t.Errorf("display modes = %v, OpenAPI DisplayModeEnum = %v", got, want)
	}
	if !slices.Contains(savedViewIcons, savedViewDefaultIcon) {
		t.Errorf("default icon %q is not an icon", savedViewDefaultIcon)
	}
}

func TestSavedViewRuleTypeCheckValue(t *testing.T) {
	str := func(s string) *string { return &s }
	for _, c := range []struct {
		ruleType string
		value    *string
		valid    bool
	}{
		{"simple_text", str("invoice"), true},
		{"simple_text", str(""), true},
		{"simple_text", nil, false},
		{"custom_fields_query", str(`["OR",[[1,"exists",true]]]`), true},
		{"asn", str("42"), true},
		{"asn", str("-1"), false},
		{"asn", str("4a"), false},
		{"created_year", str("2025"), true},
		{"has_tags_all", str("12"), true},
		{"has_tags_any", str("1,2,3"), true},
		{"has_tags_any", str("1,"), false},
		{"has_tags_any", str("-1"), false},
		{"has_tags_any", nil, false},
		{"owner_does_not_include", str("3,5"), true},
		{"correspondent", str("7"), true},
		{"correspondent", str("-1"), true},
		{"correspondent", nil, true},
		{"correspondent", str("-2"), false},
		{"storage_path", nil, true},
		{"is_in_inbox", str("true"), true},
		{"is_in_inbox", str("false"), true},
		{"is_in_inbox", str("1"), false},
		{"has_any_tag", str("yes"), false},
		{"created_from", str("2025-01-31"), true},
		{"created_from", str("2025-1-31"), false},
		{"added_before", str("31.01.2025"), false},
	} {
		rt, ok := savedViewRuleTypeByName(c.ruleType)
		if !ok {
			t.Fatalf("unknown rule type %q", c.ruleType)
		}
		msg := rt.checkValue(c.value)
		if (msg == "") != c.valid {
			v := "null"
			if c.value != nil {
				v = *c.value
			}
			t.Errorf("%s = %s: valid = %v, want %v (%s)", c.ruleType, v, msg == "", c.valid, msg)
		}
	}
}

func testFilterRule(ruleType string, value *string) attr.Value {
	return types.ObjectValueMust(savedViewFilterRuleType.AttrTypes, map[string]attr.Value{
		"rule_type": types.StringValue(ruleType),
		"value":     types.StringPointerValue(value),
	})
}

func TestSavedViewFilterRulesConversion(t *testing.T) {
	str := func(s string) *string { return &s }

	// The API returns the rules in any order, possibly twice: they are one
	// set element each.
	set, diags := savedViewFilterRulesFromAPI([]api.SavedViewFilterRule{
		{RuleType: 22, Value: str("5")},
		{RuleType: 3, Value: nil},
		{RuleType: 22, Value: str("1")},
		{RuleType: 22, Value: str("5")},
		{RuleType: 3, Value: nil},
		{RuleType: 3, Value: str("")},
	})
	if diags.HasError() {
		t.Fatal(diags)
	}
	want := types.SetValueMust(savedViewFilterRuleType, []attr.Value{
		testFilterRule("has_tags_any", str("1")),
		testFilterRule("correspondent", str("")),
		testFilterRule("has_tags_any", str("5")),
		testFilterRule("correspondent", nil),
	})
	if !set.Equal(want) {
		t.Errorf("rules from API = %v, want %v", set, want)
	}

	rules, diags := savedViewFilterRulesToAPI(t.Context(), want)
	if diags.HasError() {
		t.Fatal(diags)
	}
	var got []string
	for _, r := range rules {
		v := "<null>"
		if r.Value != nil {
			v = *r.Value
		}
		got = append(got, fmt.Sprintf("%02d=%s", r.RuleType, v))
	}
	slices.Sort(got)
	if w := []string{"03=", "03=<null>", "22=1", "22=5"}; !slices.Equal(got, w) {
		t.Errorf("rules to API = %v, want %v", got, w)
	}

	// No filter rules: an empty set, sent as an empty list (never null).
	empty, diags := savedViewFilterRulesFromAPI(nil)
	if diags.HasError() || empty.IsNull() || len(empty.Elements()) != 0 {
		t.Errorf("no rules from API = %v, %v", empty, diags)
	}
	if rules, _ := savedViewFilterRulesToAPI(t.Context(), types.SetNull(savedViewFilterRuleType)); rules == nil || len(rules) != 0 {
		t.Errorf("null set to API = %#v, want empty list", rules)
	}

	// A rule type this provider version does not know is an error that
	// names it.
	_, diags = savedViewFilterRulesFromAPI([]api.SavedViewFilterRule{{RuleType: 6, Value: str("1")}, {RuleType: 99, Value: str("x")}})
	if !diags.HasError() || !strings.Contains(diags.Errors()[0].Detail(), "99") ||
		!strings.Contains(diags.Errors()[0].Summary(), "saved view filter rule type") {
		t.Errorf("unknown rule type: %v", diags)
	}
}

func TestSavedViewFromAPI(t *testing.T) {
	str := func(s string) *string { return &s }
	owner := int64(4)
	pageSize := int64(25)

	// Empty strings and an empty display_fields list, as stored by other
	// clients, are null like in a configuration that omits them.
	var m savedViewModel
	diags := m.fromSavedView(t.Context(), api.SavedView{
		ID: 3, Name: "Blank", Icon: "funnel", SortField: str(""), DisplayMode: str(""), DisplayFields: []string{},
		FilterRules: []api.SavedViewFilterRule{}, Ownership: api.Ownership{Owner: &owner},
	}, ownerPermissionsModel{})
	if diags.HasError() {
		t.Fatal(diags)
	}
	if !m.SortField.IsNull() || !m.DisplayMode.IsNull() || !m.DisplayFields.IsNull() || !m.PageSize.IsNull() ||
		m.FilterRules.IsNull() || len(m.FilterRules.Elements()) != 0 || m.Owner.ValueInt64() != owner {
		t.Errorf("blank saved view: %+v", m)
	}

	diags = m.fromSavedView(t.Context(), api.SavedView{
		ID: 3, Name: "Full", Icon: "receipt", SortField: str("created"), SortReverse: true, PageSize: &pageSize,
		DisplayMode: str("table"), DisplayFields: []string{"title", "custom_field_2"},
		FilterRules: []api.SavedViewFilterRule{{RuleType: 6, Value: str("12")}}, Ownership: api.Ownership{Owner: &owner},
	}, ownerPermissionsModel{})
	if diags.HasError() {
		t.Fatal(diags)
	}
	req, diags := m.toRequest(t.Context())
	if diags.HasError() {
		t.Fatal(diags)
	}
	if req.Name != "Full" || req.Icon != "receipt" || *req.SortField != "created" || !req.SortReverse ||
		*req.PageSize != 25 || *req.DisplayMode != "table" || !slices.Equal(req.DisplayFields, []string{"title", "custom_field_2"}) ||
		len(req.FilterRules) != 1 || req.FilterRules[0].RuleType != 6 || *req.Owner != owner || req.SetPermissions == nil {
		t.Errorf("request from model: %+v", req)
	}
}

func TestValidateSavedViewFilterRules(t *testing.T) {
	str := func(s string) *string { return &s }
	unknownValue := types.ObjectValueMust(savedViewFilterRuleType.AttrTypes, map[string]attr.Value{
		"rule_type": types.StringValue("has_tags_all"),
		"value":     types.StringUnknown(),
	})
	p := path.Root("filter_rule")

	for _, c := range []struct {
		name  string
		rules []attr.Value
		want  []string // error summaries
	}{
		{"valid", []attr.Value{
			testFilterRule("has_tags_any", str("1")),
			testFilterRule("has_tags_any", str("2")),
			testFilterRule("simple_text", str("invoice")),
			testFilterRule("correspondent", nil),
			unknownValue,
		}, nil},
		{"unknown rule types are left to OneOf", []attr.Value{testFilterRule("nope", nil)}, nil},
		{"repeated single-value type", []attr.Value{
			testFilterRule("simple_text", str("a")),
			testFilterRule("simple_text", str("b")),
		}, []string{"Repeated filter rule type"}},
		{"invalid values", []attr.Value{
			testFilterRule("has_tags_all", nil),
			testFilterRule("is_in_inbox", str("yes")),
			testFilterRule("created_to", str("yesterday")),
		}, []string{"Invalid filter rule value", "Invalid filter rule value", "Invalid filter rule value"}},
	} {
		t.Run(c.name, func(t *testing.T) {
			set := types.SetValueMust(savedViewFilterRuleType, c.rules)
			diags := validateSavedViewFilterRules(t.Context(), p, set)
			var got []string
			for _, d := range diags.Errors() {
				got = append(got, d.Summary())
			}
			if !slices.Equal(got, c.want) {
				t.Errorf("errors = %v, want %v (%v)", got, c.want, diags)
			}
		})
	}
}
