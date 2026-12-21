// Copyright Timo Furrer 2026
// SPDX-License-Identifier: MPL-2.0

package api

// CorrespondentsPath is the collection path of correspondents.
const CorrespondentsPath = "/correspondents/"

// DocumentTypesPath is the collection path of document types.
const DocumentTypesPath = "/document_types/"

// MatchingObject is a correspondent or a document type as returned by
// /api/correspondents/ and /api/document_types/ (read with ?full_perms=true
// for the permissions). Both have the same fields.
//
// The API also returns slug, document_count, user_can_change and, for
// correspondents, last_correspondence; they change all the time or are
// derived, and are not decoded.
type MatchingObject struct {
	ID                int64  `json:"id"`
	Name              string `json:"name"`
	Match             string `json:"match"`
	MatchingAlgorithm int64  `json:"matching_algorithm"`
	IsInsensitive     bool   `json:"is_insensitive"`
	Ownership
}

// MatchingObjectRequest is the body to create (POST) or update (PATCH) a
// correspondent or document type.
type MatchingObjectRequest struct {
	Name              string `json:"name"`
	Match             string `json:"match"`
	MatchingAlgorithm int64  `json:"matching_algorithm"`
	IsInsensitive     bool   `json:"is_insensitive"`
	OwnershipRequest
}

// Correspondent is a correspondent as returned by /api/correspondents/.
type Correspondent = MatchingObject

// DocumentType is a document type as returned by /api/document_types/.
type DocumentType = MatchingObject
