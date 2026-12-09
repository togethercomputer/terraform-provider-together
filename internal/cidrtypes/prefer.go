package cidrtypes

import (
	"context"

	"github.com/hashicorp/terraform-plugin-framework/attr"
	"github.com/hashicorp/terraform-plugin-framework/types"
)

// PreferConfiguredList keeps prior element string forms when they are
// semantically equal to API entries (bare IP vs /32, IPv6 host vs /128,
// compressed vs expanded). Membership and order follow api — real console
// drift on allowlist contents is not hidden.
func PreferConfiguredList(ctx context.Context, prior, api types.List) types.List {
	elemType := CIDRType{}
	if api.IsNull() {
		return types.ListNull(elemType)
	}
	if api.IsUnknown() {
		return api
	}
	if prior.IsNull() || prior.IsUnknown() {
		return ensureCIDRList(ctx, api)
	}

	var priorStrs []string
	if diags := prior.ElementsAs(ctx, &priorStrs, false); diags.HasError() {
		return ensureCIDRList(ctx, api)
	}
	var apiStrs []string
	if diags := api.ElementsAs(ctx, &apiStrs, false); diags.HasError() {
		return ensureCIDRList(ctx, api)
	}

	used := make([]bool, len(priorStrs))
	elems := make([]attr.Value, 0, len(apiStrs))
	for _, apiCIDR := range apiStrs {
		kept := apiCIDR
		for i, priorCIDR := range priorStrs {
			if used[i] {
				continue
			}
			if CIDRSemanticallyEqual(priorCIDR, apiCIDR) {
				kept = priorCIDR
				used[i] = true
				break
			}
		}
		elems = append(elems, NewCIDRValue(kept))
	}

	list, diags := types.ListValue(elemType, elems)
	if diags.HasError() {
		return ensureCIDRList(ctx, api)
	}
	return list
}

// ensureCIDRList rebuilds list with CIDRType elements (API strings → CIDR values).
func ensureCIDRList(ctx context.Context, list types.List) types.List {
	elemType := CIDRType{}
	if list.IsNull() {
		return types.ListNull(elemType)
	}
	if list.IsUnknown() {
		return types.ListUnknown(elemType)
	}
	var strs []string
	if diags := list.ElementsAs(ctx, &strs, false); diags.HasError() {
		return types.ListNull(elemType)
	}
	elems := make([]attr.Value, 0, len(strs))
	for _, s := range strs {
		elems = append(elems, NewCIDRValue(s))
	}
	out, diags := types.ListValue(elemType, elems)
	if diags.HasError() {
		return types.ListNull(elemType)
	}
	return out
}
