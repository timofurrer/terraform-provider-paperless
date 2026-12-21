// Copyright Timo Furrer 2026
// SPDX-License-Identifier: MPL-2.0

package api

import (
	"encoding/json"
	"testing"
)

func TestMailAccountJSON(t *testing.T) {
	owner := int64(3)
	req := MailAccountRequest{
		Name:         "Inbox",
		IMAPServer:   "imap.example.com",
		IMAPPort:     993,
		IMAPSecurity: 2,
		Username:     "scans@example.com",
		CharacterSet: "UTF-8",
		OwnershipRequest: OwnershipRequest{
			Owner: &owner,
			SetPermissions: &Permissions{
				View:   PermissionSet{Users: []int64{}, Groups: []int64{}},
				Change: PermissionSet{Users: []int64{}, Groups: []int64{}},
			},
		},
	}
	b, err := json.Marshal(req)
	if err != nil {
		t.Fatal(err)
	}
	// Without a password, the field is left out: PATCH keeps the stored one.
	want := `{"name":"Inbox","imap_server":"imap.example.com","imap_port":993,"imap_security":2,"username":"scans@example.com",` +
		`"character_set":"UTF-8","is_token":false,"owner":3,` +
		`"set_permissions":{"view":{"users":[],"groups":[]},"change":{"users":[],"groups":[]}}}`
	if string(b) != want {
		t.Errorf("request JSON:\n got %s\nwant %s", b, want)
	}

	req.Password = "secret"
	b, err = json.Marshal(req)
	if err != nil {
		t.Fatal(err)
	}
	var fields map[string]any
	if err := json.Unmarshal(b, &fields); err != nil {
		t.Fatal(err)
	}
	if fields["password"] != "secret" {
		t.Errorf("password = %v, want secret", fields["password"])
	}

	var a MailAccount
	in := `{"id":4,"name":"Inbox","imap_server":"imap.example.com","imap_port":993,"imap_security":2,"username":"u",` +
		`"password":"**********","character_set":"UTF-8","is_token":false,"owner":3,` +
		`"permissions":{"view":{"users":[5],"groups":[]},"change":{"users":[],"groups":[]}},"account_type":1,"expiration":null}`
	if err := json.Unmarshal([]byte(in), &a); err != nil {
		t.Fatal(err)
	}
	if a.ID != 4 || a.IMAPPort == nil || *a.IMAPPort != 993 || a.IMAPSecurity != 2 || a.AccountType != MailAccountTypeIMAP ||
		a.Expiration != nil || a.Owner == nil || *a.Owner != 3 || a.Permissions == nil || len(a.Permissions.View.Users) != 1 {
		t.Errorf("decoded mail account: %+v", a)
	}
}

func TestMailRuleJSON(t *testing.T) {
	folder := "Archive"
	tags := []int64{}
	req := MailRuleRequest{
		Name:            "Invoices",
		Account:         4,
		Enabled:         true,
		Folder:          "INBOX",
		MaximumAge:      30,
		Action:          2,
		ActionParameter: &folder,
		AssignTitleFrom: 1,
		AssignTags:      tags,
	}
	b, err := json.Marshal(req)
	if err != nil {
		t.Fatal(err)
	}
	// Unset filters and assignments are sent as null to clear them.
	want := `{"name":"Invoices","account":4,"enabled":true,"folder":"INBOX","filter_from":null,"filter_to":null,` +
		`"filter_subject":null,"filter_body":null,"filter_attachment_filename_include":null,` +
		`"filter_attachment_filename_exclude":null,"maximum_age":30,"action":2,"action_parameter":"Archive",` +
		`"assign_title_from":1,"assign_tags":[],"assign_correspondent_from":0,"assign_correspondent":null,` +
		`"assign_document_type":null,"assign_owner_from_rule":false,"order":0,"attachment_type":0,` +
		`"consumption_scope":0,"pdf_layout":0,"stop_processing":false}`
	if string(b) != want {
		t.Errorf("request JSON:\n got %s\nwant %s", b, want)
	}

	var r MailRule
	in := `{"id":1,"name":"r1","account":1,"enabled":true,"folder":"INBOX","filter_from":"","filter_to":null,` +
		`"filter_subject":"Invoice","filter_body":null,"filter_attachment_filename_include":null,` +
		`"filter_attachment_filename_exclude":null,"maximum_age":30,"action":3,"action_parameter":"",` +
		`"assign_title_from":1,"assign_tags":[2,1],"assign_correspondent_from":4,"assign_correspondent":7,` +
		`"assign_document_type":null,"assign_owner_from_rule":true,"order":-1,"attachment_type":1,` +
		`"consumption_scope":1,"pdf_layout":0,"owner":2,"permissions":{"view":{"users":[],"groups":[]},` +
		`"change":{"users":[],"groups":[]}},"stop_processing":false}`
	if err := json.Unmarshal([]byte(in), &r); err != nil {
		t.Fatal(err)
	}
	if r.FilterFrom == nil || *r.FilterFrom != "" || r.FilterTo != nil || r.FilterSubject == nil || *r.FilterSubject != "Invoice" ||
		r.ActionParameter == nil || *r.ActionParameter != "" || len(r.AssignTags) != 2 || r.AssignCorrespondent == nil ||
		*r.AssignCorrespondent != 7 || r.AssignDocumentType != nil || r.Order != -1 || r.Permissions == nil {
		t.Errorf("decoded mail rule: %+v", r)
	}
}
