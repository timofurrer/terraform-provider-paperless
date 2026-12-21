// Copyright Timo Furrer 2026
// SPDX-License-Identifier: MPL-2.0

package api

// SavedViewsPath is the collection path of saved views.
const SavedViewsPath = "/saved_views/"

// SavedView is a saved view as returned by /api/saved_views/ (read with
// ?full_perms=true for the permissions).
//
// Up to API version 9 the API also returned show_on_dashboard and
// show_in_sidebar. Since version 10 they are per-user UI settings
// (saved_views.dashboard_views_visible_ids and sidebar_views_visible_ids in
// /api/ui_settings/ of each user): the serializer neither returns nor accepts
// them any more and silently ignores them in requests. user_can_change is not
// decoded.
type SavedView struct {
	ID   int64  `json:"id"`
	Name string `json:"name"`
	Icon string `json:"icon"`
	// SortField is nil or empty when the view uses the default sort order of
	// the web UI.
	SortField   *string               `json:"sort_field"`
	SortReverse bool                  `json:"sort_reverse"`
	FilterRules []SavedViewFilterRule `json:"filter_rules"`
	PageSize    *int64                `json:"page_size"`
	// DisplayMode is nil or empty when the view uses the display mode the
	// user last chose in the web UI.
	DisplayMode *string `json:"display_mode"`
	// DisplayFields is nil (or, when created with [], empty) when the view
	// shows the default columns.
	DisplayFields []string `json:"display_fields"`
	Ownership
}

// SavedViewFilterRule is one filter rule of a saved view. Rule types are
// integers (RuleTypeEnum); the value is stored as a string (or null) and only
// interpreted by the web UI, which turns the rules into document list query
// parameters.
type SavedViewFilterRule struct {
	RuleType int64   `json:"rule_type"`
	Value    *string `json:"value"`
}

// SavedViewRequest is the body to create (POST) or update (PATCH) a saved
// view. Every field is always sent, null clears it. The server replaces all
// filter rules with the ones sent, in the order sent.
type SavedViewRequest struct {
	Name          string                `json:"name"`
	Icon          string                `json:"icon"`
	SortField     *string               `json:"sort_field"`
	SortReverse   bool                  `json:"sort_reverse"`
	FilterRules   []SavedViewFilterRule `json:"filter_rules"`
	PageSize      *int64                `json:"page_size"`
	DisplayMode   *string               `json:"display_mode"`
	DisplayFields []string              `json:"display_fields"`
	OwnershipRequest
}
