// Copyright Timo Furrer 2026
// SPDX-License-Identifier: MPL-2.0

package provider

import (
	"cmp"
	"context"
	"fmt"
	"net/url"
	"slices"

	"github.com/hashicorp/terraform-plugin-framework/diag"
	"github.com/hashicorp/terraform-plugin-framework/list"
	listschema "github.com/hashicorp/terraform-plugin-framework/list/schema"
	"github.com/hashicorp/terraform-plugin-framework/path"
	"github.com/hashicorp/terraform-plugin-framework/resource"
	"github.com/timofurrer/terraform-provider-paperless/internal/api"
)

// List resources find existing objects for `terraform query`, which generates
// import blocks and configuration for them. They need the resource identity,
// see identifiedByID.

var (
	_ list.ListResource              = (*objectListResource[any])(nil)
	_ list.ListResourceWithConfigure = (*objectListResource[any])(nil)
)

// objectListResource lists the objects of one type; T is the API type.
type objectListResource[T any] struct {
	// typeName is the resource type without the provider prefix.
	typeName string
	// label is what the object is called in descriptions and messages.
	label string
	// note is added to the description, if set.
	note string
	list func(ctx context.Context, c *api.Client) ([]T, error)
	// describe returns the ID and the name of an object.
	describe func(o T) (id int64, name string)
	// model returns the resource model, as it is after an import.
	model  func(ctx context.Context, o T) (any, diag.Diagnostics)
	client *api.Client
}

func (l *objectListResource[T]) Metadata(_ context.Context, req resource.MetadataRequest, resp *resource.MetadataResponse) {
	resp.TypeName = req.ProviderTypeName + "_" + l.typeName
}

func (l *objectListResource[T]) ListResourceConfigSchema(_ context.Context, _ list.ListResourceSchemaRequest, resp *list.ListResourceSchemaResponse) {
	resp.Schema = listschema.Schema{
		MarkdownDescription: fmt.Sprintf("Lists the %[1]ss in Paperless-ngx that the provider's user may view, sorted by name.\n\n"+
			"Use it with [`terraform query`](https://developer.hashicorp.com/terraform/cli/commands/query) (Terraform 1.14 or later) "+
			"to find existing %[1]ss, e.g. created in the web UI, and to generate `import` blocks and configuration for them.%[2]s", l.label, l.note),
	}
}

func (l *objectListResource[T]) Configure(_ context.Context, req resource.ConfigureRequest, resp *resource.ConfigureResponse) {
	client, diags := clientFromProviderData(req.ProviderData)
	resp.Diagnostics.Append(diags...)
	l.client = client
}

func (l *objectListResource[T]) List(ctx context.Context, req list.ListRequest, stream *list.ListResultsStream) {
	objects, err := l.list(ctx, l.client)
	if err != nil {
		stream.Results = list.ListResultsStreamDiagnostics(diag.Diagnostics{
			diag.NewErrorDiagnostic(fmt.Sprintf("Error listing %ss", l.label), err.Error()),
		})
		return
	}
	slices.SortFunc(objects, func(a, b T) int {
		aID, aName := l.describe(a)
		bID, bName := l.describe(b)
		return cmp.Or(cmp.Compare(aName, bName), cmp.Compare(aID, bID))
	})
	if req.Limit > 0 && int64(len(objects)) > req.Limit {
		objects = objects[:req.Limit]
	}

	stream.Results = func(push func(list.ListResult) bool) {
		for _, o := range objects {
			result := req.NewListResult(ctx)
			id, name := l.describe(o)
			result.DisplayName = name
			result.Diagnostics.Append(result.Identity.SetAttribute(ctx, path.Root("id"), id)...)
			if req.IncludeResource {
				model, diags := l.model(ctx, o)
				result.Diagnostics.Append(diags...)
				if !diags.HasError() {
					result.Diagnostics.Append(result.Resource.Set(ctx, model)...)
				}
			}
			if !push(result) {
				return
			}
		}
	}
}

// listAll returns a list function for the objects at an API path.
func listAll[T any](path string, query url.Values) func(context.Context, *api.Client) ([]T, error) {
	return func(ctx context.Context, c *api.Client) ([]T, error) {
		return api.ListAll[T](ctx, c, path, query)
	}
}

func newMatchingListResource(kind matchingKind) list.ListResource {
	return &objectListResource[api.MatchingObject]{
		typeName: kind.typeName,
		label:    kind.label,
		list:     listAll[api.MatchingObject](kind.path, api.FullPerms()),
		describe: func(o api.MatchingObject) (int64, string) { return o.ID, o.Name },
		model: func(ctx context.Context, o api.MatchingObject) (any, diag.Diagnostics) {
			m := kind.newModel()
			diags := m.fromObject(ctx, o)
			return m, diags
		},
	}
}

// NewCorrespondentListResource returns the paperless_correspondent list resource.
func NewCorrespondentListResource() list.ListResource {
	return newMatchingListResource(correspondentKind)
}

// NewDocumentTypeListResource returns the paperless_document_type list resource.
func NewDocumentTypeListResource() list.ListResource {
	return newMatchingListResource(documentTypeKind)
}

// NewStoragePathListResource returns the paperless_storage_path list resource.
func NewStoragePathListResource() list.ListResource {
	return newMatchingListResource(storagePathKind)
}

// NewTagListResource returns the paperless_tag list resource.
func NewTagListResource() list.ListResource {
	return &objectListResource[api.Tag]{
		typeName: "tag",
		label:    "tag",
		list:     listAll[api.Tag](api.TagsPath, api.FullPerms()),
		describe: func(t api.Tag) (int64, string) { return t.ID, t.Name },
		model: func(ctx context.Context, t api.Tag) (any, diag.Diagnostics) {
			var m tagModel
			diags := m.fromTag(ctx, t, ownerPermissionsModel{})
			return m, diags
		},
	}
}

