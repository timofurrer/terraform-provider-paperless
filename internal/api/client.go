// Copyright Timo Furrer 2026
// SPDX-License-Identifier: MPL-2.0

// Package api is a small client for the Paperless-ngx REST API.
//
// The API is described by the OpenAPI schema in openapi/ (generated from a
// Paperless-ngx instance) and documented at https://docs.paperless-ngx.com/api/.
// Every request pins the API version via the Accept header (see APIVersion).
package api

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/hashicorp/terraform-plugin-log/tflog"
)

const (
	// APIVersion is the Paperless-ngx REST API version this client speaks.
	// Paperless-ngx keeps an old API version for at least a year after a new
	// one is released (https://docs.paperless-ngx.com/api/#api-versioning).
	APIVersion = "10"

	// defaultMaxRetries is the maximum number of times a 429 response is retried.
	defaultMaxRetries = 5

	logSubsystem = "paperless-api"
)

// ClientOption is a functional option for configuring a Client.
type ClientOption func(*Client)

// WithMaxRetries sets the maximum number of times a 429 response is retried.
func WithMaxRetries(n int) ClientOption {
	return func(c *Client) { c.maxRetries = n }
}

// WithHTTPClient replaces the default HTTP client.
func WithHTTPClient(h *http.Client) ClientOption {
	return func(c *Client) { c.httpClient = h }
}

// Client is a Paperless-ngx REST API client.
type Client struct {
	// BaseURL is the URL of the Paperless-ngx instance, without the /api suffix,
	// e.g. https://paperless.example.com.
	BaseURL    string
	Token      string
	httpClient *http.Client
	maxRetries int
}

// NewClient creates a new Paperless-ngx API client for the instance at baseURL,
// authenticating with an API token (Settings > My Profile > API Auth Token).
func NewClient(baseURL, token string, opts ...ClientOption) *Client {
	c := &Client{
		BaseURL:    strings.TrimSuffix(baseURL, "/"),
		Token:      token,
		httpClient: &http.Client{Timeout: 60 * time.Second},
		maxRetries: defaultMaxRetries,
	}
	for _, opt := range opts {
		opt(c)
	}
	return c
}

// endpoint returns the absolute URL for an API path such as "/tags/".
func (c *Client) endpoint(path string, query url.Values) string {
	u := c.BaseURL + "/api" + path
	if len(query) > 0 {
		u += "?" + query.Encode()
	}
	return u
}

// do executes an HTTP request against an absolute URL with automatic
// rate-limit retry. On HTTP 429 it honours the Retry-After header.
func (c *Client) do(ctx context.Context, method, rawURL string, body any) (*http.Response, error) {
	ctx = tflog.NewSubsystem(ctx, logSubsystem)

	var bodyBytes []byte
	if body != nil {
		var err error
		bodyBytes, err = json.Marshal(body)
		if err != nil {
			return nil, fmt.Errorf("marshaling request body: %w", err)
		}
	}

	for attempt := 0; ; attempt++ {
		if ctx.Err() != nil {
			return nil, ctx.Err()
		}

		var bodyReader io.Reader
		if bodyBytes != nil {
			bodyReader = bytes.NewReader(bodyBytes)
		}

		req, err := http.NewRequestWithContext(ctx, method, rawURL, bodyReader)
		if err != nil {
			return nil, fmt.Errorf("creating request: %w", err)
		}
		req.Header.Set("Authorization", "Token "+c.Token)
		req.Header.Set("Accept", "application/json; version="+APIVersion)
		if body != nil {
			req.Header.Set("Content-Type", "application/json")
		}

		tflog.SubsystemTrace(ctx, logSubsystem, "sending API request", map[string]any{
			"http_method": method,
			"url":         rawURL,
			"attempt":     attempt + 1,
		})

		resp, err := c.httpClient.Do(req)
		if err != nil {
			return nil, fmt.Errorf("executing request: %w", err)
		}

		tflog.SubsystemTrace(ctx, logSubsystem, "received API response", map[string]any{
			"http_method":      method,
			"url":              rawURL,
			"http_status_code": resp.StatusCode,
		})

		if resp.StatusCode != http.StatusTooManyRequests || attempt >= c.maxRetries {
			return resp, nil
		}

		_ = resp.Body.Close()
		wait := 1
		if secs, err := strconv.Atoi(resp.Header.Get("Retry-After")); err == nil && secs > 0 {
			wait = secs
		}
		tflog.SubsystemDebug(ctx, logSubsystem, "rate limited, waiting before retry", map[string]any{
			"url":                 rawURL,
			"attempt":             attempt + 1,
			"retry_after_seconds": wait,
		})
		select {
		case <-ctx.Done():
			return nil, ctx.Err()
		case <-time.After(time.Duration(wait) * time.Second):
		}
	}
}

