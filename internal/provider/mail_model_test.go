// Copyright Timo Furrer 2026
// SPDX-License-Identifier: MPL-2.0

package provider

import (
	"encoding/json"
	"reflect"
	"strings"
	"testing"

	"github.com/hashicorp/terraform-plugin-framework/attr"
	"github.com/hashicorp/terraform-plugin-framework/datasource"
	"github.com/hashicorp/terraform-plugin-framework/path"
	"github.com/hashicorp/terraform-plugin-framework/resource"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/defaults"
	"github.com/hashicorp/terraform-plugin-framework/tfsdk"
	"github.com/hashicorp/terraform-plugin-framework/types"
	"github.com/hashicorp/terraform-plugin-go/tftypes"
	"github.com/timofurrer/terraform-provider-paperless/internal/api"
)

// mailRuleServerResponse is a mail rule as Paperless-ngx 3.6.2 returns it
// (with ?full_perms=true) when only name and account were given.
const mailRuleServerResponse = `{
  "id": 1, "name": "r1", "account": 1, "enabled": true, "folder": "INBOX",
  "filter_from": null, "filter_to": null, "filter_subject": null, "filter_body": null,
  "filter_attachment_filename_include": null, "filter_attachment_filename_exclude": null,
  "maximum_age": 30, "action": 3, "action_parameter": "", "assign_title_from": 1, "assign_tags": [],
  "assign_correspondent_from": 1, "assign_correspondent": null, "assign_document_type": null,
  "assign_owner_from_rule": true, "order": 0, "attachment_type": 1, "consumption_scope": 1,
  "pdf_layout": 0, "owner": 2, "permissions": {"view": {"users": [], "groups": []}, "change": {"users": [], "groups": []}},
  "stop_processing": false
}`

// mailAccountServerResponse is a mail account as Paperless-ngx 3.6.2 returns
// it (with ?full_perms=true) when only the required fields were given.
const mailAccountServerResponse = `{
  "id": 1, "name": "acc1", "imap_server": "imap.example.com", "imap_port": 993, "imap_security": 2,
  "username": "u@example.com", "password": "**********", "character_set": "UTF-8", "is_token": false,
  "owner": 2, "permissions": {"view": {"users": [], "groups": []}, "change": {"users": [], "groups": []}},
  "account_type": 1, "expiration": null
}`

func mailResourceSchema(t *testing.T, r resource.Resource) schema.Schema {
	t.Helper()
	var resp resource.SchemaResponse
	r.Schema(t.Context(), resource.SchemaRequest{}, &resp)
	if resp.Diagnostics.HasError() {
		t.Fatal(resp.Diagnostics)
	}
	if diags := resp.Schema.ValidateImplementation(t.Context()); diags.HasError() {
		t.Fatal(diags)
	}
	return resp.Schema
}

func TestMailSchemas(t *testing.T) {
	account := mailResourceSchema(t, NewMailAccountResource())
	rule := mailResourceSchema(t, NewMailRuleResource())

	var dresp datasource.SchemaResponse
	NewMailAccountDataSource().Schema(t.Context(), datasource.SchemaRequest{}, &dresp)
	if dresp.Diagnostics.HasError() {
		t.Fatal(dresp.Diagnostics)
	}
	if diags := dresp.Schema.ValidateImplementation(t.Context()); diags.HasError() {
		t.Fatal(diags)
	}
	// The data source returns every attribute of the resource but the password.
	for name := range account.Attributes {
		if _, ok := dresp.Schema.Attributes[name]; !ok && !strings.HasPrefix(name, "password_wo") {
			t.Errorf("data source lacks resource attribute %q", name)
		}
	}
	if a := account.Attributes["password_wo"]; !a.IsWriteOnly() || !a.IsSensitive() {
		t.Error("password_wo must be write-only and sensitive")
	}

	// Every attribute is described.
	for what, attrs := range map[string]map[string]schema.Attribute{"account": account.Attributes, "rule": rule.Attributes} {
		for name, a := range attrs {
			if a.GetMarkdownDescription() == "" {
				t.Errorf("%s attribute %q has no description", what, name)
			}
		}
	}
}

