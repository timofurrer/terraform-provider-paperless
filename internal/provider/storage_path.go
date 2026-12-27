// Copyright Timo Furrer 2026
// SPDX-License-Identifier: MPL-2.0

package provider

import (
	"context"
	"fmt"
	"regexp"
	"strings"

	"github.com/hashicorp/terraform-plugin-framework-validators/stringvalidator"
	"github.com/hashicorp/terraform-plugin-framework/datasource"
	dsschema "github.com/hashicorp/terraform-plugin-framework/datasource/schema"
	"github.com/hashicorp/terraform-plugin-framework/diag"
	"github.com/hashicorp/terraform-plugin-framework/resource"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema"
	"github.com/hashicorp/terraform-plugin-framework/schema/validator"
	"github.com/hashicorp/terraform-plugin-framework/types"
	"github.com/timofurrer/terraform-provider-paperless/internal/api"
)

// Storage paths are matching objects (see matching_object.go) with one more
// attribute, the path template.

var storagePathKind = matchingKind{
	typeName: "storage_path",
	plural:   "storage_paths",
	label:    "storage path",
	path:     api.StoragePathsPath,
	newModel: func() matchingObjectModel { return &storagePathModel{} },
	resourceAttributes: map[string]schema.Attribute{
		"path": schema.StringAttribute{
			MarkdownDescription: "Template for the file name and directory of the documents, relative to the media directory and " +
				"without the file extension, e.g. `{{ created_year }}/{{ correspondent }}/{{ title }}`. It is a Jinja2 template with these " +
				"[placeholders](https://docs.paperless-ngx.com/advanced_usage/#file-name-handling); the old syntax with single " +
				"braces (`{title}`) is not supported. White space at the start and end is ignored, so a heredoc can be used for " +
				"longer templates.",
			Required: true,
			Validators: []validator.String{
				stringvalidator.RegexMatches(regexp.MustCompile(`\S`), "must not be blank"),
				storagePathSyntaxValidator{},
			},
		},
	},
	dataSourceAttributes: map[string]dsschema.Attribute{
		"path": dsschema.StringAttribute{
			MarkdownDescription: "Template for the file name and directory of the documents, relative to the media directory.",
			Computed:            true,
		},
	},
	resourceDescription: "Manages a [storage path](https://docs.paperless-ngx.com/advanced_usage/#storage-paths) in Paperless-ngx.\n\n" +
		"A storage path decides under which name and in which directory Paperless-ngx stores the files of the documents it is " +
		"assigned to, in place of the instance-wide `PAPERLESS_FILENAME_FORMAT`. Every document has at most one. " +
		"Paperless-ngx assigns a storage path to new documents automatically according to `matching_algorithm` and `match`. " +
		"This provider defaults to `none`, so a managed storage path is only assigned automatically when you ask for it; " +
		"`paperless_workflow` can assign it as well.\n\n" +
		"Changing `path` makes Paperless-ngx move the files of all documents with the storage path. When the storage path is " +
		"deleted, the documents stay and are stored according to `PAPERLESS_FILENAME_FORMAT` again.\n\n" +
		"`owner` and the `view_*`/`change_*` attributes decide who can see and edit the storage path: its owner, " +
		"superusers, and the users and groups listed there (who also need the global storage path permissions, see " +
		"`paperless_group` and `paperless_user`).",
	dataSourceDescription: "Looks up a [storage path](https://docs.paperless-ngx.com/advanced_usage/#storage-paths) in Paperless-ngx " +
		"by its exact, case-sensitive name, e.g. to use a storage path managed in the web UI in a workflow.\n\n" +
		"Only storage paths the provider's user may view are found. Names are unique per owner, so when several users have a " +
		"storage path with the same name, set `owner` as well.",
	listDescription: "Lists all [storage paths](https://docs.paperless-ngx.com/advanced_usage/#storage-paths) in Paperless-ngx " +
		"that the provider's user may view (all of them for a superuser).\n\n" +
		"Use it to find the IDs of existing storage paths to import, or in a `check` block to notice storage paths " +
		"that were created outside of Terraform, e.g. in the web UI.",
}

// NewStoragePathResource returns the paperless_storage_path resource.
func NewStoragePathResource() resource.Resource {
	return &matchingResource{kind: storagePathKind}
}

// NewStoragePathDataSource returns the paperless_storage_path data source.
func NewStoragePathDataSource() datasource.DataSource {
	return &matchingDataSource{kind: storagePathKind}
}

// NewStoragePathsDataSource returns the paperless_storage_paths data source.
func NewStoragePathsDataSource() datasource.DataSource {
	return &matchingListDataSource{kind: storagePathKind}
}

// storagePathModel is the model of the storage path resource and data sources.
type storagePathModel struct {
	matchingModel
	Path types.String `tfsdk:"path"`
}

func (m *storagePathModel) toRequest(ctx context.Context) (api.MatchingObjectRequest, diag.Diagnostics) {
	req, diags := m.matchingModel.toRequest(ctx)
	req.Path = m.Path.ValueString()
	return req, diags
}

func (m *storagePathModel) fromObject(ctx context.Context, o api.MatchingObject) diag.Diagnostics {
	diags := m.matchingModel.fromObject(ctx, o)
	// The API strips white space around the path, such as the newline at the
	// end of a heredoc. Keep it as configured.
	if m.Path.IsNull() || m.Path.IsUnknown() || strings.TrimSpace(m.Path.ValueString()) != o.Path {
		m.Path = types.StringValue(o.Path)
	}
	return diags
}

// storagePathOldPlaceholder matches placeholders in the old syntax, {title},
// if no other brace is next to them (see oldStoragePathPlaceholder).
var storagePathOldPlaceholder = regexp.MustCompile(`\{([\p{L}\p{N}_]*)\}`)

// oldStoragePathPlaceholder returns the first placeholder in the old syntax
// and its replacement. It finds the same as the server
// (convert_format_str_to_template_format in documents/templating/utils.py).
func oldStoragePathPlaceholder(path string) (old, replacement string, found bool) {
	for _, m := range storagePathOldPlaceholder.FindAllStringSubmatchIndex(path, -1) {
		if strings.HasSuffix(path[:m[0]], "{") || strings.HasPrefix(path[m[1]:], "}") {
			continue
		}
		return path[m[0]:m[1]], "{{ " + path[m[2]:m[3]] + " }}", true
	}
	return "", "", false
}

// storagePathSyntaxValidator rejects placeholders in the old syntax. The API
// accepts and rewrites them, so the path would never match the configuration.
type storagePathSyntaxValidator struct{}

func (storagePathSyntaxValidator) Description(context.Context) string {
	return "must not contain placeholders in the old syntax, such as {title}"
}

func (v storagePathSyntaxValidator) MarkdownDescription(ctx context.Context) string {
	return v.Description(ctx)
}

func (storagePathSyntaxValidator) ValidateString(_ context.Context, req validator.StringRequest, resp *validator.StringResponse) {
	if req.ConfigValue.IsNull() || req.ConfigValue.IsUnknown() {
		return
	}
	if old, replacement, found := oldStoragePathPlaceholder(req.ConfigValue.ValueString()); found {
		resp.Diagnostics.AddAttributeError(req.Path, "Old placeholder syntax in storage path",
			fmt.Sprintf("Paperless-ngx takes %q for a placeholder in the old syntax and rewrites it. Use %q instead.", old, replacement))
	}
}
