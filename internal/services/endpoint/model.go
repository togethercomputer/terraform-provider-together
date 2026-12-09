package endpoint

import (
	"context"

	"github.com/hashicorp/terraform-plugin-framework/attr"
	"github.com/hashicorp/terraform-plugin-framework/types"
	"github.com/togethercomputer/terraform-provider-together/internal/cidrtypes"
	"github.com/togethercomputer/terraform-provider-together/internal/providerutil"
	"github.com/togethercomputer/together-go"
)

type Model struct {
	ID          types.String `tfsdk:"id"`
	ProjectID   types.String `tfsdk:"project_id"`
	Name        types.String `tfsdk:"name"`
	Visibility  types.String `tfsdk:"visibility"`
	IPAllowlist types.List   `tfsdk:"ip_allowlist"`
	CreatedAt   types.String `tfsdk:"created_at"`
	UpdatedAt   types.String `tfsdk:"updated_at"`
}

// flattenEndpoint maps API fields into state. Returns the opaque etag for
// private-state storage (not exposed in the schema).
func flattenEndpoint(ctx context.Context, ep *together.Endpoint, data *Model) string {
	configured := ""
	if !data.Name.IsNull() && !data.Name.IsUnknown() {
		configured = data.Name.ValueString()
	}
	data.ID = types.StringValue(ep.ID)
	data.ProjectID = types.StringValue(ep.ProjectID)
	data.Name = types.StringValue(providerutil.PreferConfiguredName(configured, ep.Name))
	if ep.Visibility != "" {
		data.Visibility = types.StringValue(string(ep.Visibility))
	} else {
		data.Visibility = types.StringNull()
	}
	data.IPAllowlist = flattenIPAllowlist(ctx, ep, data.IPAllowlist)
	if !ep.CreatedAt.IsZero() {
		data.CreatedAt = types.StringValue(ep.CreatedAt.UTC().Format("2006-01-02T15:04:05Z07:00"))
	}
	if !ep.UpdatedAt.IsZero() {
		data.UpdatedAt = types.StringValue(ep.UpdatedAt.UTC().Format("2006-01-02T15:04:05Z07:00"))
	}
	return ep.Etag
}

// flattenIPAllowlist maps API ipAllowlist.cidrs into a Terraform list.
// Absent/empty API: keep a configured empty list (`[]`) so clear round-trips;
// null when prior is null/omitted so omit stays plan-quiet.
// PreferConfigured keeps prior/configured spellings when they are semantically
// equal to the API echo (bare IP ≡ /32, IPv6 host ≡ /128); membership follows API.
func flattenIPAllowlist(ctx context.Context, ep *together.Endpoint, prior types.List) types.List {
	elemType := cidrtypes.CIDRType{}
	if ep == nil || !ep.JSON.IPAllowlist.Valid() || len(ep.IPAllowlist.Cidrs) == 0 {
		if !prior.IsNull() && !prior.IsUnknown() && len(prior.Elements()) == 0 {
			empty, diags := types.ListValue(elemType, []attr.Value{})
			if diags.HasError() {
				return types.ListNull(elemType)
			}
			return empty
		}
		return types.ListNull(elemType)
	}
	elems := make([]attr.Value, 0, len(ep.IPAllowlist.Cidrs))
	for _, cidr := range ep.IPAllowlist.Cidrs {
		elems = append(elems, cidrtypes.NewCIDRValue(cidr))
	}
	apiList, diags := types.ListValue(elemType, elems)
	if diags.HasError() {
		return types.ListNull(elemType)
	}
	return cidrtypes.PreferConfiguredList(ctx, prior, apiList)
}
