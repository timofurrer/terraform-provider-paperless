// Copyright Timo Furrer 2026
// SPDX-License-Identifier: MPL-2.0

package api

import (
	"context"
	"encoding/json"
	"fmt"
	"sort"
	"sync"
)

// WorkflowsPath is the collection path of workflows.
const WorkflowsPath = "/workflows/"

// Workflow is a Paperless-ngx workflow (/api/workflows/): triggers decide when
// it runs, actions what it does. Workflows have no owner or permissions.
//
// The same struct is used for requests and responses. Triggers and actions
// are sent without IDs: Paperless-ngx then creates new rows for them and, on
// update, deletes the rows that are no longer attached to a workflow.
type Workflow struct {
	ID       int64             `json:"id,omitempty"`
	Name     string            `json:"name"`
	Order    int64             `json:"order"`
	Enabled  bool              `json:"enabled"`
	Triggers []WorkflowTrigger `json:"triggers"`
	Actions  []WorkflowAction  `json:"actions"`
}

// WorkflowTrigger is one trigger of a workflow.
//
// Nullable fields are pointers with omitempty: a nil value is left out of the
// request, so the server applies its own default (null) and its own
// validation (a consumption trigger needs a filename, path or mail rule
// filter, which the server only checks for omitted fields). Sources and the
// list fields are always sent: an omitted sources field gets different
// defaults on create and on update.
type WorkflowTrigger struct {
	ID                            int64   `json:"id,omitempty"`
	Type                          int64   `json:"type"`
	Sources                       []int64 `json:"sources"`
	FilterPath                    *string `json:"filter_path,omitempty"`
	FilterFilename                *string `json:"filter_filename,omitempty"`
	FilterMailrule                *int64  `json:"filter_mailrule,omitempty"`
	MatchingAlgorithm             int64   `json:"matching_algorithm"`
	Match                         string  `json:"match"`
	IsInsensitive                 bool    `json:"is_insensitive"`
	FilterHasTags                 []int64 `json:"filter_has_tags"`
	FilterHasAllTags              []int64 `json:"filter_has_all_tags"`
	FilterHasNotTags              []int64 `json:"filter_has_not_tags"`
	FilterCustomFieldQuery        *string `json:"filter_custom_field_query,omitempty"`
	FilterHasAnyCorrespondents    []int64 `json:"filter_has_any_correspondents"`
	FilterHasNotCorrespondents    []int64 `json:"filter_has_not_correspondents"`
	FilterHasAnyDocumentTypes     []int64 `json:"filter_has_any_document_types"`
	FilterHasNotDocumentTypes     []int64 `json:"filter_has_not_document_types"`
	FilterHasAnyStoragePaths      []int64 `json:"filter_has_any_storage_paths"`
	FilterHasNotStoragePaths      []int64 `json:"filter_has_not_storage_paths"`
	FilterHasCorrespondent        *int64  `json:"filter_has_correspondent,omitempty"`
	FilterHasDocumentType         *int64  `json:"filter_has_document_type,omitempty"`
	FilterHasStoragePath          *int64  `json:"filter_has_storage_path,omitempty"`
	ScheduleOffsetDays            int64   `json:"schedule_offset_days"`
	ScheduleIsRecurring           bool    `json:"schedule_is_recurring"`
	ScheduleRecurringIntervalDays int64   `json:"schedule_recurring_interval_days"`
	ScheduleDateField             string  `json:"schedule_date_field"`
	ScheduleDateCustomField       *int64  `json:"schedule_date_custom_field,omitempty"`
}

