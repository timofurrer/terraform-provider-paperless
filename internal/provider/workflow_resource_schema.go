// Copyright Timo Furrer 2026
// SPDX-License-Identifier: MPL-2.0

package provider

import (
	"fmt"
	"regexp"
	"strings"

	"github.com/hashicorp/terraform-plugin-framework-validators/int64validator"
	"github.com/hashicorp/terraform-plugin-framework-validators/listvalidator"
	"github.com/hashicorp/terraform-plugin-framework-validators/mapvalidator"
	"github.com/hashicorp/terraform-plugin-framework-validators/setvalidator"
	"github.com/hashicorp/terraform-plugin-framework-validators/stringvalidator"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/booldefault"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/int64default"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/int64planmodifier"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/planmodifier"
	"github.com/hashicorp/terraform-plugin-framework/schema/validator"
	"github.com/hashicorp/terraform-plugin-framework/types"
)

const workflowResourceDescription = `Manages a Paperless-ngx [workflow](https://docs.paperless-ngx.com/usage/#workflows).

A workflow hooks into the document pipeline: its **triggers** decide *when* it runs (for example when a document is
added, optionally only for documents matching some filters), its **actions** decide *what* it does (assign tags,
permissions and other metadata, remove them, send an e-mail or webhook, apply AI suggestions, ...). The workflow runs
when any of its triggers matches; its actions run in the order of the ` + "`action`" + ` blocks. Workflows themselves run
in the order of ` + "`order`" + `.

Each trigger and action belongs to exactly one workflow. Every change sends the complete list of triggers and actions,
which Paperless-ngx stores as new rows (with new internal IDs) in place of the old ones.

In ` + "`trigger`" + ` and ` + "`action`" + ` blocks, an attribute that is not set takes the Paperless-ngx default (no filter,
nothing to assign or remove, ` + "`false`" + `, ...) and is null in the state. Attributes that do not apply to the
trigger or action ` + "`type`" + ` (and would be ignored by Paperless-ngx) are rejected when planning; ` + "`sources`" + ` on a
trigger other than ` + "`consumption_started`" + ` only causes a warning.

Workflows have no owner or object permissions: every user allowed to change workflows sees all of them. Managing
workflows needs a token of a user with the workflow permissions (` + "`view_workflow`" + `, ` + "`add_workflow`" + `, ...).`

// workflowOnlyFor returns the sentence that lists the trigger types an
// attribute applies to.
func workflowOnlyFor(triggerTypes ...string) string {
	return " Only for " + workflowMarkdownList(triggerTypes) + " triggers."
}

// workflowNonBlank matches strings with at least one non-whitespace character.
var workflowNonBlank = regexp.MustCompile(`\S`)

var workflowDocumentTriggerTypes = []string{workflowTriggerDocumentAdded, workflowTriggerDocumentUpdated, workflowTriggerScheduled, workflowTriggerManual}

func workflowIDSet(description string) schema.SetAttribute {
	return schema.SetAttribute{
		MarkdownDescription: description,
		ElementType:         types.Int64Type,
		Optional:            true,
		Validators:          idSetValidators(),
	}
}

func workflowID(description string) schema.Int64Attribute {
	return schema.Int64Attribute{
		MarkdownDescription: description,
		Optional:            true,
		Validators:          []validator.Int64{int64validator.AtLeast(1)},
	}
}

func workflowBool(description string) schema.BoolAttribute {
	return schema.BoolAttribute{
		MarkdownDescription: description,
		Optional:            true,
	}
}

