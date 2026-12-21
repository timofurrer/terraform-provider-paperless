// Copyright Timo Furrer 2026
// SPDX-License-Identifier: MPL-2.0

package api

import (
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"reflect"
	"strings"
	"testing"
)

func TestGetWorkflow_SortsTriggersByID(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodGet || r.URL.Path != "/api/workflows/3/" {
			t.Errorf("unexpected request %s %s", r.Method, r.URL.Path)
		}
		_, _ = io.WriteString(w, `{"id": 3, "name": "wf", "order": 1, "enabled": true,
			"triggers": [{"id": 9, "type": 2}, {"id": 4, "type": 1}],
			"actions": [{"id": 8, "type": 2}, {"id": 5, "type": 1}]}`)
	}))
	t.Cleanup(srv.Close)

	wf, err := NewClient(srv.URL, "t").GetWorkflow(t.Context(), 3)
	if err != nil {
		t.Fatal(err)
	}
	var triggerIDs, actionIDs []int64
	for _, tr := range wf.Triggers {
		triggerIDs = append(triggerIDs, tr.ID)
	}
	for _, a := range wf.Actions {
		actionIDs = append(actionIDs, a.ID)
	}
	if !reflect.DeepEqual(triggerIDs, []int64{4, 9}) {
		t.Errorf("trigger IDs = %v, want [4 9]", triggerIDs)
	}
	// Actions keep the server order, which is their execution order.
	if !reflect.DeepEqual(actionIDs, []int64{8, 5}) {
		t.Errorf("action IDs = %v, want [8 5]", actionIDs)
	}
}

func TestUpdateWorkflow_SendsNoIDs(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodPatch || r.URL.Path != "/api/workflows/3/" {
			t.Errorf("unexpected request %s %s", r.Method, r.URL.Path)
		}
		body, _ := io.ReadAll(r.Body)
		if strings.Contains(string(body), `"id"`) {
			t.Errorf("request contains an id: %s", body)
		}
		_, _ = io.WriteString(w, `{}`)
	}))
	t.Cleanup(srv.Close)

	wf := Workflow{ID: 3, Name: "wf", Triggers: []WorkflowTrigger{{Type: 2}}, Actions: []WorkflowAction{{Type: 1}}}
	if err := NewClient(srv.URL, "t").UpdateWorkflow(t.Context(), 3, wf); err != nil {
		t.Fatal(err)
	}
}

func TestDeleteWorkflow_DetachesTriggersAndActionsFirst(t *testing.T) {
	var calls []string
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		body, _ := io.ReadAll(r.Body)
		calls = append(calls, r.Method+" "+r.URL.Path+" "+string(body))
		if r.Method == http.MethodDelete {
			w.WriteHeader(http.StatusNoContent)
			return
		}
		_, _ = io.WriteString(w, `{}`)
	}))
	t.Cleanup(srv.Close)

	if err := NewClient(srv.URL, "t").DeleteWorkflow(t.Context(), 3); err != nil {
		t.Fatal(err)
	}
	want := []string{
		`PATCH /api/workflows/3/ {"actions":[],"triggers":[]}`,
		`DELETE /api/workflows/3/ `,
	}
	if !reflect.DeepEqual(calls, want) {
		t.Errorf("calls = %q, want %q", calls, want)
	}
}

func TestDeleteWorkflow_NotFoundIsNoError(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusNotFound)
		_, _ = io.WriteString(w, `{"detail": "No Workflow matches the given query."}`)
	}))
	t.Cleanup(srv.Close)

	if err := NewClient(srv.URL, "t").DeleteWorkflow(t.Context(), 3); err != nil {
		t.Errorf("DeleteWorkflow = %v, want nil", err)
	}
}

func TestStringMap_UnmarshalJSON(t *testing.T) {
	var hook WorkflowActionWebhook
	if err := json.Unmarshal([]byte(`{"url": "u", "params": {"a": "x", "b": 1, "c": true, "d": null}, "headers": null}`), &hook); err != nil {
		t.Fatal(err)
	}
	want := StringMap{"a": "x", "b": "1", "c": "true", "d": ""}
	if !reflect.DeepEqual(hook.Params, want) {
		t.Errorf("params = %#v, want %#v", hook.Params, want)
	}
	if hook.Headers != nil {
		t.Errorf("headers = %#v, want nil", hook.Headers)
	}
	if err := json.Unmarshal([]byte(`{"params": [1]}`), &hook); err == nil {
		t.Error("expected an error for a JSON array")
	}
}
