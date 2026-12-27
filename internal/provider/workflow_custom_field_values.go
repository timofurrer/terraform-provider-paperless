// Copyright Timo Furrer 2026
// SPDX-License-Identifier: MPL-2.0

package provider

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"maps"
	"reflect"
	"regexp"
	"slices"
	"strconv"
	"time"
	"unicode/utf8"

	"github.com/hashicorp/terraform-plugin-framework/attr"
	"github.com/hashicorp/terraform-plugin-framework/diag"
	"github.com/hashicorp/terraform-plugin-framework/path"
	"github.com/hashicorp/terraform-plugin-framework/types"
	"github.com/timofurrer/terraform-provider-paperless/internal/api"
)

// Values of assign_custom_fields_values
//
// The API takes an object of custom field IDs and values, whose JSON type
// depends on the data type of the field. It stores anything: with a value of
// the wrong type (even "true" instead of true) Paperless-ngx later fails to
// consume every document the workflow applies to. So the values, which are
// strings in HCL because map elements must have one type, are checked and
// converted according to the data type before the workflow is written.
//
// This cannot happen in the plan: the custom field may be created, or get the
// select option, in the same apply.

// customFieldIDRegexp matches the keys of assign_custom_fields_values.
var customFieldIDRegexp = regexp.MustCompile(`^[1-9][0-9]*$`)

// customFieldMonetaryRegexp matches the monetary values Paperless-ngx accepts
// (documents/validators.py): at most 12 digits, or a currency code and an
// amount with decimals.
var customFieldMonetaryRegexp = regexp.MustCompile(`^(-?[0-9]{1,10}(\.[0-9]{1,2})?|[A-Z]{3}-?[0-9]+\.[0-9]{1,2})$`)

// workflowCustomFieldValues returns the values of assign_custom_fields_values
// for each action, as sent to the API. It reads the custom fields to find out
// their data types.
func workflowCustomFieldValues(ctx context.Context, c *api.Client, actions []workflowActionModel) ([]map[string]json.RawMessage, diag.Diagnostics) {
	var diags diag.Diagnostics
	fields := map[string]*api.CustomField{}
	out := make([]map[string]json.RawMessage, len(actions))
	for i, a := range actions {
		if !wfIsSet(a.AssignCustomFieldsValues) {
			continue
		}
		values := map[string]string{}
		diags.Append(a.AssignCustomFieldsValues.ElementsAs(ctx, &values, false)...)
		out[i] = make(map[string]json.RawMessage, len(values))
		for _, key := range slices.Sorted(maps.Keys(values)) {
			p := path.Root("action").AtListIndex(i).AtName("assign_custom_fields_values").AtMapKey(key)
			if fields[key] == nil {
				id, err := parseImportID(key)
				if err != nil {
					diags.AddAttributeError(p, "Invalid custom field ID", err.Error())
					continue
				}
				var f api.CustomField
				if err := c.Get(ctx, objectPath(api.CustomFieldsPath, id), nil, &f); err != nil {
					diags.AddAttributeError(p, "Error reading custom field",
						fmt.Sprintf("Could not read custom field %d to check its value: %s", id, err))
					continue
				}
				fields[key] = &f
			}
			raw, err := customFieldValueToAPI(*fields[key], values[key])
			if err != nil {
				diags.AddAttributeError(p, "Invalid custom field value",
					fmt.Sprintf("The value %q does not fit the custom field %q of type `%s`: %s.",
						values[key], fields[key].Name, fields[key].DataType, err))
				continue
			}
			out[i][key] = raw
		}
	}
	return out, diags
}

// customFieldValueToAPI checks value against the data type of the custom
// field and returns the JSON the API expects.
func customFieldValueToAPI(f api.CustomField, value string) (json.RawMessage, error) {
	maxLength := func(n int) error {
		if l := utf8.RuneCountInString(value); l > n {
			return fmt.Errorf("must be at most %d characters long, got %d", n, l)
		}
		return nil
	}

	var err error
	switch f.DataType {
	// The JSON value is the string itself.
	case "string":
		err = maxLength(128)
	case "url":
		err = maxLength(200)
	case "longtext":
	case "date":
		if _, parseErr := time.Parse(time.DateOnly, value); parseErr != nil {
			err = errors.New("must be a date in the form YYYY-MM-DD")
		}
	case api.CustomFieldTypeMonetary:
		if !customFieldMonetaryRegexp.MatchString(value) {
			err = errors.New("must be an amount such as 12.30, or with a currency code and decimals such as EUR12.30")
		}
	case api.CustomFieldTypeSelect:
		err = checkCustomFieldOption(f, value)

	// The value is the JSON itself.
	case "boolean":
		if value != "true" && value != "false" {
			return nil, errors.New("must be true or false")
		}
		return json.RawMessage(value), nil
	case "integer":
		if n, parseErr := strconv.ParseInt(value, 10, 32); parseErr != nil || strconv.FormatInt(n, 10) != value {
			return nil, errors.New("must be a whole number between -2147483648 and 2147483647")
		}
		return json.RawMessage(value), nil
	case "float":
		if _, parseErr := strconv.ParseFloat(value, 64); parseErr != nil || !json.Valid([]byte(value)) {
			return nil, errors.New("must be a number")
		}
		return json.RawMessage(value), nil
	case "documentlink":
		var ids []int64
		if parseErr := json.Unmarshal([]byte(value), &ids); parseErr != nil || len(ids) == 0 {
			return nil, errors.New("must be a JSON list of document IDs, e.g. jsonencode([12, 34])")
		}
		return json.Marshal(ids)
	default:
		return nil, errors.New("this provider version does not know the data type")
	}
	if err != nil {
		return nil, err
	}
	return json.Marshal(value)
}