func workflowResourceSchema() schema.Schema {
	documentFilters := workflowOnlyFor(workflowDocumentTriggerTypes...)
	consumptionOnly := workflowOnlyFor(workflowTriggerConsumptionStarted)
	scheduledOnly := workflowOnlyFor(workflowTriggerScheduled)
	assignment := fmt.Sprintf(" Only for `%s` actions.", workflowActionAssignment)
	removal := fmt.Sprintf(" Only for `%s` actions.", workflowActionRemoval)
	ai := fmt.Sprintf(" Only for `%s` actions.", workflowActionApplyAISuggestions)

	return schema.Schema{
		MarkdownDescription: workflowResourceDescription,
		Attributes: map[string]schema.Attribute{
			"id": schema.Int64Attribute{
				MarkdownDescription: "ID of the workflow.",
				Computed:            true,
				PlanModifiers:       []planmodifier.Int64{int64planmodifier.UseStateForUnknown()},
			},
			"name": schema.StringAttribute{
				MarkdownDescription: "Name of the workflow, unique within the Paperless-ngx instance.",
				Required:            true,
				Validators:          []validator.String{stringvalidator.LengthBetween(1, 256)},
			},
			"order": schema.Int64Attribute{
				MarkdownDescription: "Position of the workflow when several workflows run on the same document: lower values run first. " +
					"Workflows with the same order run in an unspecified order. Defaults to `0`.",
				Optional: true,
				Computed: true,
				Default:  int64default.StaticInt64(workflowDefaultOrder),
			},
			"enabled": schema.BoolAttribute{
				MarkdownDescription: "Whether the workflow runs. Defaults to `true`.",
				Optional:            true,
				Computed:            true,
				Default:             booldefault.StaticBool(workflowDefaultEnabled),
			},
		},
		Blocks: map[string]schema.Block{
			"trigger": schema.ListNestedBlock{
				MarkdownDescription: "When the workflow runs; at least one. The workflow runs when any of its triggers matches. " +
					"All filters set in a trigger must match. See [workflow triggers](https://docs.paperless-ngx.com/usage/#workflow-triggers).",
				Validators: []validator.List{listvalidator.IsRequired(), listvalidator.SizeAtLeast(1)},
				NestedObject: schema.NestedBlockObject{
					Attributes: map[string]schema.Attribute{
						"type": schema.StringAttribute{
							MarkdownDescription: "The event that triggers the workflow: one of " + workflowTriggerTypeEnum.Markdown() + ". " +
								"`consumption_started` runs before a new document is consumed (only the source, file name, path and mail rule are known), " +
								"`document_added` after a new document was consumed, `document_updated` when a document is saved, " +
								"`scheduled` on a date relative to a date field of existing documents (checked hourly), " +
								"and `manual` only when a user runs the workflow on selected documents.",
							Required:   true,
							Validators: []validator.String{workflowTriggerTypeEnum.Validator()},
						},
						"sources": schema.SetAttribute{
							MarkdownDescription: "Only documents from these sources: " + workflowTriggerSourceEnum.Markdown() + ". " +
								"Not set or empty matches every source." + consumptionOnly + " " +
								"Paperless-ngx ignores the sources of other triggers, as it no longer knows the source of a document after consumption; " +
								"the provider warns about them.",
							ElementType: types.StringType,
							Optional:    true,
							Validators:  []validator.Set{setvalidator.ValueStringsAre(workflowTriggerSourceEnum.Validator())},
						},
						"filter_filename": schema.StringAttribute{
							MarkdownDescription: "Only documents whose original file name matches this pattern, case-insensitive. " +
								"Wildcards such as `*.pdf` or `*invoice*` are allowed.",
							Optional:   true,
							Validators: []validator.String{stringvalidator.LengthAtMost(256)},
						},
						"filter_path": schema.StringAttribute{
							MarkdownDescription: "Only documents whose path in the consumption directory matches this pattern. " +
								"Wildcards (`*`) are allowed." + consumptionOnly,
							Optional:   true,
							Validators: []validator.String{stringvalidator.LengthAtMost(256)},
						},
						"filter_mailrule": workflowID("Only documents fetched by the mail rule with this ID." + consumptionOnly +
							" A `consumption_started` trigger needs at least one of `filter_filename`, `filter_path` and `filter_mailrule`."),
						"matching_algorithm": schema.StringAttribute{
							MarkdownDescription: "How the document content is matched against `match`: one of " +
								workflowTriggerMatchingAlgorithmEnum.Markdown() + ". Defaults to `none` (no content matching). " +
								"See [matching](https://docs.paperless-ngx.com/advanced_usage/#matching)." + documentFilters,
							Optional:   true,
							Validators: []validator.String{workflowTriggerMatchingAlgorithmEnum.Validator()},
						},
						"match": schema.StringAttribute{
							MarkdownDescription: "Words, phrase or regular expression to match the document content against, see `matching_algorithm`." + documentFilters,
							Optional:            true,
							Validators:          []validator.String{stringvalidator.LengthAtMost(256)},
						},
						"is_insensitive":                workflowBool("Whether `match` is case-insensitive. Defaults to `true`." + documentFilters),
						"filter_has_tags":               workflowIDSet("Only documents that have at least one of the tags with these IDs." + documentFilters),
						"filter_has_all_tags":           workflowIDSet("Only documents that have all of the tags with these IDs." + documentFilters),
						"filter_has_not_tags":           workflowIDSet("Only documents that have none of the tags with these IDs." + documentFilters),
						"filter_has_correspondent":      workflowID("Only documents with the correspondent with this ID." + documentFilters),
						"filter_has_any_correspondents": workflowIDSet("Only documents with one of the correspondents with these IDs." + documentFilters),
						"filter_has_not_correspondents": workflowIDSet("Only documents with none of the correspondents with these IDs." + documentFilters),
						"filter_has_document_type":      workflowID("Only documents with the document type with this ID." + documentFilters),
						"filter_has_any_document_types": workflowIDSet("Only documents with one of the document types with these IDs." + documentFilters),
						"filter_has_not_document_types": workflowIDSet("Only documents with none of the document types with these IDs." + documentFilters),
						"filter_has_storage_path":       workflowID("Only documents with the storage path with this ID." + documentFilters),
						"filter_has_any_storage_paths":  workflowIDSet("Only documents with one of the storage paths with these IDs." + documentFilters),
						"filter_has_not_storage_paths":  workflowIDSet("Only documents with none of the storage paths with these IDs." + documentFilters),
						"filter_custom_field_query": schema.StringAttribute{
							MarkdownDescription: "Only documents matching this custom field query, JSON-encoded as in the " +
								"[`custom_field_query` document filter](https://docs.paperless-ngx.com/api/#filtering-by-custom-fields), " +
								"for example `jsonencode([\"Invoice number\", \"exists\", true])`." + documentFilters,
							Optional:   true,
							Validators: []validator.String{stringvalidator.LengthAtLeast(1)},
						},
						"schedule_date_field": schema.StringAttribute{
							MarkdownDescription: "The document date the schedule is relative to: one of " + workflowMarkdownList(workflowScheduleDateFields) + ". " +
								"`custom_field` uses the date custom field in `schedule_date_custom_field`. Defaults to `added`." + scheduledOnly,
							Optional:   true,
							Validators: []validator.String{stringvalidator.OneOf(workflowScheduleDateFields...)},
						},
						"schedule_date_custom_field": workflowID("ID of the date custom field the schedule is relative to; " +
							"required when `schedule_date_field` is `custom_field`." + scheduledOnly),
						"schedule_offset_days": schema.Int64Attribute{
							MarkdownDescription: "Days after (positive) or before (negative) the date in `schedule_date_field` at which the workflow runs. " +
								"Defaults to `0`." + scheduledOnly,
							Optional:   true,
							Validators: []validator.Int64{int64validator.Between(-2147483648, 2147483647)},
						},
						"schedule_is_recurring": workflowBool("Whether the workflow runs again every `schedule_recurring_interval_days` days. " +
							"Defaults to `false`." + scheduledOnly),
						"schedule_recurring_interval_days": schema.Int64Attribute{
							MarkdownDescription: "Days between two runs of a recurring schedule. Defaults to `1`." + scheduledOnly,
							Optional:            true,
							Validators:          []validator.Int64{int64validator.Between(1, 2147483647)},
						},
					},
				},
			},
			"action": schema.ListNestedBlock{
				MarkdownDescription: "What the workflow does; at least one. Actions run in the order of the blocks. " +
					"Later assignments override earlier ones, except for tags, custom fields and permissions, which are merged. " +
					"See [workflow actions](https://docs.paperless-ngx.com/usage/#workflow-actions).",
				Validators: []validator.List{listvalidator.IsRequired(), listvalidator.SizeAtLeast(1)},
				NestedObject: schema.NestedBlockObject{
					Attributes: map[string]schema.Attribute{
						"type": schema.StringAttribute{
							MarkdownDescription: "What the action does: one of " + workflowActionTypeEnum.Markdown() + ". " +
								"`assignment` sets metadata and permissions (`assign_*`), `removal` removes them (`remove_*`), " +
								"`email` sends an e-mail (`email` block, needs e-mail sending configured on the server), " +
								"`webhook` sends a POST request (`webhook` block), " +
								"`password_removal` removes the password protection of PDFs (`passwords`), " +
								"`move_to_trash` moves the document to the trash (always at the end of the run, whatever its position), " +
								"`remote_ocr` sends the document to the remote OCR engine (needs a `consumption_started` trigger), and " +
								"`apply_ai_suggestions` applies the suggestions of the configured AI service (`ai_*`; needs AI features enabled " +
								"on the server and a trigger other than `consumption_started`).",
							Required:   true,
							Validators: []validator.String{workflowActionTypeEnum.Validator()},
						},
						"assign_title": schema.StringAttribute{
							MarkdownDescription: "Title to set, a Jinja2 template that can use " +
								"[workflow placeholders](https://docs.paperless-ngx.com/usage/#workflow-placeholders) such as `{{ correspondent }}`." + assignment,
							Optional: true,
						},
						"assign_tags":          workflowIDSet("IDs of tags to add." + assignment),
						"assign_correspondent": workflowID("ID of the correspondent to set." + assignment),
						"assign_document_type": workflowID("ID of the document type to set." + assignment),
						"assign_storage_path":  workflowID("ID of the storage path to set." + assignment),
						"assign_owner":         workflowID("ID of the user to make the owner of the document." + assignment),
						"assign_view_users":    workflowIDSet("IDs of users to grant view permission on the document." + assignment),
						"assign_view_groups":   workflowIDSet("IDs of groups to grant view permission on the document." + assignment),
						"assign_change_users":  workflowIDSet("IDs of users to grant change (and view) permission on the document." + assignment),
						"assign_change_groups": workflowIDSet("IDs of groups to grant change (and view) permission on the document." + assignment),
						"assign_custom_fields": workflowIDSet("IDs of custom fields to add to the document. Give them values with " +
							"`assign_custom_fields_values`." + assignment),
						"assign_custom_fields_values": schema.MapAttribute{
							MarkdownDescription: "Values for the custom fields in `assign_custom_fields`, by custom field ID; put a reference " +
								"in parentheses to use it as a key: `(paperless_custom_field.example.id) = \"value\"`. A value replaces the one " +
								"the document has; a field without a value here is added empty, or keeps its value. " +
								"The value depends on the `data_type` of the field and is checked when applying: a date is written as " +
								"`YYYY-MM-DD`, a `monetary` amount as `12.30` or `EUR12.30`, a `select` option as its ID (not its label), and " +
								"a `documentlink` as `jsonencode([12, 34])`. Placeholders are not supported." + assignment,
							ElementType: types.StringType,
							Optional:    true,
							Validators: []validator.Map{
								mapvalidator.NoNullValues(),
								// The API turns an empty string into no value.
								mapvalidator.ValueStringsAre(stringvalidator.LengthAtLeast(1)),
							},
						},
						"remove_all_tags":           workflowBool("Remove all tags. Conflicts with `remove_tags`." + removal),
						"remove_tags":               workflowIDSet("IDs of tags to remove." + removal),
						"remove_all_correspondents": workflowBool("Remove the correspondent, whichever it is. Conflicts with `remove_correspondents`." + removal),
						"remove_correspondents":     workflowIDSet("Remove the correspondent if it is one of these IDs." + removal),
						"remove_all_document_types": workflowBool("Remove the document type, whichever it is. Conflicts with `remove_document_types`." + removal),
						"remove_document_types":     workflowIDSet("Remove the document type if it is one of these IDs." + removal),
						"remove_all_storage_paths":  workflowBool("Remove the storage path, whichever it is. Conflicts with `remove_storage_paths`." + removal),
						"remove_storage_paths":      workflowIDSet("Remove the storage path if it is one of these IDs." + removal),
						"remove_all_custom_fields":  workflowBool("Remove all custom fields. Conflicts with `remove_custom_fields`." + removal),
						"remove_custom_fields":      workflowIDSet("IDs of custom fields to remove." + removal),
						"remove_all_owners":         workflowBool("Remove the owner, whoever it is. Conflicts with `remove_owners`." + removal),
						"remove_owners":             workflowIDSet("Remove the owner if it is one of the users with these IDs." + removal),
						"remove_all_permissions": workflowBool("Remove all view and change permissions. Conflicts with " +
							"`remove_view_users`, `remove_view_groups`, `remove_change_users` and `remove_change_groups`." + removal),
						"remove_view_users":    workflowIDSet("IDs of users whose view permission is removed." + removal),
						"remove_view_groups":   workflowIDSet("IDs of groups whose view permission is removed." + removal),
						"remove_change_users":  workflowIDSet("IDs of users whose change permission is removed." + removal),
						"remove_change_groups": workflowIDSet("IDs of groups whose change permission is removed." + removal),
						"passwords": schema.ListAttribute{
							MarkdownDescription: fmt.Sprintf("Passwords to try, in order, to remove the password protection of a PDF; required for and only for `%s` actions. "+
								"The decrypted file is stored as a new version of the document. Stored in the Terraform state.", workflowActionPasswordRemoval),
							ElementType: types.StringType,
							Optional:    true,
							Sensitive:   true,
							Validators: []validator.List{
								listvalidator.SizeAtLeast(1),
								listvalidator.ValueStringsAre(stringvalidator.RegexMatches(workflowNonBlank, "must not be empty or blank")),
							},
						},
						"ai_suggestion_fields": schema.SetAttribute{
							MarkdownDescription: "Which AI suggestions to apply, at least one of " + workflowMarkdownList(workflowAISuggestionFields) + "; " +
								"suggestions for other fields are discarded. Required for and only for `" + workflowActionApplyAISuggestions + "` actions.",
							ElementType: types.StringType,
							Optional:    true,
							Validators: []validator.Set{
								setvalidator.SizeAtLeast(1),
								setvalidator.ValueStringsAre(stringvalidator.OneOf(workflowAISuggestionFields...)),
							},
						},
						"ai_create_missing": workflowBool("Create suggested tags, correspondents and document types that do not exist yet " +
							"(storage paths are never created) instead of dropping the suggestion. Defaults to `false`." + ai),
						"ai_overwrite_existing": workflowBool("Apply a suggestion even if the document already has a value for the field " +
							"(documents nearly always have a title and created date). Tags are always added, never replaced. Defaults to `false`." + ai),
					},
					Blocks: map[string]schema.Block{
						"email": schema.SingleNestedBlock{
							MarkdownDescription: fmt.Sprintf("The e-mail to send; required for and only for `%s` actions. "+
								"Sending needs [e-mail settings](https://docs.paperless-ngx.com/configuration/#email-sending) on the server.", workflowActionEmail),
							Attributes: map[string]schema.Attribute{
								"subject": schema.StringAttribute{
									MarkdownDescription: "Subject (required); can use [workflow placeholders](https://docs.paperless-ngx.com/usage/#workflow-placeholders).",
									Optional:            true,
									Validators:          []validator.String{stringvalidator.LengthBetween(1, 256)},
								},
								"body": schema.StringAttribute{
									MarkdownDescription: "Body (required); can use [workflow placeholders](https://docs.paperless-ngx.com/usage/#workflow-placeholders).",
									Optional:            true,
									Validators:          []validator.String{stringvalidator.LengthAtLeast(1)},
								},
								"to": schema.StringAttribute{
									MarkdownDescription: "Recipient addresses, comma-separated (required).",
									Optional:            true,
									Validators:          []validator.String{stringvalidator.LengthAtLeast(1)},
								},
								"include_document": workflowBool("Whether to attach the document. Defaults to `false`."),
							},
						},
						"webhook": schema.SingleNestedBlock{
							MarkdownDescription: fmt.Sprintf("The webhook to call with a POST request; required for and only for `%s` actions. "+
								"The server may restrict webhook targets, see [webhook settings](https://docs.paperless-ngx.com/configuration/#workflow-webhooks).", workflowActionWebhook),
							Attributes: map[string]schema.Attribute{
								"url": schema.StringAttribute{
									MarkdownDescription: "URL to send the request to (required).",
									Optional:            true,
									Validators:          []validator.String{stringvalidator.LengthBetween(1, 256)},
								},
								"use_params": workflowBool("Whether to send `params` as the request body (`true`) or `body` (`false`). Defaults to `true`."),
								"as_json":    workflowBool("Whether to encode `params` as JSON instead of form data. Defaults to `false`."),
								"params": schema.MapAttribute{
									MarkdownDescription: "Key-value pairs to send when `use_params` is `true`; values can use " +
										"[workflow placeholders](https://docs.paperless-ngx.com/usage/#workflow-placeholders).",
									ElementType: types.StringType,
									Optional:    true,
								},
								"body": schema.StringAttribute{
									MarkdownDescription: "Request body to send when `use_params` is `false`; can use " +
										"[workflow placeholders](https://docs.paperless-ngx.com/usage/#workflow-placeholders).",
									Optional: true,
								},
								"headers": schema.MapAttribute{
									MarkdownDescription: "Request headers. Stored in the Terraform state.",
									ElementType:         types.StringType,
									Optional:            true,
									Sensitive:           true,
								},
								"include_document": workflowBool("Whether to send the document file with the request. Defaults to `false`."),
							},
						},
					},
				},
			},
		},
	}
}

// workflowMarkdownList formats values as "`a`, `b`, `c`".
func workflowMarkdownList(values []string) string {
	quoted := make([]string, 0, len(values))
	for _, v := range values {
		quoted = append(quoted, "`"+v+"`")
	}
	return strings.Join(quoted, ", ")
}
