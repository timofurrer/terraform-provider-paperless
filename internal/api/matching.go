// Copyright Timo Furrer 2026
// SPDX-License-Identifier: MPL-2.0

package api

// CorrespondentsPath is the collection path of correspondents.
const CorrespondentsPath = "/correspondents/"

// DocumentTypesPath is the collection path of document types.
const DocumentTypesPath = "/document_types/"

// StoragePathsPath is the collection path of storage paths.
const StoragePathsPath = "/storage_paths/"

// MatchingObject is a correspondent, document type or storage path as returned
// by /api/correspondents/, /api/document_types/ and /api/storage_paths/ (read
// with ?full_perms=true for the permissions). They have the same fields, except
// for the path of storage paths.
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
	// Path is the path template of a storage path.
	Path string `json:"path"`
	Ownership
}

// MatchingObjectRequest is the body to create (POST) or update (PATCH) a
// correspondent, document type or storage path.
type MatchingObjectRequest struct {
	Name              string `json:"name"`
	Match             string `json:"match"`
	MatchingAlgorithm int64  `json:"matching_algorithm"`
	IsInsensitive     bool   `json:"is_insensitive"`
	// Path is only set for storage paths, which require it.
	Path string `json:"path,omitempty"`
	OwnershipRequest
}

// Correspondent is a correspondent as returned by /api/correspondents/.
type Correspondent = MatchingObject

// DocumentType is a document type as returned by /api/document_types/.
type DocumentType = MatchingObject