// NewCustomFieldListResource returns the paperless_custom_field list resource.
func NewCustomFieldListResource() list.ListResource {
	return &objectListResource[api.CustomField]{
		typeName: "custom_field",
		label:    "custom field",
		list:     listAll[api.CustomField](api.CustomFieldsPath, nil),
		describe: func(f api.CustomField) (int64, string) { return f.ID, f.Name },
		model: func(_ context.Context, f api.CustomField) (any, diag.Diagnostics) {
			var m customFieldModel
			m.fromCustomField(f)
			return m, nil
		},
	}
}

// NewGroupListResource returns the paperless_group list resource.
func NewGroupListResource() list.ListResource {
	return &objectListResource[api.Group]{
		typeName: "group",
		label:    "group",
		list:     listAll[api.Group](api.GroupsPath, nil),
		describe: func(g api.Group) (int64, string) { return g.ID, g.Name },
		model: func(_ context.Context, g api.Group) (any, diag.Diagnostics) {
			return groupModelFromAPI(&g), nil
		},
	}
}

// NewUserListResource returns the paperless_user list resource.
func NewUserListResource() list.ListResource {
	return &objectListResource[api.User]{
		typeName: "user",
		label:    "user",
		list:     listAll[api.User](api.UsersPath, nil),
		describe: func(u api.User) (int64, string) { return u.ID, u.Username },
		model: func(_ context.Context, u api.User) (any, diag.Diagnostics) {
			return userResourceModel{userModel: userModelFromAPI(&u)}, nil
		},
	}
}

// NewMailAccountListResource returns the paperless_mail_account list resource.
func NewMailAccountListResource() list.ListResource {
	return &objectListResource[api.MailAccount]{
		typeName: "mail_account",
		label:    "mail account",
		note: " Accounts that sign in with OAuth (Gmail, Outlook) are left out, because `paperless_mail_account` only " +
			"manages IMAP accounts.",
		list: func(ctx context.Context, c *api.Client) ([]api.MailAccount, error) {
			accounts, err := api.ListAll[api.MailAccount](ctx, c, api.MailAccountsPath, api.FullPerms())
			// Importing one fails, see mailAccountResource.Read.
			return slices.DeleteFunc(accounts, func(a api.MailAccount) bool {
				return a.AccountType != api.MailAccountTypeIMAP
			}), err
		},
		describe: func(a api.MailAccount) (int64, string) { return a.ID, a.Name },
		model: func(ctx context.Context, a api.MailAccount) (any, diag.Diagnostics) {
			var m mailAccountResourceModel
			diags := m.fromAPI(ctx, a, ownerPermissionsModel{})
			return m, diags
		},
	}
}

// NewMailRuleListResource returns the paperless_mail_rule list resource.
func NewMailRuleListResource() list.ListResource {
	return &objectListResource[api.MailRule]{
		typeName: "mail_rule",
		label:    "mail rule",
		list:     listAll[api.MailRule](api.MailRulesPath, api.FullPerms()),
		describe: func(r api.MailRule) (int64, string) { return r.ID, r.Name },
		model: func(ctx context.Context, r api.MailRule) (any, diag.Diagnostics) {
			var m mailRuleModel
			diags := m.fromAPI(ctx, r, mailRuleModel{})
			return m, diags
		},
	}
}

// NewOcrTemplateListResource returns the paperless_ocr_template list resource.
func NewOcrTemplateListResource() list.ListResource {
	return &objectListResource[api.OcrTemplate]{
		typeName: "ocr_template",
		label:    "OCR template",
		list:     listAll[api.OcrTemplate](api.OcrTemplatesPath, api.FullPerms()),
		describe: func(t api.OcrTemplate) (int64, string) { return t.ID, t.Name },
		model: func(ctx context.Context, t api.OcrTemplate) (any, diag.Diagnostics) {
			var m ocrTemplateModel
			diags := m.fromAPI(ctx, t)
			return m, diags
		},
	}
}

// NewSavedViewListResource returns the paperless_saved_view list resource.
func NewSavedViewListResource() list.ListResource {
	return &objectListResource[api.SavedView]{
		typeName: "saved_view",
		label:    "saved view",
		list:     listAll[api.SavedView](api.SavedViewsPath, api.FullPerms()),
		describe: func(v api.SavedView) (int64, string) { return v.ID, v.Name },
		model: func(ctx context.Context, v api.SavedView) (any, diag.Diagnostics) {
			var m savedViewModel
			diags := m.fromSavedView(ctx, v, ownerPermissionsModel{})
			return m, diags
		},
	}
}

// NewWorkflowListResource returns the paperless_workflow list resource.
func NewWorkflowListResource() list.ListResource {
	return &objectListResource[api.Workflow]{
		typeName: "workflow",
		label:    "workflow",
		note: " PDF passwords and webhook headers are left out of the generated configuration, because they are sensitive; " +
			"add them before you apply it.",
		list: func(ctx context.Context, c *api.Client) ([]api.Workflow, error) {
			return c.ListWorkflows(ctx)
		},
		describe: func(wf api.Workflow) (int64, string) { return wf.ID, wf.Name },
		model: func(ctx context.Context, wf api.Workflow) (any, diag.Diagnostics) {
			var m workflowResourceModel
			diags := m.fromAPI(ctx, &wf, workflowResourceModel{})
			return m, diags
		},
	}
}