// request sends a JSON request to an API path and decodes a JSON response
// into out (if out is non-nil). Any status other than the acceptable codes is
// returned as an *APIError.
func (c *Client) request(ctx context.Context, method, path string, query url.Values, body, out any, acceptable ...int) error {
	return c.requestURL(ctx, method, c.endpoint(path, query), body, out, acceptable...)
}

func (c *Client) requestURL(ctx context.Context, method, rawURL string, body, out any, acceptable ...int) error {
	resp, err := c.do(ctx, method, rawURL, body)
	if err != nil {
		return err
	}
	defer resp.Body.Close()

	if err := checkResponse(resp, acceptable...); err != nil {
		return err
	}
	if out == nil {
		return nil
	}
	if err := json.NewDecoder(resp.Body).Decode(out); err != nil {
		return fmt.Errorf("decoding %s %s response: %w", method, rawURL, err)
	}
	return nil
}

// Get fetches path and decodes the response into out.
func (c *Client) Get(ctx context.Context, path string, query url.Values, out any) error {
	return c.request(ctx, http.MethodGet, path, query, nil, out, http.StatusOK)
}

// Post creates an object at path and decodes the created object into out.
func (c *Client) Post(ctx context.Context, path string, body, out any) error {
	return c.request(ctx, http.MethodPost, path, nil, body, out, http.StatusCreated, http.StatusOK)
}

// Patch partially updates the object at path and decodes the result into out.
func (c *Client) Patch(ctx context.Context, path string, body, out any) error {
	return c.request(ctx, http.MethodPatch, path, nil, body, out, http.StatusOK)
}

// Put fully replaces the object at path and decodes the result into out.
func (c *Client) Put(ctx context.Context, path string, body, out any) error {
	return c.request(ctx, http.MethodPut, path, nil, body, out, http.StatusOK)
}

// Delete deletes the object at path.
func (c *Client) Delete(ctx context.Context, path string) error {
	return c.request(ctx, http.MethodDelete, path, nil, nil, nil, http.StatusNoContent, http.StatusOK)
}

// ServerInfo describes the Paperless-ngx server the client talks to.
type ServerInfo struct {
	// APIVersion is the highest API version the server supports (X-Api-Version).
	APIVersion string
	// Version is the Paperless-ngx version (X-Version).
	Version string
}

// ServerInfo returns the server's API version and Paperless-ngx version, which
// Paperless-ngx adds as response headers to authenticated requests.
func (c *Client) ServerInfo(ctx context.Context) (*ServerInfo, error) {
	resp, err := c.do(ctx, http.MethodGet, c.endpoint("/profile/", nil), nil)
	if err != nil {
		return nil, err
	}
	defer resp.Body.Close()
	if err := checkResponse(resp, http.StatusOK); err != nil {
		return nil, err
	}
	return &ServerInfo{
		APIVersion: resp.Header.Get("X-Api-Version"),
		Version:    resp.Header.Get("X-Version"),
	}, nil
}

// checkResponse returns an *APIError unless the status code is acceptable.
func checkResponse(resp *http.Response, acceptable ...int) error {
	if slices.Contains(acceptable, resp.StatusCode) {
		return nil
	}
	body, _ := io.ReadAll(io.LimitReader(resp.Body, 64<<10))
	apiErr := &APIError{StatusCode: resp.StatusCode, Body: string(body)}
	if resp.Request != nil {
		apiErr.Method = resp.Request.Method
		apiErr.URL = resp.Request.URL.String()
	}
	return apiErr
}

// APIError represents an unexpected HTTP response from the Paperless-ngx API.
// Validation errors (HTTP 400) carry a JSON object mapping field names to
// messages in Body.
type APIError struct {
	Method     string
	URL        string
	StatusCode int
	Body       string
}

func (e *APIError) Error() string {
	return fmt.Sprintf("Paperless-ngx API error: %s %s: HTTP %d: %s", e.Method, e.URL, e.StatusCode, e.Body)
}

// IsNotFound reports whether err (or any wrapped error) is an HTTP 404.
func IsNotFound(err error) bool {
	var apiErr *APIError
	return errors.As(err, &apiErr) && apiErr.StatusCode == http.StatusNotFound
}
