// Copyright Timo Furrer 2026
// SPDX-License-Identifier: MPL-2.0

package api

// TagsPath is the collection path of tags.
const TagsPath = "/tags/"

// Tag is a tag as returned by /api/tags/ (read with ?full_perms=true for the
// permissions).
//
// The API also returns slug, document_count, user_can_change and children
// (nested tag objects in API version 10, not IDs as the schema says); they are
// not decoded.
type Tag struct {
	ID    int64  `json:"id"`
	Name  string `json:"name"`
	Color string `json:"color"`
	// TextColor is derived from Color by the server: #000000 or #ffffff.
	TextColor         string `json:"text_color"`
	Match             string `json:"match"`
	MatchingAlgorithm int64  `json:"matching_algorithm"`
	IsInsensitive     bool   `json:"is_insensitive"`
	IsInboxTag        bool   `json:"is_inbox_tag"`
	// Parent is the ID of the parent tag, nil for a top-level tag.
	Parent *int64 `json:"parent"`
	Ownership
}

// TagRequest is the body to create (POST) or update (PATCH) a tag.
type TagRequest struct {
	Name string `json:"name"`
	// Color is omitted when empty: on create the server then uses its default
	// color, on update the color stays unchanged.
	Color             string `json:"color,omitempty"`
	Match             string `json:"match"`
	MatchingAlgorithm int64  `json:"matching_algorithm"`
	IsInsensitive     bool   `json:"is_insensitive"`
	IsInboxTag        bool   `json:"is_inbox_tag"`
	// Parent is always sent: null makes the tag a top-level tag.
	Parent *int64 `json:"parent"`
	OwnershipRequest
}