// mailCheckDefaults checks that the state of a minimal object read from the
// server holds the schema default of every attribute that has one, so that
// leaving them out of the configuration plans no changes.
func mailCheckDefaults(t *testing.T, s schema.Schema, model any) {
	t.Helper()
	ctx := t.Context()
	state := tfsdk.State{Schema: s, Raw: tftypes.NewValue(s.Type().TerraformType(ctx), nil)}
	if diags := state.Set(ctx, model); diags.HasError() {
		t.Fatal(diags)
	}
	checked := 0
	for name, a := range s.Attributes {
		var want attr.Value
		switch a := a.(type) {
		case schema.StringAttribute:
			if a.Default == nil {
				continue
			}
			var resp defaults.StringResponse
			a.Default.DefaultString(ctx, defaults.StringRequest{}, &resp)
			want = resp.PlanValue
		case schema.BoolAttribute:
			if a.Default == nil {
				continue
			}
			var resp defaults.BoolResponse
			a.Default.DefaultBool(ctx, defaults.BoolRequest{}, &resp)
			want = resp.PlanValue
		case schema.Int64Attribute:
			if a.Default == nil {
				continue
			}
			var resp defaults.Int64Response
			a.Default.DefaultInt64(ctx, defaults.Int64Request{}, &resp)
			want = resp.PlanValue
		case schema.SetAttribute:
			if a.Default == nil {
				continue
			}
			var resp defaults.SetResponse
			a.Default.DefaultSet(ctx, defaults.SetRequest{}, &resp)
			want = resp.PlanValue
		default:
			continue
		}
		var got attr.Value
		if diags := state.GetAttribute(ctx, path.Root(name), &got); diags.HasError() {
			t.Fatal(diags)
		}
		if !got.Equal(want) {
			t.Errorf("%s: server default %s, schema default %s", name, got, want)
		}
		checked++
	}
	if checked == 0 {
		t.Error("no defaults checked")
	}
}

func TestMailRuleServerDefaults(t *testing.T) {
	var r api.MailRule
	if err := json.Unmarshal([]byte(mailRuleServerResponse), &r); err != nil {
		t.Fatal(err)
	}
	var m mailRuleModel
	if diags := m.fromAPI(t.Context(), r, mailRuleModel{}); diags.HasError() {
		t.Fatal(diags)
	}
	mailCheckDefaults(t, mailResourceSchema(t, NewMailRuleResource()), m)

	// Unset optional attributes read back as null.
	for name, v := range map[string]attr.Value{
		"filter_from": m.FilterFrom, "filter_to": m.FilterTo, "filter_subject": m.FilterSubject, "filter_body": m.FilterBody,
		"filter_attachment_filename_include": m.FilterAttachmentFilenameInclude,
		"filter_attachment_filename_exclude": m.FilterAttachmentFilenameExclude,
		"action_parameter":                   m.ActionParameter, "assign_correspondent": m.AssignCorrespondent,
		"assign_document_type": m.AssignDocumentType,
	} {
		if !v.IsNull() {
			t.Errorf("%s = %s, want null", name, v)
		}
	}
}

func TestMailAccountServerDefaults(t *testing.T) {
	var a api.MailAccount
	if err := json.Unmarshal([]byte(mailAccountServerResponse), &a); err != nil {
		t.Fatal(err)
	}
	var m mailAccountResourceModel
	if diags := m.fromAPI(t.Context(), a, ownerPermissionsModel{}); diags.HasError() {
		t.Fatal(diags)
	}
	mailCheckDefaults(t, mailResourceSchema(t, NewMailAccountResource()), m)
}

func TestMailAccountModel(t *testing.T) {
	ctx := t.Context()
	m := mailAccountModel{
		Name:         types.StringValue("Scans"),
		IMAPServer:   types.StringValue("imap.example.com"),
		IMAPPort:     types.Int64Value(143),
		IMAPSecurity: types.StringValue("starttls"),
		Username:     types.StringValue("scans@example.com"),
		CharacterSet: types.StringValue("US-ASCII"),
		IsToken:      types.BoolValue(true),
		ownerPermissionsModel: ownerPermissionsModel{
			Owner:        types.Int64Value(5),
			ViewUsers:    int64SetValue([]int64{6}),
			ViewGroups:   int64SetValue(nil),
			ChangeUsers:  int64SetValue(nil),
			ChangeGroups: int64SetValue([]int64{7}),
		},
	}
	req, diags := m.toRequest(ctx)
	if diags.HasError() {
		t.Fatal(diags)
	}
	if req.IMAPSecurity != 3 || req.IMAPPort != 143 || req.CharacterSet != "US-ASCII" || !req.IsToken || req.Password != "" ||
		req.Owner == nil || *req.Owner != 5 || len(req.SetPermissions.View.Groups) != 1 || len(req.SetPermissions.Change.Groups) != 1 {
		t.Errorf("request: %+v", req)
	}

	// The server's answer to that request reads back as the same model.
	port := int64(143)
	owner := int64(5)
	a := api.MailAccount{
		ID: 9, Name: req.Name, IMAPServer: req.IMAPServer, IMAPPort: &port, IMAPSecurity: req.IMAPSecurity,
		Username: req.Username, CharacterSet: req.CharacterSet, IsToken: req.IsToken, AccountType: api.MailAccountTypeIMAP,
		Ownership: api.Ownership{Owner: &owner, Permissions: req.SetPermissions},
	}
	var got mailAccountModel
	if diags := got.fromAPI(ctx, a, m.ownerPermissionsModel); diags.HasError() {
		t.Fatal(diags)
	}
	m.ID = types.Int64Value(9)
	if !mailModelsEqual(got, m) {
		t.Errorf("round trip:\n got %+v\nwant %+v", got, m)
	}

	// Accounts without a port (possible when created in the Django admin)
	// read back with a null port instead of 0.
	a.IMAPPort = nil
	if diags := got.fromAPI(ctx, a, m.ownerPermissionsModel); diags.HasError() || !got.IMAPPort.IsNull() {
		t.Errorf("port without value: %s %v", got.IMAPPort, diags)
	}
}

