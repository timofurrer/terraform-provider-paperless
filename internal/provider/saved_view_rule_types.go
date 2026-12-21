// Copyright Timo Furrer 2026
// SPDX-License-Identifier: MPL-2.0

package provider

import (
	"fmt"
	"regexp"
	"strings"
)

// Filter rule types of saved views.
//
// The API stores a rule as an integer type (RuleTypeEnum, the RULE_TYPES of
// SavedViewFilterRule in documents/models.py) and a string value. Only the web
// UI interprets them: src-ui/src/app/utils/query-params.ts turns the rules
// into query parameters of the document list, as described by
// FILTER_RULE_TYPES in src-ui/src/app/data/filter-rule-type.ts. The HCL names
// are the FILTER_* constant names of that file in lower case without the
// prefix (FILTER_HAS_TAGS_ANY is has_tags_any); they describe what a rule
// does more accurately than the labels in models.py (rule 38, "has custom
// fields", is FILTER_HAS_CUSTOM_FIELDS_ALL).

// savedViewRuleValueKind is the kind of value a filter rule type takes.
type savedViewRuleValueKind int

const (
	// savedViewRuleText is free text.
	savedViewRuleText savedViewRuleValueKind = iota
	// savedViewRuleNumber is a non-negative integer (an ASN, a year, a
	// document or user ID).
	savedViewRuleNumber
	// savedViewRuleIDs is an object ID; the web UI joins the values of all
	// rules of the type with commas, so a comma-separated list of IDs works
	// as well (the web UI itself writes one for owner_any and
	// owner_does_not_include).
	savedViewRuleIDs
	// savedViewRuleNullableID is an object ID, or null for "not set" and -1
	// for "set to anything": the web UI sends correspondent__isnull=1 or 0
	// instead of the ID then.
	savedViewRuleNullableID
	// savedViewRuleBool is "true" or "false".
	savedViewRuleBool
	// savedViewRuleDate is a date in the form YYYY-MM-DD.
	savedViewRuleDate
)

// savedViewRuleValueFormats are the value formats the provider accepts per
// kind, checked when planning. Text accepts anything.
var savedViewRuleValueFormats = map[savedViewRuleValueKind]struct {
	re   *regexp.Regexp
	what string
}{
	savedViewRuleNumber:     {regexp.MustCompile(`^[0-9]+$`), "a non-negative integer"},
	savedViewRuleIDs:        {regexp.MustCompile(`^[0-9]+(,[0-9]+)*$`), "an ID or a comma-separated list of IDs"},
	savedViewRuleNullableID: {regexp.MustCompile(`^([0-9]+|-1)$`), `an ID, "-1" (set to anything) or null (not set)`},
	savedViewRuleBool:       {regexp.MustCompile(`^(true|false)$`), `"true" or "false"`},
	savedViewRuleDate:       {regexp.MustCompile(`^[0-9]{4}-[0-9]{2}-[0-9]{2}$`), "a date in the form YYYY-MM-DD"},
}

// savedViewRuleType is one filter rule type: the HCL name, the API value, the
// kind of value it takes and a description for the documentation.
type savedViewRuleType struct {
	name        string
	value       int64
	kind        savedViewRuleValueKind
	description string
}