// WorkflowAction is one action of a workflow. Actions run in list order.
type WorkflowAction struct {
	ID                  int64   `json:"id,omitempty"`
	Type                int64   `json:"type"`
	AssignTitle         *string `json:"assign_title,omitempty"`
	AssignTags          []int64 `json:"assign_tags"`
	AssignCorrespondent *int64  `json:"assign_correspondent,omitempty"`
	AssignDocumentType  *int64  `json:"assign_document_type,omitempty"`
	AssignStoragePath   *int64  `json:"assign_storage_path,omitempty"`
	AssignOwner         *int64  `json:"assign_owner,omitempty"`
	AssignViewUsers     []int64 `json:"assign_view_users"`
	AssignViewGroups    []int64 `json:"assign_view_groups"`
	AssignChangeUsers   []int64 `json:"assign_change_users"`
	AssignChangeGroups  []int64 `json:"assign_change_groups"`
	AssignCustomFields  []int64 `json:"assign_custom_fields"`
	// AssignCustomFieldsValues are the values of AssignCustomFields by custom
	// field ID. Omitted when empty: the server default is {}, and null makes
	// it fail when the workflow runs.
	AssignCustomFieldsValues map[string]json.RawMessage `json:"assign_custom_fields_values,omitempty"`
	RemoveAllTags            bool                       `json:"remove_all_tags"`
	RemoveTags               []int64                    `json:"remove_tags"`
	RemoveAllCorrespondents  bool                       `json:"remove_all_correspondents"`
	RemoveCorrespondents     []int64                    `json:"remove_correspondents"`
	RemoveAllDocumentTypes   bool                       `json:"remove_all_document_types"`
	RemoveDocumentTypes      []int64                    `json:"remove_document_types"`
	RemoveAllStoragePaths    bool                       `json:"remove_all_storage_paths"`
	RemoveStoragePaths       []int64                    `json:"remove_storage_paths"`
	RemoveCustomFields       []int64                    `json:"remove_custom_fields"`
	RemoveAllCustomFields    bool                       `json:"remove_all_custom_fields"`
	RemoveAllOwners          bool                       `json:"remove_all_owners"`
	RemoveOwners             []int64                    `json:"remove_owners"`
	RemoveAllPermissions     bool                       `json:"remove_all_permissions"`
	RemoveViewUsers          []int64                    `json:"remove_view_users"`
	RemoveViewGroups         []int64                    `json:"remove_view_groups"`
	RemoveChangeUsers        []int64                    `json:"remove_change_users"`
	RemoveChangeGroups       []int64                    `json:"remove_change_groups"`
	Email                    *WorkflowActionEmail       `json:"email,omitempty"`
	Webhook                  *WorkflowActionWebhook     `json:"webhook,omitempty"`
	Passwords                []string                   `json:"passwords,omitempty"`
	AISuggestionFields       []string                   `json:"ai_suggestion_fields,omitempty"`
	AICreateMissing          bool                       `json:"ai_create_missing"`
	AIOverwriteExisting      bool                       `json:"ai_overwrite_existing"`
}

// WorkflowActionEmail holds the settings of an e-mail action.
type WorkflowActionEmail struct {
	ID              int64  `json:"id,omitempty"`
	Subject         string `json:"subject"`
	Body            string `json:"body"`
	To              string `json:"to"`
	IncludeDocument bool   `json:"include_document"`
}

// WorkflowActionWebhook holds the settings of a webhook action.
type WorkflowActionWebhook struct {
	ID              int64     `json:"id,omitempty"`
	URL             string    `json:"url"`
	UseParams       bool      `json:"use_params"`
	AsJSON          bool      `json:"as_json"`
	Params          StringMap `json:"params,omitempty"`
	Body            *string   `json:"body,omitempty"`
	Headers         StringMap `json:"headers,omitempty"`
	IncludeDocument bool      `json:"include_document"`
}

// StringMap is a JSON object with string values. Paperless-ngx stores webhook
// parameters and headers as free-form JSON; values that are not strings (set
// through the API by other clients) are decoded into their JSON encoding,
// null into an empty string.
type StringMap map[string]string

