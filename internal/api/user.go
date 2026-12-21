// Copyright Timo Furrer 2026
// SPDX-License-Identifier: MPL-2.0

package api

import (
	"context"
	"net/url"
	"strconv"
)

// UsersPath is the collection path of Paperless-ngx users.
const UsersPath = "/users/"

func itoa(id int64) string { return strconv.FormatInt(id, 10) }

func userPath(id int64) string { return UsersPath + itoa(id) + "/" }

// User is a Paperless-ngx user as read from the API. The API returns the
// password masked ("**********"); it is deliberately not decoded.
// InheritedPermissions (permissions from groups and superuser status) is also
// ignored: for a superuser it lists several hundred entries.
type User struct {
	ID              int64    `json:"id"`
	Username        string   `json:"username"`
	Email           string   `json:"email"`
	FirstName       string   `json:"first_name"`
	LastName        string   `json:"last_name"`
	IsActive        bool     `json:"is_active"`
	IsStaff         bool     `json:"is_staff"`
	IsSuperuser     bool     `json:"is_superuser"`
	Groups          []int64  `json:"groups"`
	UserPermissions []string `json:"user_permissions"`
}

// UserRequest is the writable part of a user. Password is only sent when set.
type UserRequest struct {
	Username        string   `json:"username"`
	Email           string   `json:"email"`
	FirstName       string   `json:"first_name"`
	LastName        string   `json:"last_name"`
	IsActive        bool     `json:"is_active"`
	IsStaff         bool     `json:"is_staff"`
	IsSuperuser     bool     `json:"is_superuser"`
	Groups          []int64  `json:"groups"`
	UserPermissions []string `json:"user_permissions"`
	Password        string   `json:"password,omitempty"`
}

// CreateUser creates a user. Without a password the user gets an unusable one.
func CreateUser(ctx context.Context, c *Client, req UserRequest) (*User, error) {
	var u User
	if err := c.Post(ctx, UsersPath, req, &u); err != nil {
		return nil, err
	}
	return &u, nil
}

// GetUser reads a user by ID.
func GetUser(ctx context.Context, c *Client, id int64) (*User, error) {
	var u User
	if err := c.Get(ctx, userPath(id), nil, &u); err != nil {
		return nil, err
	}
	return &u, nil
}

// UpdateUser updates a user with PATCH; the password is only changed when
// req.Password is not empty.
func UpdateUser(ctx context.Context, c *Client, id int64, req UserRequest) (*User, error) {
	var u User
	if err := c.Patch(ctx, userPath(id), req, &u); err != nil {
		return nil, err
	}
	return &u, nil
}

// DeleteUser deletes a user.
func DeleteUser(ctx context.Context, c *Client, id int64) error {
	return c.Delete(ctx, userPath(id))
}

// FindUserByUsername returns the user with exactly this username (the server
// filter is case-insensitive). It returns ErrNotFound when there is none.
func FindUserByUsername(ctx context.Context, c *Client, username string) (*User, error) {
	return FindOne(ctx, c, UsersPath, url.Values{"username__iexact": {username}}, func(u User) bool {
		return u.Username == username
	})
}