func TestMailRuleModelRoundTrip(t *testing.T) {
	ctx := t.Context()
	m := mailRuleModel{
		Name:                            types.StringValue("Invoices"),
		Account:                         types.Int64Value(3),
		Enabled:                         types.BoolValue(false),
		Folder:                          types.StringValue("INBOX.Invoices"),
		FilterFrom:                      types.StringValue("billing@example.com"),
		FilterTo:                        types.StringNull(),
		FilterSubject:                   types.StringValue(""),
		FilterBody:                      types.StringValue("invoice"),
		FilterAttachmentFilenameInclude: types.StringValue("*.pdf"),
		FilterAttachmentFilenameExclude: types.StringNull(),
		MaximumAge:                      types.Int64Value(0),
		Action:                          types.StringValue("move"),
		ActionParameter:                 types.StringValue("INBOX.Done"),
		AssignTitleFrom:                 types.StringValue("attachment_filename"),
		AssignTags:                      int64SetValue([]int64{4, 2}),
		AssignCorrespondentFrom:         types.StringValue("custom"),
		AssignCorrespondent:             types.Int64Value(8),
		AssignDocumentType:              types.Int64Null(),
		AssignOwnerFromRule:             types.BoolValue(false),
		Order:                           types.Int64Value(-3),
		AttachmentType:                  types.StringValue("everything"),
		ConsumptionScope:                types.StringValue("eml_only"),
		PdfLayout:                       types.StringValue("html_only"),
		StopProcessing:                  types.BoolValue(true),
		ownerPermissionsModel: ownerPermissionsModel{
			Owner:        types.Int64Value(5),
			ViewUsers:    int64SetValue(nil),
			ViewGroups:   int64SetValue([]int64{1}),
			ChangeUsers:  int64SetValue([]int64{6}),
			ChangeGroups: int64SetValue(nil),
		},
	}
	req, diags := m.toRequest(ctx)
	if diags.HasError() {
		t.Fatal(diags)
	}
	b, err := json.Marshal(req)
	if err != nil {
		t.Fatal(err)
	}
	var fields map[string]any
	if err := json.Unmarshal(b, &fields); err != nil {
		t.Fatal(err)
	}
	for name, want := range map[string]any{
		"action": 2.0, "assign_title_from": 2.0, "assign_correspondent_from": 4.0, "attachment_type": 2.0,
		"consumption_scope": 2.0, "pdf_layout": 3.0, "filter_to": nil, "filter_subject": "", "assign_document_type": nil,
		"maximum_age": 0.0, "order": -3.0,
	} {
		if got, ok := fields[name]; !ok || got != want {
			t.Errorf("request %s = %v, want %v", name, got, want)
		}
	}

	// The server echoes the request; reading it back with the model as prior
	// gives the model again ("" stays "").
	var r api.MailRule
	if err := json.Unmarshal(b, &r); err != nil {
		t.Fatal(err)
	}
	r.ID = 11
	owner := int64(5)
	r.Owner = &owner
	r.Permissions = req.SetPermissions
	var got mailRuleModel
	if diags := got.fromAPI(ctx, r, m); diags.HasError() {
		t.Fatal(diags)
	}
	m.ID = types.Int64Value(11)
	if !mailModelsEqual(got, m) {
		t.Errorf("round trip:\n got %+v\nwant %+v", got, m)
	}

	// Read without a prior (import): "" reads as null.
	if diags := got.fromAPI(ctx, r, mailRuleModel{}); diags.HasError() || !got.FilterSubject.IsNull() {
		t.Errorf("filter_subject on import = %s, want null (%v)", got.FilterSubject, diags)
	}
}

