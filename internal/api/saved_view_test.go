// Copyright Timo Furrer 2026
// SPDX-License-Identifier: MPL-2.0

package api

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"slices"
	"testing"
)

func TestSavedViewJSON(t *testing.T) {
	owner := int64(3)
	tag := "12"
	req := SavedViewRequest{
		Name:        "Taxes",
		Icon:        "receipt",
		SortReverse: true,
		FilterRules: []SavedViewFilterRule{{RuleType: 6, Value: &tag}, {RuleType: 3}},
		OwnershipRequest: OwnershipRequest{
			Owner: &owner,
			SetPermissions: &Permissions{
				View:   PermissionSet{Users: []int64{}, Groups: []int64{1}},
				Change: PermissionSet{Users: []int64{}, Groups: []int64{1}},
			},
		},
	}
	b, err := json.Marshal(req)
	if err != nil {
		t.Fatal(err)
	}
	// Unset optional fields are sent as null, which clears them on update.
	want := `{"name":"Taxes","icon":"receipt","sort_field":null,"sort_reverse":true,` +
		`"filter_rules":[{"rule_type":6,"value":"12"},{"rule_type":3,"value":null}],` +
		`"page_size":null,"display_mode":null,"display_fields":null,` +
		`"owner":3,"set_permissions":{"view":{"users":[],"groups":[1]},"change":{"users":[],"groups":[1]}}}`
	if string(b) != want {
		t.Errorf("request JSON:\n got %s\nwant %s", b, want)
	}

	var v SavedView
	in := `{"id":4,"name":"Taxes","icon":"receipt","sort_field":"created","sort_reverse":true,` +
		`"filter_rules":[{"rule_type":6,"value":"12"},{"rule_type":3,"value":null}],"page_size":null,` +
		`"display_mode":"smallCards","display_fields":["title","custom_field_2"],"owner":3,"user_can_change":true,` +
		`"permissions":{"view":{"users":[],"groups":[1]},"change":{"users":[],"groups":[1]}}}`
	if err := json.Unmarshal([]byte(in), &v); err != nil {
		t.Fatal(err)
	}
	if v.ID != 4 || v.SortField == nil || *v.SortField != "created" || v.PageSize != nil || v.DisplayMode == nil ||
		len(v.FilterRules) != 2 || v.FilterRules[1].Value != nil || *v.FilterRules[0].Value != "12" ||
		!slices.Equal(v.DisplayFields, []string{"title", "custom_field_2"}) || v.Owner == nil || v.Permissions == nil {
		t.Errorf("decoded saved view: %+v", v)
	}
}

