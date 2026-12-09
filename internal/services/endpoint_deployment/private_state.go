package endpoint_deployment

import (
	"context"
	"encoding/json"

	"github.com/hashicorp/terraform-plugin-framework/diag"
	"github.com/togethercomputer/terraform-provider-together/internal/providerutil"
)

// Private-state keys for managed naming + in-flight zero-downtime swap.
const (
	privateNameSuffixKey           = "name_suffix"
	privateSwapNewIDKey            = "swap_new_id"
	privateSwapOldIDKey            = "swap_old_id"
	privateImportedVerbatimNameKey = "imported_verbatim_name"
)

func setPrivateString(ctx context.Context, private providerutil.PrivateData, key, value string) diag.Diagnostics {
	var diags diag.Diagnostics
	if private == nil {
		diags.AddError("uninitialized private state", "cannot store "+key)
		return diags
	}
	if value == "" {
		diags.Append(private.SetKey(ctx, key, nil)...)
		return diags
	}
	b, err := json.Marshal(value)
	if err != nil {
		diags.AddError("failed to encode "+key+" for private state", err.Error())
		return diags
	}
	diags.Append(private.SetKey(ctx, key, b)...)
	return diags
}

func getPrivateString(ctx context.Context, private providerutil.PrivateData, key string) (string, diag.Diagnostics) {
	if private == nil {
		return "", nil
	}
	b, diags := private.GetKey(ctx, key)
	if diags.HasError() || len(b) == 0 {
		return "", diags
	}
	var v string
	if err := json.Unmarshal(b, &v); err != nil {
		diags.AddError("failed to decode "+key+" from private state", err.Error())
		return "", diags
	}
	return v, diags
}

func setPrivateBool(ctx context.Context, private providerutil.PrivateData, key string, value bool) diag.Diagnostics {
	var diags diag.Diagnostics
	if private == nil {
		diags.AddError("uninitialized private state", "cannot store "+key)
		return diags
	}
	if !value {
		diags.Append(private.SetKey(ctx, key, nil)...)
		return diags
	}
	b, err := json.Marshal(true)
	if err != nil {
		diags.AddError("failed to encode "+key+" for private state", err.Error())
		return diags
	}
	diags.Append(private.SetKey(ctx, key, b)...)
	return diags
}

func getPrivateBool(ctx context.Context, private providerutil.PrivateData, key string) (bool, diag.Diagnostics) {
	if private == nil {
		return false, nil
	}
	b, diags := private.GetKey(ctx, key)
	if diags.HasError() || len(b) == 0 {
		return false, diags
	}
	var v bool
	if err := json.Unmarshal(b, &v); err != nil {
		diags.AddError("failed to decode "+key+" from private state", err.Error())
		return false, diags
	}
	return v, diags
}

func setNameSuffix(ctx context.Context, private providerutil.PrivateData, suffix string) diag.Diagnostics {
	return setPrivateString(ctx, private, privateNameSuffixKey, suffix)
}

func getNameSuffix(ctx context.Context, private providerutil.PrivateData) (string, diag.Diagnostics) {
	return getPrivateString(ctx, private, privateNameSuffixKey)
}

func setSwapNewID(ctx context.Context, private providerutil.PrivateData, id string) diag.Diagnostics {
	return setPrivateString(ctx, private, privateSwapNewIDKey, id)
}

func getSwapNewID(ctx context.Context, private providerutil.PrivateData) (string, diag.Diagnostics) {
	return getPrivateString(ctx, private, privateSwapNewIDKey)
}

func setSwapOldID(ctx context.Context, private providerutil.PrivateData, id string) diag.Diagnostics {
	return setPrivateString(ctx, private, privateSwapOldIDKey, id)
}

func getSwapOldID(ctx context.Context, private providerutil.PrivateData) (string, diag.Diagnostics) {
	return getPrivateString(ctx, private, privateSwapOldIDKey)
}

func setImportedVerbatim(ctx context.Context, private providerutil.PrivateData, imported bool) diag.Diagnostics {
	return setPrivateBool(ctx, private, privateImportedVerbatimNameKey, imported)
}

func getImportedVerbatim(ctx context.Context, private providerutil.PrivateData) (bool, diag.Diagnostics) {
	return getPrivateBool(ctx, private, privateImportedVerbatimNameKey)
}