// UnmarshalJSON decodes a JSON object (or null) into the map.
func (m *StringMap) UnmarshalJSON(data []byte) error {
	var raw map[string]json.RawMessage
	if err := json.Unmarshal(data, &raw); err != nil {
		return fmt.Errorf("expected a JSON object: %w", err)
	}
	if raw == nil {
		*m = nil
		return nil
	}
	out := make(StringMap, len(raw))
	for k, v := range raw {
		var s string
		if err := json.Unmarshal(v, &s); err == nil {
			out[k] = s
			continue
		}
		out[k] = string(v)
	}
	*m = out
	return nil
}

// WorkflowPath returns the API path of the workflow with the given ID.
func WorkflowPath(id int64) string {
	return fmt.Sprintf("%s%d/", WorkflowsPath, id)
}

// GetWorkflow fetches a workflow. Triggers are sorted by ID, which is the
// order in which they were created (Paperless-ngx returns them in database
// order); actions keep the server's order, which is their execution order.
func (c *Client) GetWorkflow(ctx context.Context, id int64) (*Workflow, error) {
	var wf Workflow
	if err := c.Get(ctx, WorkflowPath(id), nil, &wf); err != nil {
		return nil, err
	}
	wf.sortTriggers()
	return &wf, nil
}

// ListWorkflows fetches all workflows, with the triggers and actions in the
// same order as GetWorkflow.
func (c *Client) ListWorkflows(ctx context.Context) ([]Workflow, error) {
	workflows, err := ListAll[Workflow](ctx, c, WorkflowsPath, nil)
	if err != nil {
		return nil, err
	}
	for i := range workflows {
		workflows[i].sortTriggers()
	}
	return workflows, nil
}

func (wf *Workflow) sortTriggers() {
	sort.SliceStable(wf.Triggers, func(i, j int) bool { return wf.Triggers[i].ID < wf.Triggers[j].ID })
}

// workflowWrites serializes the workflow writes of this process.
//
// At the end of every workflow update, Paperless-ngx (3.6.2) deletes all
// triggers and actions that belong to no workflow, including the rows that a
// concurrent create or update has just created but not attached to its
// workflow yet; that request then fails with HTTP 500 (FOREIGN KEY constraint
// failed). Terraform creates and updates resources in parallel, so writes
// from this process must not overlap.
var workflowWrites sync.Mutex

// CreateWorkflow creates a workflow and returns its ID. Read it back with
// GetWorkflow: the response to the create request does not order the actions.
func (c *Client) CreateWorkflow(ctx context.Context, wf Workflow) (int64, error) {
	workflowWrites.Lock()
	defer workflowWrites.Unlock()
	wf.ID = 0
	var created Workflow
	if err := c.Post(ctx, WorkflowsPath, wf, &created); err != nil {
		return 0, err
	}
	return created.ID, nil
}

// UpdateWorkflow replaces a workflow, including all its triggers and actions.
// Read it back with GetWorkflow.
func (c *Client) UpdateWorkflow(ctx context.Context, id int64, wf Workflow) error {
	workflowWrites.Lock()
	defer workflowWrites.Unlock()
	wf.ID = 0
	return c.Patch(ctx, WorkflowPath(id), wf, nil)
}

// DeleteWorkflow deletes a workflow together with its triggers and actions.
//
// Paperless-ngx 3.6 keeps the triggers and actions of a deleted workflow in
// the database (it only prunes detached rows when a workflow is updated), so
// the workflow is first updated with empty trigger and action lists, which
// makes the server delete them. A workflow that no longer exists is not an
// error.
func (c *Client) DeleteWorkflow(ctx context.Context, id int64) error {
	workflowWrites.Lock()
	defer workflowWrites.Unlock()
	detach := map[string]any{"triggers": []any{}, "actions": []any{}}
	if err := c.Patch(ctx, WorkflowPath(id), detach, nil); err != nil {
		if IsNotFound(err) {
			return nil
		}
		return err
	}
	if err := c.Delete(ctx, WorkflowPath(id)); err != nil && !IsNotFound(err) {
		return err
	}
	return nil
}