// mailModelsEqual compares two models attribute by attribute, including
// those of embedded structs (sets are not comparable with ==).
func mailModelsEqual(a, b any) bool {
	av, bv := mailModelValues(reflect.ValueOf(a)), mailModelValues(reflect.ValueOf(b))
	if len(av) != len(bv) {
		return false
	}
	for i := range av {
		if !av[i].Equal(bv[i]) {
			return false
		}
	}
	return true
}

func mailModelValues(v reflect.Value) []attr.Value {
	var out []attr.Value
	for i := range v.NumField() {
		f := v.Field(i)
		if v.Type().Field(i).Anonymous {
			out = append(out, mailModelValues(f)...)
			continue
		}
		if a, ok := f.Interface().(attr.Value); ok {
			out = append(out, a)
		}
	}
	return out
}

func TestMailOptionalString(t *testing.T) {
	s := func(v string) *string { return &v }
	for _, c := range []struct {
		name  string
		api   *string
		prior types.String
		want  types.String
	}{
		{"null", nil, types.StringNull(), types.StringNull()},
		{"empty", s(""), types.StringNull(), types.StringNull()},
		{"empty, prior empty", s(""), types.StringValue(""), types.StringValue("")},
		{"null, prior empty", nil, types.StringValue(""), types.StringValue("")},
		{"null, prior unknown", nil, types.StringUnknown(), types.StringNull()},
		{"null, prior value", nil, types.StringValue("x"), types.StringNull()},
		{"value", s("x"), types.StringNull(), types.StringValue("x")},
		{"value, prior empty", s("x"), types.StringValue(""), types.StringValue("x")},
	} {
		if got := mailOptionalString(c.api, c.prior); !got.Equal(c.want) {
			t.Errorf("%s: got %s, want %s", c.name, got, c.want)
		}
	}
}

func TestMailRuleValidate(t *testing.T) {
	str := types.StringValue
	for _, c := range []struct {
		name  string
		model mailRuleModel
		want  string // summary of the expected error, "" for none
	}{
		{"defaults", mailRuleModel{}, ""},
		{"move", mailRuleModel{Action: str("move"), ActionParameter: str("Done")}, ""},
		{"move without parameter", mailRuleModel{Action: str("move")}, "Missing action parameter"},
		{"tag with empty parameter", mailRuleModel{Action: str("tag"), ActionParameter: str("")}, "Missing action parameter"},
		{"tag", mailRuleModel{Action: str("tag"), ActionParameter: str("paperless")}, ""},
		{"apple tag", mailRuleModel{Action: str("tag"), ActionParameter: str("Apple: Green")}, ""},
		{"apple tag with bad color", mailRuleModel{Action: str("tag"), ActionParameter: str("apple:pink")}, "Invalid Apple Mail tag"},
		{"apple tag with two colons", mailRuleModel{Action: str("tag"), ActionParameter: str("apple:red:x")}, "Invalid Apple Mail tag"},
		{"delete with parameter", mailRuleModel{Action: str("delete"), ActionParameter: str("Done")}, "Action parameter not used"},
		{"default action with parameter", mailRuleModel{ActionParameter: str("Done")}, "Action parameter not used"},
		{"delete with empty parameter", mailRuleModel{Action: str("delete"), ActionParameter: str("")}, ""},
		{"unknown action", mailRuleModel{Action: types.StringUnknown(), ActionParameter: str("Done")}, ""},
		{"move with unknown parameter", mailRuleModel{Action: str("move"), ActionParameter: types.StringUnknown()}, ""},
		{"custom correspondent", mailRuleModel{AssignCorrespondentFrom: str("custom"), AssignCorrespondent: types.Int64Value(3)}, ""},
		{"custom without correspondent", mailRuleModel{AssignCorrespondentFrom: str("custom")}, "Missing correspondent"},
		{"custom with unknown correspondent", mailRuleModel{AssignCorrespondentFrom: str("custom"), AssignCorrespondent: types.Int64Unknown()}, ""},
		{"correspondent without custom", mailRuleModel{AssignCorrespondent: types.Int64Value(3)}, "Correspondent not used"},
		{"correspondent with email", mailRuleModel{AssignCorrespondentFrom: str("email"), AssignCorrespondent: types.Int64Value(3)}, "Correspondent not used"},
		{"correspondent with unknown source", mailRuleModel{AssignCorrespondentFrom: types.StringUnknown(), AssignCorrespondent: types.Int64Value(3)}, ""},
	} {
		diags := c.model.validate()
		switch {
		case c.want == "" && diags.HasError():
			t.Errorf("%s: unexpected errors %v", c.name, diags)
		case c.want != "" && (len(diags) != 1 || diags[0].Summary() != c.want):
			t.Errorf("%s: got %v, want one error %q", c.name, diags, c.want)
		}
	}
}
