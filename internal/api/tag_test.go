// Copyright Timo Furrer 2026
// SPDX-License-Identifier: MPL-2.0

package api

import (
	"encoding/json"
	"testing"
)

func TestTagJSON(t *testing.T) {
	owner := int64(3)
	req := TagRequest{
		Name:              "Inbox",
		MatchingAlgorithm: 0,
		IsInsensitive:     true,
		IsInboxTag:        true,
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
	want := `{"name":"Inbox","match":"","matching_algorithm":0,"is_insensitive":true,"is_inbox_tag":true,"parent":null,` +
		`"owner":3,"set_permissions":{"view":{"users":[],"groups":[1]},"change":{"users":[],"groups":[1]}}}`
	if string(b) != want {
		t.Errorf("request JSON:\n got %s\nwant %s", b, want)
	}

	var tag Tag
	in := `{"id":4,"slug":"inbox","name":"Inbox","color":"#a6cee3","text_color":"#000000","match":"","matching_algorithm":0,` +
		`"is_insensitive":true,"is_inbox_tag":true,"document_count":0,"owner":3,` +
		`"permissions":{"view":{"users":[],"groups":[1]},"change":{"users":[],"groups":[1]}},"parent":2,"children":[{"id":5}]}`
	if err := json.Unmarshal([]byte(in), &tag); err != nil {
		t.Fatal(err)
	}
	if tag.ID != 4 || tag.Owner == nil || *tag.Owner != 3 || tag.Parent == nil || *tag.Parent != 2 ||
		tag.Permissions == nil || len(tag.Permissions.Change.Groups) != 1 || !tag.IsInboxTag || tag.TextColor != "#000000" {
		t.Errorf("decoded tag: %+v", tag)
	}
}
