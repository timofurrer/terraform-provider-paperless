// Copyright Timo Furrer 2026
// SPDX-License-Identifier: MPL-2.0

package api

import (
	"context"
	"errors"
	"fmt"
	"net/url"
)

// Ownership holds the owner and full permissions of an object as returned by
// the API when ?full_perms=true is set. Embed it in object structs used for
// reading.
type Ownership struct {
	// Owner is the ID of the owning user, nil for unowned objects.
	Owner *int64 `json:"owner"`
	// Permissions is only present when the request had ?full_perms=true.
	Permissions *Permissions `json:"permissions,omitempty"`
}

// OwnershipRequest holds the owner and permissions sent when creating or
// updating an object. Embed it in object structs used for writing.
//
// A nil Owner is omitted from the request: on create the server then makes the
// calling user the owner, on update the owner stays unchanged. (Sending
// "owner": null would make the object unowned, which the provider does not
// support yet.) Send the owner on every update anyway: without it the server
// checks the per-owner name uniqueness against the calling user, not the
// object's owner. A nil SetPermissions leaves the permissions unchanged; a
// non-nil one replaces all grants.
type OwnershipRequest struct {
	Owner          *int64       `json:"owner,omitempty"`
	SetPermissions *Permissions `json:"set_permissions,omitempty"`
}

// FullPerms returns query parameters that make the API include the full
// object permissions in its response.
func FullPerms() url.Values {
	return url.Values{FullPermsQuery: {"true"}}
}

// ErrNotFound is returned by FindOne when no object matches.
var ErrNotFound = errors.New("no matching object found")

// ErrMultipleFound is returned by FindOne when more than one object matches.
var ErrMultipleFound = errors.New("more than one matching object found")

// FindOne lists the endpoint at path with the given filters (e.g.
// name__iexact) and returns the single object for which match returns true.
//
// Paperless-ngx name filters are case-insensitive while names are unique per
// owner and case-sensitive, so callers filter by exact name in match.
func FindOne[T any](ctx context.Context, c *Client, path string, query url.Values, match func(T) bool) (*T, error) {
	all, err := ListAll[T](ctx, c, path, query)
	if err != nil {
		return nil, err
	}
	var found []T
	for _, item := range all {
		if match(item) {
			found = append(found, item)
		}
	}
	switch len(found) {
	case 0:
		return nil, fmt.Errorf("%s with %s: %w", path, query.Encode(), ErrNotFound)
	case 1:
		return &found[0], nil
	default:
		return nil, fmt.Errorf("%s with %s: %d objects: %w", path, query.Encode(), len(found), ErrMultipleFound)
	}
}