// TestIntegration_SavedView documents how the saved view API of the targeted
// Paperless-ngx version behaves, as the provider relies on it.
func TestIntegration_SavedView(t *testing.T) {
	c := testInstance(t)
	ctx := t.Context()

	str := func(s string) *string { return &s }
	create := func(body map[string]any) SavedView {
		t.Helper()
		var v SavedView
		if err := c.Post(ctx, SavedViewsPath, body, &v); err != nil {
			t.Fatal(err)
		}
		t.Cleanup(func() { _ = c.Delete(context.WithoutCancel(ctx), fmt.Sprintf("%s%d/", SavedViewsPath, v.ID)) })
		return v
	}
	get := func(id int64) SavedView {
		t.Helper()
		var v SavedView
		if err := c.Get(ctx, fmt.Sprintf("%s%d/", SavedViewsPath, id), FullPerms(), &v); err != nil {
			t.Fatal(err)
		}
		return v
	}
	rules := func(v SavedView) []string {
		out := []string{}
		for _, r := range v.FilterRules {
			if r.Value == nil {
				out = append(out, fmt.Sprintf("%d:null", r.RuleType))
			} else {
				out = append(out, fmt.Sprintf("%d:%s", r.RuleType, *r.Value))
			}
		}
		return out
	}

	// Defaults of a minimal saved view: the calling user owns it.
	minimal := get(create(map[string]any{"name": "it-minimal", "filter_rules": []any{}}).ID)
	if minimal.Icon != "funnel" || minimal.SortField != nil || minimal.SortReverse || minimal.PageSize != nil ||
		minimal.DisplayMode != nil || minimal.DisplayFields != nil || len(minimal.FilterRules) != 0 || minimal.Owner == nil {
		t.Errorf("minimal saved view: %+v", minimal)
	}

	// Filter rules come back as sent, duplicates included; empty strings and
	// an empty display_fields list are stored as sent on create. API version
	// 10 ignores show_on_dashboard and show_in_sidebar.
	body := map[string]any{
		"name": "it-rules",
		"filter_rules": []SavedViewFilterRule{
			{RuleType: 22, Value: str("5")}, {RuleType: 6, Value: str("3")}, {RuleType: 22, Value: str("1")},
			{RuleType: 3, Value: nil}, {RuleType: 6, Value: str("3")},
		},
		"sort_field": "", "display_mode": "", "display_fields": []string{},
		"show_on_dashboard": true, "show_in_sidebar": true,
	}
	created := create(body)
	var raw map[string]any
	if err := c.Get(ctx, fmt.Sprintf("%s%d/", SavedViewsPath, created.ID), nil, &raw); err != nil {
		t.Fatal(err)
	}
	for _, f := range []string{"show_on_dashboard", "show_in_sidebar"} {
		if _, ok := raw[f]; ok {
			t.Errorf("API version %s returned %s", APIVersion, f)
		}
	}
	v := get(created.ID)
	if got, want := rules(v), []string{"22:5", "6:3", "22:1", "3:null", "6:3"}; !slices.Equal(got, want) {
		t.Errorf("filter rules after create = %v, want %v", got, want)
	}
	if v.SortField == nil || *v.SortField != "" || v.DisplayMode == nil || *v.DisplayMode != "" ||
		v.DisplayFields == nil || len(v.DisplayFields) != 0 {
		t.Errorf("blank fields after create: sort_field=%v display_mode=%v display_fields=%#v", v.SortField, v.DisplayMode, v.DisplayFields)
	}

	// An update replaces all filter rules; an empty display_fields list
	// becomes null.
	patch := map[string]any{
		"filter_rules":   []SavedViewFilterRule{{RuleType: 5, Value: str("true")}, {RuleType: 6, Value: str("9")}},
		"display_fields": []string{},
	}
	if err := c.Patch(ctx, fmt.Sprintf("%s%d/", SavedViewsPath, created.ID), patch, nil); err != nil {
		t.Fatal(err)
	}
	v = get(created.ID)
	if got, want := rules(v), []string{"5:true", "6:9"}; !slices.Equal(got, want) {
		t.Errorf("filter rules after update = %v, want %v", got, want)
	}
	if v.DisplayFields != nil {
		t.Errorf("display_fields after update with [] = %#v, want null", v.DisplayFields)
	}

	// Unknown rule types, display fields and custom fields are rejected.
	for _, bad := range []map[string]any{
		{"filter_rules": []SavedViewFilterRule{{RuleType: 51, Value: str("x")}}},
		{"display_fields": []string{"nope"}},
		{"display_fields": []string{"custom_field_999999"}},
	} {
		err := c.Patch(ctx, fmt.Sprintf("%s%d/", SavedViewsPath, created.ID), bad, nil)
		var apiErr *APIError
		if !errors.As(err, &apiErr) || apiErr.StatusCode != http.StatusBadRequest {
			t.Errorf("PATCH %v: got %v, want HTTP 400", bad, err)
		}
	}

	// Deleting a custom field removes it from display_fields.
	var cf struct {
		ID int64 `json:"id"`
	}
	if err := c.Post(ctx, "/custom_fields/", map[string]any{"name": "it-sv-cf", "data_type": "string"}, &cf); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = c.Delete(context.WithoutCancel(ctx), fmt.Sprintf("/custom_fields/%d/", cf.ID)) })
	withField := create(map[string]any{
		"name": "it-fields", "filter_rules": []any{},
		"display_fields": []string{"title", fmt.Sprintf("custom_field_%d", cf.ID), "created"},
	})
	if err := c.Delete(ctx, fmt.Sprintf("/custom_fields/%d/", cf.ID)); err != nil {
		t.Fatal(err)
	}
	if got := get(withField.ID).DisplayFields; !slices.Equal(got, []string{"title", "created"}) {
		t.Errorf("display_fields after deleting the custom field = %v", got)
	}
}
