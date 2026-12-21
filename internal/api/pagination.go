// Copyright Timo Furrer 2026
// SPDX-License-Identifier: MPL-2.0

package api

import (
	"context"
	"net/http"
	"net/url"
	"strconv"
)

// listPageSize is the page size requested from list endpoints.
const listPageSize = 100

// page is one page of a Paperless-ngx list endpoint (Django REST Framework
// page-number pagination). Next is an absolute URL or null on the last page.
type page[T any] struct {
	Count   int     `json:"count"`
	Next    *string `json:"next"`
	Results []T     `json:"results"`
}

// ListAll fetches every page of the list endpoint at path (e.g. "/tags/") and
// returns all results. query may hold filters such as name__iexact; page and
// page_size are set by ListAll.
func ListAll[T any](ctx context.Context, c *Client, path string, query url.Values) ([]T, error) {
	q := url.Values{}
	for k, v := range query {
		q[k] = v
	}
	q.Set("page_size", strconv.Itoa(listPageSize))

	var all []T
	next := c.endpoint(path, q)
	for next != "" {
		var p page[T]
		if err := c.requestURL(ctx, http.MethodGet, next, nil, &p, http.StatusOK); err != nil {
			return nil, err
		}
		all = append(all, p.Results...)
		next = ""
		if p.Next != nil {
			next = *p.Next
		}
	}
	return all, nil
}