func checkCustomFieldOption(f api.CustomField, value string) error {
	var options []api.CustomFieldSelectOption
	if f.ExtraData != nil {
		options = f.ExtraData.SelectOptions
	}
	for _, o := range options {
		if o.ID == value {
			return nil
		}
	}
	for _, o := range options {
		if o.Label == value {
			return fmt.Errorf("must be the ID of a select option, not its label; the ID of this option is %q", o.ID)
		}
	}
	return errors.New("must be the ID of one of the select options")
}

// workflowCustomFieldValuesFromAPI returns assign_custom_fields_values for the
// values returned by the API. prior is used as in the wfNested* helpers.
//
// Values of fields that are not in assigned have no effect and are left out,
// as are null values, which mean the same as no value: the web UI stores
// both.
func workflowCustomFieldValuesFromAPI(values map[string]json.RawMessage, assigned []int64, prior types.Map) types.Map {
	elems := map[string]attr.Value{}
	for _, id := range assigned {
		key := strconv.FormatInt(id, 10)
		raw := bytes.TrimSpace(values[key])
		if len(raw) == 0 || string(raw) == "null" || string(raw) == `""` {
			continue
		}
		var p types.String
		if wfIsSet(prior) {
			p, _ = prior.Elements()[key].(types.String)
		}
		elems[key] = customFieldValueFromAPI(raw, p)
	}
	priorEmpty := wfIsSet(prior) && len(prior.Elements()) == 0
	if len(elems) == 0 && !priorEmpty {
		return types.MapNull(types.StringType)
	}
	return types.MapValueMust(types.StringType, elems)
}

// customFieldValueFromAPI converts a value to a string: strings as they are,
// anything else as JSON. It keeps prior if that is the same value written
// differently, such as 1.50 for 1.5.
func customFieldValueFromAPI(raw json.RawMessage, prior types.String) types.String {
	var s string
	if err := json.Unmarshal(raw, &s); err == nil {
		return types.StringValue(s)
	}
	if wfIsSet(prior) {
		var got, want any
		if json.Unmarshal(raw, &got) == nil && json.Unmarshal([]byte(prior.ValueString()), &want) == nil && reflect.DeepEqual(got, want) {
			return prior
		}
	}
	var compact bytes.Buffer
	if err := json.Compact(&compact, raw); err != nil {
		return types.StringValue(string(raw))
	}
	return types.StringValue(compact.String())
}

// validateWorkflowCustomFieldValues checks the keys of
// assign_custom_fields_values: Paperless-ngx ignores values of custom fields
// that are not in assign_custom_fields.
func validateWorkflowCustomFieldValues(a workflowActionModel, p path.Path) diag.Diagnostics {
	var diags diag.Diagnostics
	if !wfIsSet(a.AssignCustomFieldsValues) || a.AssignCustomFields.IsUnknown() {
		return diags
	}
	assigned := map[string]bool{}
	allKnown := true
	for _, e := range a.AssignCustomFields.Elements() {
		id, _ := e.(types.Int64)
		if id.IsUnknown() {
			allKnown = false
			continue
		}
		assigned[strconv.FormatInt(id.ValueInt64(), 10)] = true
	}
	for _, key := range slices.Sorted(maps.Keys(a.AssignCustomFieldsValues.Elements())) {
		at := p.AtName("assign_custom_fields_values").AtMapKey(key)
		switch {
		case !customFieldIDRegexp.MatchString(key):
			diags.AddAttributeError(at, "Invalid custom field ID",
				fmt.Sprintf("The keys of `assign_custom_fields_values` are custom field IDs, got %q. Put a reference in "+
					"parentheses: `(paperless_custom_field.example.id) = \"value\"`.", key))
		case allKnown && !assigned[key]:
			diags.AddAttributeError(at, "Value of a custom field that is not assigned",
				fmt.Sprintf("Custom field %s has a value, but is not in `assign_custom_fields`: Paperless-ngx would ignore the value.", key))
		}
	}
	return diags
}
