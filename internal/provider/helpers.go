// Copyright Timo Furrer 2026
// SPDX-License-Identifier: MPL-2.0

package provider

import (
	"context"
	"errors"
	"fmt"
	"slices"
	"strconv"

	"github.com/hashicorp/terraform-plugin-framework/attr"
	"github.com/hashicorp/terraform-plugin-framework/diag"
	"github.com/hashicorp/terraform-plugin-framework/types"
	"github.com/timofurrer/terraform-provider-paperless/internal/api"
)

// clientFromProviderData returns the API client handed to resources and data
// sources by the provider's Configure. It returns nil without diagnostics when
// the provider is not configured yet (providerData is nil).
func clientFromProviderData(providerData any) (*api.Client, diag.Diagnostics) {
	var diags diag.Diagnostics
	if providerData == nil {
		return nil, diags
	}
	client, ok := providerData.(*api.Client)
	if !ok {
		diags.AddError(
			"Unexpected provider data type",
			fmt.Sprintf("Expected *api.Client, got %T. Please report this issue to the provider developers.", providerData),
		)
		return nil, diags
	}
	return client, diags
}

// int64SetValue converts IDs into a sorted types.Set of Int64. A nil or empty
// slice becomes an empty (not null) set.
func int64SetValue(ids []int64) types.Set {
	sorted := slices.Clone(ids)
	slices.Sort(sorted)
	sorted = slices.Compact(sorted)
	elems := make([]attr.Value, 0, len(sorted))
	for _, id := range sorted {
		elems = append(elems, types.Int64Value(id))
	}
	return types.SetValueMust(types.Int64Type, elems)
}

// int64SetToSlice converts a types.Set of Int64 into a sorted slice. Null and
// unknown sets become an empty, non-nil slice (so it marshals as []).
func int64SetToSlice(ctx context.Context, s types.Set) ([]int64, diag.Diagnostics) {
	out := []int64{}
	if s.IsNull() || s.IsUnknown() {
		return out, nil
	}
	diags := s.ElementsAs(ctx, &out, false)
	slices.Sort(out)
	return out, diags
}

// stringSetValue converts strings into a types.Set of String. A nil or empty
// slice becomes an empty (not null) set.
func stringSetValue(values []string) types.Set {
	elems := make([]attr.Value, 0, len(values))
	for _, v := range values {
		elems = append(elems, types.StringValue(v))
	}
	return types.SetValueMust(types.StringType, elems)
}

// stringSetToSlice converts a types.Set of String into a sorted slice. Null and
// unknown sets become an empty, non-nil slice.
func stringSetToSlice(ctx context.Context, s types.Set) ([]string, diag.Diagnostics) {
	out := []string{}
	if s.IsNull() || s.IsUnknown() {
		return out, nil
	}
	diags := s.ElementsAs(ctx, &out, false)
	slices.Sort(out)
	return out, diags
}

// parseImportID parses a numeric Paperless-ngx object ID given to
// `terraform import` or an import block.
func parseImportID(id string) (int64, error) {
	v, err := strconv.ParseInt(id, 10, 64)
	if err != nil || v <= 0 {
		return 0, fmt.Errorf("expected a numeric object ID, got %q", id)
	}
	return v, nil
}

// objectPath returns the API path of a single object, e.g. "/tags/12/".
func objectPath(collection string, id int64) string {
	return fmt.Sprintf("%s%d/", collection, id)
}

// ownedLookupError explains why a data source found no single object by name,
// for objects whose names are unique per owner. label is what the object is
// called, e.g. "document type".
func ownedLookupError(label, name string, ownerSet bool, owner int64, err error) string {
	what := fmt.Sprintf("%s named %q", label, name)
	if ownerSet {
		what += fmt.Sprintf(" owned by user %d", owner)
	}
	switch {
	case errors.Is(err, api.ErrNotFound):
		return fmt.Sprintf("No %s found. Names are case-sensitive, and only %ss the provider's user may view are found.", what, label)
	case errors.Is(err, api.ErrMultipleFound):
		return fmt.Sprintf("More than one %s found: %s names are only unique per owner. Set owner to the ID of the user who owns the %s.", what, label, label)
	default:
		return fmt.Sprintf("Could not look up %s: %s", what, err)
	}
}
