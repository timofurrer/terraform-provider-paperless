// Copyright Timo Furrer 2026
// SPDX-License-Identifier: MPL-2.0

package provider

// Enums of paperless_workflow, from the *Enum descriptions in the OpenAPI
// schema and documents/models.py of Paperless-ngx.

const (
	workflowTriggerConsumptionStarted = "consumption_started"
	workflowTriggerDocumentAdded      = "document_added"
	workflowTriggerDocumentUpdated    = "document_updated"
	workflowTriggerScheduled          = "scheduled"
	workflowTriggerManual             = "manual"
)

// workflowTriggerTypeEnum is WorkflowTriggerTypeEnum.
var workflowTriggerTypeEnum = newIntEnum("workflow trigger type",
	enumValue{workflowTriggerConsumptionStarted, 1},
	enumValue{workflowTriggerDocumentAdded, 2},
	enumValue{workflowTriggerDocumentUpdated, 3},
	enumValue{workflowTriggerScheduled, 4},
	enumValue{workflowTriggerManual, 5},
)

// workflowTriggerSourceEnum is SourcesEnum (where a consumed document comes
// from).
var workflowTriggerSourceEnum = newIntEnum("workflow trigger source",
	enumValue{"consume_folder", 1},
	enumValue{"api_upload", 2},
	enumValue{"mail_fetch", 3},
	enumValue{"web_ui", 4},
)

// workflowTriggerMatchingAlgorithmEnum is WorkflowTriggerMatchingAlgorithmEnum:
// the shared matching algorithms without "auto", which workflow triggers do
// not support.
var workflowTriggerMatchingAlgorithmEnum = func() intEnum {
	var values []enumValue
	for _, v := range matchingAlgorithmEnum.values {
		if v.Name != "auto" {
			values = append(values, v)
		}
	}
	return newIntEnum("workflow trigger matching algorithm", values...)
}()

// workflowScheduleDateFields are the values of ScheduleDateFieldEnum; the API
// uses these strings directly.
var workflowScheduleDateFields = []string{"added", "created", "modified", "custom_field"}

const (
	workflowActionAssignment         = "assignment"
	workflowActionRemoval            = "removal"
	workflowActionEmail              = "email"
	workflowActionWebhook            = "webhook"
	workflowActionPasswordRemoval    = "password_removal"
	workflowActionMoveToTrash        = "move_to_trash"
	workflowActionRemoteOCR          = "remote_ocr"
	workflowActionApplyAISuggestions = "apply_ai_suggestions"
)

// workflowActionTypeEnum is WorkflowActionTypeEnum.
var workflowActionTypeEnum = newIntEnum("workflow action type",
	enumValue{workflowActionAssignment, 1},
	enumValue{workflowActionRemoval, 2},
	enumValue{workflowActionEmail, 3},
	enumValue{workflowActionWebhook, 4},
	enumValue{workflowActionPasswordRemoval, 5},
	enumValue{workflowActionMoveToTrash, 6},
	enumValue{workflowActionRemoteOCR, 7},
	enumValue{workflowActionApplyAISuggestions, 8},
)

// workflowAISuggestionFields are the values of WorkflowAction.AISuggestionField
// (ai_suggestion_fields); the API uses these strings directly.
var workflowAISuggestionFields = []string{"title", "tags", "correspondent", "document_type", "storage_path", "created"}
