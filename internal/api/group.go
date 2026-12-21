// Copyright Timo Furrer 2026
// SPDX-License-Identifier: MPL-2.0

package api

import (
	"context"
	"net/url"
)

// GroupsPath is the collection path of Paperless-ngx user groups.
const GroupsPath = "/groups/"

// Group is a Paperless-ngx user group. Permissions are bare Django codenames
// such as "view_document".
type Group struct {
	ID          int64    `json:"id"`
	Name        string   `json:"name"`
	Permissions []string `json:"permissions"`
}

// GroupRequest is the writable part of a group.
type GroupRequest struct {
	Name        string   `json:"name"`
	Permissions []string `json:"permissions"`
}

// CreateGroup creates a group.
func CreateGroup(ctx context.Context, c *Client, req GroupRequest) (*Group, error) {
	var g Group
	if err := c.Post(ctx, GroupsPath, req, &g); err != nil {
		return nil, err
	}
	return &g, nil
}

// GetGroup reads a group by ID.
func GetGroup(ctx context.Context, c *Client, id int64) (*Group, error) {
	var g Group
	if err := c.Get(ctx, groupPath(id), nil, &g); err != nil {
		return nil, err
	}
	return &g, nil
}

// UpdateGroup replaces the writable fields of a group.
func UpdateGroup(ctx context.Context, c *Client, id int64, req GroupRequest) (*Group, error) {
	var g Group
	if err := c.Put(ctx, groupPath(id), req, &g); err != nil {
		return nil, err
	}
	return &g, nil
}

// DeleteGroup deletes a group.
func DeleteGroup(ctx context.Context, c *Client, id int64) error {
	return c.Delete(ctx, groupPath(id))
}

// FindGroupByName returns the group with exactly this name. The server filter
// is case-insensitive, so the exact match happens client-side. It returns
// ErrNotFound when there is none.
func FindGroupByName(ctx context.Context, c *Client, name string) (*Group, error) {
	return FindOne(ctx, c, GroupsPath, url.Values{"name__iexact": {name}}, func(g Group) bool {
		return g.Name == name
	})
}

func groupPath(id int64) string { return GroupsPath + itoa(id) + "/" }