// savedViewRuleTypes is the single list of filter rule types, grouped as in
// the filter bar of the web UI.
var savedViewRuleTypes = []savedViewRuleType{
	// Text search.
	{"simple_text", 49, savedViewRuleText, "Title or content contains the text."},
	{"simple_title", 48, savedViewRuleText, "Title contains the text."},
	{"title_content", 19, savedViewRuleText, "Title or content contains the text. Older form of `simple_text`, which the web UI treats the same."},
	{"title", 0, savedViewRuleText, "Title contains the text. Older form of `simple_title`, which the web UI treats the same."},
	{"content", 1, savedViewRuleText, "Content contains the text."},
	{"fulltext_query", 20, savedViewRuleText, "Matches the full text query of the advanced search, e.g. `created:[-1 month to now]`."},
	{"fulltext_morelike", 21, savedViewRuleNumber, "Documents similar to the document with this ID."},
	{"mime_type", 47, savedViewRuleText, "MIME type contains the text, e.g. `application/pdf`."},
	{"custom_fields_text", 36, savedViewRuleText, "A custom field value contains the text. No longer offered by the web UI."},
	{"custom_fields_query", 42, savedViewRuleText, "Matches the [custom field query](https://docs.paperless-ngx.com/api/#filtering-by-custom-fields), JSON-encoded, e.g. `jsonencode([\"Invoice number\", \"exists\", true])`."},
	{"has_duplicates", 50, savedViewRuleBool, "Whether the document has duplicates."},
	// Archive serial number.
	{"asn", 2, savedViewRuleNumber, "Archive serial number is the value."},
	{"asn_gt", 23, savedViewRuleNumber, "Archive serial number is greater than the value."},
	{"asn_lt", 24, savedViewRuleNumber, "Archive serial number is less than the value."},
	{"asn_isnull", 18, savedViewRuleBool, "Whether the document has no archive serial number."},
	// Tags.
	{"has_tags_all", 6, savedViewRuleIDs, "Has the tag with this ID; with several rules, all of the tags."},
	{"has_tags_any", 22, savedViewRuleIDs, "Has the tag with this ID; with several rules, any of the tags."},
	{"does_not_have_tag", 17, savedViewRuleIDs, "Does not have the tag with this ID (nor any other tag of such rules)."},
	{"has_any_tag", 7, savedViewRuleBool, "Whether the document has any tag at all: `\"false\"` selects documents without tags."},
	{"is_in_inbox", 5, savedViewRuleBool, "Whether the document has an inbox tag (`\"true\"`) or none (`\"false\"`)."},
	// Correspondents, document types, storage paths.
	{"correspondent", 3, savedViewRuleNullableID, "Correspondent is the one with this ID; null: no correspondent, `\"-1\"`: any correspondent."},
	{"has_correspondent_any", 26, savedViewRuleIDs, "Correspondent is the one with this ID; with several rules, any of them."},
	{"does_not_have_correspondent", 27, savedViewRuleIDs, "Correspondent is not the one with this ID (nor any other of such rules)."},
	{"document_type", 4, savedViewRuleNullableID, "Document type is the one with this ID; null: no document type, `\"-1\"`: any document type."},
	{"has_document_type_any", 28, savedViewRuleIDs, "Document type is the one with this ID; with several rules, any of them."},
	{"does_not_have_document_type", 29, savedViewRuleIDs, "Document type is not the one with this ID (nor any other of such rules)."},
	{"storage_path", 25, savedViewRuleNullableID, "Storage path is the one with this ID; null: no storage path, `\"-1\"`: any storage path."},
	{"has_storage_path_any", 30, savedViewRuleIDs, "Storage path is the one with this ID; with several rules, any of them."},
	{"does_not_have_storage_path", 31, savedViewRuleIDs, "Storage path is not the one with this ID (nor any other of such rules)."},
	// Custom fields.
	{"has_custom_fields_all", 38, savedViewRuleIDs, "Has the custom field with this ID; with several rules, all of them. The web UI converts it to `custom_fields_query` when opening the view."},
	{"has_custom_fields_any", 39, savedViewRuleIDs, "Has the custom field with this ID; with several rules, any of them. The web UI converts it to `custom_fields_query` when opening the view."},
	{"does_not_have_custom_fields", 40, savedViewRuleIDs, "Does not have the custom field with this ID (nor any other of such rules)."},
	{"has_any_custom_fields", 41, savedViewRuleBool, "Whether the document has any custom field."},
	// Dates.
	{"created_from", 44, savedViewRuleDate, "Created on or after the date."},
	{"created_to", 43, savedViewRuleDate, "Created on or before the date."},
	{"created_after", 9, savedViewRuleDate, "Created after the date."},
	{"created_before", 8, savedViewRuleDate, "Created before the date."},
	{"created_year", 10, savedViewRuleNumber, "Created in this year."},
	{"created_month", 11, savedViewRuleNumber, "Created in this month (1 to 12)."},
	{"created_day", 12, savedViewRuleNumber, "Created on this day of the month."},
	{"added_from", 46, savedViewRuleDate, "Added on or after the date."},
	{"added_to", 45, savedViewRuleDate, "Added on or before the date."},
	{"added_after", 14, savedViewRuleDate, "Added after the date."},
	{"added_before", 13, savedViewRuleDate, "Added before the date."},
	{"modified_after", 16, savedViewRuleDate, "Modified after the date."},
	{"modified_before", 15, savedViewRuleDate, "Modified before the date."},
	// Owner and sharing.
	{"owner", 32, savedViewRuleNumber, "Owned by the user with this ID."},
	{"owner_any", 33, savedViewRuleIDs, "Owned by one of the users with these IDs."},
	{"owner_does_not_include", 35, savedViewRuleIDs, "Not owned by any of the users with these IDs."},
	{"owner_isnull", 34, savedViewRuleBool, "Whether the document has no owner."},
	{"shared_by_user", 37, savedViewRuleIDs, "Owned by the user with this ID and shared with other users or groups (the web UI writes the ID of the current user: \"shared by me\")."},
}

// savedViewRuleTypeEnum maps the rule type names to the API integers.
var savedViewRuleTypeEnum = func() intEnum {
	values := make([]enumValue, 0, len(savedViewRuleTypes))
	for _, rt := range savedViewRuleTypes {
		values = append(values, enumValue{rt.name, rt.value})
	}
	return newIntEnum("saved view filter rule type", values...)
}()

// savedViewRuleTypeByName returns the rule type with the HCL name.
func savedViewRuleTypeByName(name string) (savedViewRuleType, bool) {
	for _, rt := range savedViewRuleTypes {
		if rt.name == name {
			return rt, true
		}
	}
	return savedViewRuleType{}, false
}

// checkValue returns an error message when value (nil for null) is not
// valid for the rule type, or "" when it is.
func (rt savedViewRuleType) checkValue(value *string) string {
	if value == nil {
		if rt.kind == savedViewRuleNullableID {
			return ""
		}
		return fmt.Sprintf("Filter rule type %q needs a value.", rt.name)
	}
	format, ok := savedViewRuleValueFormats[rt.kind]
	if !ok || format.re.MatchString(*value) {
		return ""
	}
	return fmt.Sprintf("The value of filter rule type %q must be %s, got %q.", rt.name, format.what, *value)
}

// savedViewRuleTypesMarkdown documents the rule types as a Markdown table.
func savedViewRuleTypesMarkdown() string {
	valueKinds := map[savedViewRuleValueKind]string{
		savedViewRuleText:       "text",
		savedViewRuleNumber:     "number",
		savedViewRuleIDs:        "IDs",
		savedViewRuleNullableID: "ID, `\"-1\"` or null",
		savedViewRuleBool:       "`\"true\"` or `\"false\"`",
		savedViewRuleDate:       "date `YYYY-MM-DD`",
	}
	var b strings.Builder
	b.WriteString("| `rule_type` | `value` | Documents shown |\n|---|---|---|\n")
	for _, rt := range savedViewRuleTypes {
		fmt.Fprintf(&b, "| `%s` | %s | %s |\n", rt.name, valueKinds[rt.kind], rt.description)
	}
	return b.String()
}
