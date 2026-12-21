// Copyright Timo Furrer 2026
// SPDX-License-Identifier: MPL-2.0

package api

// PermissionSet lists the users and groups (by ID) that hold a permission.
type PermissionSet struct {
	Users  []int64 `json:"users"`
	Groups []int64 `json:"groups"`
}

// Permissions are the object-level permissions of a Paperless-ngx object
// (document, tag, correspondent, document type, storage path, saved view,
// mail rule, ...).
//
// They are written with the write-only "set_permissions" field and read back
// with ?full_perms=true, which returns them under "permissions" in the same
// shape. Without full_perms the API only returns "user_can_change". Writing
// set_permissions replaces all grants; only the owner or a superuser may do so.
// See https://docs.paperless-ngx.com/api/#permissions.
type Permissions struct {
	View   PermissionSet `json:"view"`
	Change PermissionSet `json:"change"`
}

// FullPermsQuery is the query parameter that makes the API return the full
// object permissions.
const FullPermsQuery = "full_perms"
