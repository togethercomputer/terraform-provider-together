package endpoint

import (
	"context"
	"errors"
	"net/http"
	"strings"

	"github.com/hashicorp/terraform-plugin-framework/diag"
	"github.com/hashicorp/terraform-plugin-framework/path"
	"github.com/hashicorp/terraform-plugin-framework/resource"
	"github.com/hashicorp/terraform-plugin-framework/types"
	"github.com/togethercomputer/terraform-provider-together/internal/logging"
	"github.com/togethercomputer/terraform-provider-together/internal/providerutil"
	"github.com/togethercomputer/together-go"
	"github.com/togethercomputer/together-go/option"
)

var (
	_ resource.Resource                = (*Resource)(nil)
	_ resource.ResourceWithConfigure   = (*Resource)(nil)
	_ resource.ResourceWithImportState = (*Resource)(nil)
)

func NewResource() resource.Resource {
	return &Resource{}
}

type Resource struct {
	client *together.Client
}

func (r *Resource) Metadata(_ context.Context, req resource.MetadataRequest, resp *resource.MetadataResponse) {
	resp.TypeName = req.ProviderTypeName + "_endpoint"
}

func (r *Resource) Configure(_ context.Context, req resource.ConfigureRequest, resp *resource.ConfigureResponse) {
	client, diags := providerutil.ClientFromProviderData(req.ProviderData)
	resp.Diagnostics.Append(diags...)
	if resp.Diagnostics.HasError() || client == nil {
		return
	}
	r.client = client
}

func (r *Resource) Create(ctx context.Context, req resource.CreateRequest, resp *resource.CreateResponse) {
	var data Model
	resp.Diagnostics.Append(req.Plan.Get(ctx, &data)...)
	if resp.Diagnostics.HasError() {
		return
	}

	params := together.EndpointNewParams{
		ProjectID: providerutil.ProjectIDOpt(data.ProjectID),
		Name:      data.Name.ValueString(),
	}
	if vis, ok := visibilityNewParam(data.Visibility); ok {
		params.Visibility = vis
	} else if !data.Visibility.IsNull() && !data.Visibility.IsUnknown() {
		resp.Diagnostics.AddError(
			"invalid visibility",
			`visibility must be "VISIBILITY_PRIVATE" or "VISIBILITY_INTERNAL"`,
		)
		return
	}
	allow, ok, allowDiags := ipAllowlistParam(ctx, data.IPAllowlist)
	resp.Diagnostics.Append(allowDiags...)
	if resp.Diagnostics.HasError() {
		return
	}
	if ok {
		params.IPAllowlist = allow
	}

	ep, err := r.client.Endpoints.New(ctx, params, option.WithMiddleware(logging.Middleware(ctx)))
	if err != nil {
		resp.Diagnostics.AddError("failed to create endpoint", err.Error())
		return
	}
	etag := flattenEndpoint(ctx, ep, &data)
	resp.Diagnostics.Append(providerutil.SetPrivateEtag(ctx, resp.Private, etag)...)
	if resp.Diagnostics.HasError() {
		return
	}
	resp.Diagnostics.Append(resp.State.Set(ctx, &data)...)
}

func (r *Resource) Read(ctx context.Context, req resource.ReadRequest, resp *resource.ReadResponse) {
	var data Model
	resp.Diagnostics.Append(req.State.Get(ctx, &data)...)
	if resp.Diagnostics.HasError() {
		return
	}

	ep, err := r.client.Endpoints.Get(
		ctx,
		data.ID.ValueString(),
		together.EndpointGetParams{ProjectID: providerutil.ProjectIDOpt(data.ProjectID)},
		option.WithMiddleware(logging.Middleware(ctx)),
	)
	if err != nil {
		var apierr *together.Error
		if errors.As(err, &apierr) && apierr.StatusCode == http.StatusNotFound {
			resp.Diagnostics.AddWarning("Resource not found", "The endpoint was not found on the server and will be removed from state.")
			resp.State.RemoveResource(ctx)
			return
		}
		resp.Diagnostics.AddError("failed to read endpoint", err.Error())
		return
	}
	etag := flattenEndpoint(ctx, ep, &data)
	resp.Diagnostics.Append(providerutil.SetPrivateEtag(ctx, resp.Private, etag)...)
	if resp.Diagnostics.HasError() {
		return
	}
	resp.Diagnostics.Append(resp.State.Set(ctx, &data)...)
}

func (r *Resource) Update(ctx context.Context, req resource.UpdateRequest, resp *resource.UpdateResponse) {
	var plan Model
	resp.Diagnostics.Append(req.Plan.Get(ctx, &plan)...)
	if resp.Diagnostics.HasError() {
		return
	}
	var state Model
	resp.Diagnostics.Append(req.State.Get(ctx, &state)...)
	if resp.Diagnostics.HasError() {
		return
	}

	params := together.EndpointUpdateParams{
		ProjectID: providerutil.ProjectIDOpt(plan.ProjectID),
	}
	var masks []string

	if !plan.Visibility.Equal(state.Visibility) && !plan.Visibility.IsNull() && !plan.Visibility.IsUnknown() {
		vis, ok := visibilityUpdateParam(plan.Visibility)
		if !ok {
			resp.Diagnostics.AddError(
				"invalid visibility",
				`visibility must be "VISIBILITY_PRIVATE" or "VISIBILITY_INTERNAL"`,
			)
			return
		}
		params.Visibility = vis
		masks = append(masks, "visibility")
	}

	// Empty list clears (ok=true, cidrs=[]); null/omit does not patch allowlist
	// (plan modifier keeps prior state when config omits the attribute).
	if !plan.IPAllowlist.Equal(state.IPAllowlist) && !plan.IPAllowlist.IsNull() && !plan.IPAllowlist.IsUnknown() {
		allow, ok, diags := ipAllowlistParam(ctx, plan.IPAllowlist)
		resp.Diagnostics.Append(diags...)
		if resp.Diagnostics.HasError() {
			return
		}
		if ok {
			params.IPAllowlist = allow
			// Clearing requires the nested field mask; a parent-only
			// updateMask=ipAllowlist with empty cidrs returns 400.
			masks = append(masks, ipAllowlistUpdateMask(allow.Cidrs))
		}
	}

	if len(masks) == 0 {
		ep, err := r.client.Endpoints.Get(
			ctx,
			state.ID.ValueString(),
			together.EndpointGetParams{ProjectID: providerutil.ProjectIDOpt(plan.ProjectID)},
			option.WithMiddleware(logging.Middleware(ctx)),
		)
		if err != nil {
			resp.Diagnostics.AddError("failed to refresh endpoint", err.Error())
			return
		}
		etag := flattenEndpoint(ctx, ep, &plan)
		resp.Diagnostics.Append(providerutil.SetPrivateEtag(ctx, resp.Private, etag)...)
		if resp.Diagnostics.HasError() {
			return
		}
		resp.Diagnostics.Append(resp.State.Set(ctx, &plan)...)
		return
	}

	etag, diags := providerutil.GetPrivateEtag(ctx, req.Private)
	resp.Diagnostics.Append(diags...)
	if resp.Diagnostics.HasError() {
		return
	}
	if etag != "" {
		params.Etag = together.String(etag)
	}
	params.UpdateMask = together.String(strings.Join(masks, ","))

	ep, err := r.client.Endpoints.Update(
		ctx,
		state.ID.ValueString(),
		params,
		option.WithMiddleware(logging.Middleware(ctx)),
	)
	if err != nil && isConflict(err) {
		current, getErr := r.client.Endpoints.Get(
			ctx,
			state.ID.ValueString(),
			together.EndpointGetParams{ProjectID: providerutil.ProjectIDOpt(plan.ProjectID)},
			option.WithMiddleware(logging.Middleware(ctx)),
		)
		if getErr != nil {
			resp.Diagnostics.AddError("failed to update endpoint", err.Error())
			return
		}
		params.Etag = together.String(current.Etag)
		ep, err = r.client.Endpoints.Update(
			ctx,
			state.ID.ValueString(),
			params,
			option.WithMiddleware(logging.Middleware(ctx)),
		)
	}
	if err != nil {
		resp.Diagnostics.AddError("failed to update endpoint", err.Error())
		return
	}
	etag = flattenEndpoint(ctx, ep, &plan)
	resp.Diagnostics.Append(providerutil.SetPrivateEtag(ctx, resp.Private, etag)...)
	if resp.Diagnostics.HasError() {
		return
	}
	resp.Diagnostics.Append(resp.State.Set(ctx, &plan)...)
}

func visibilityNewParam(v types.String) (together.EndpointNewParamsVisibility, bool) {
	if v.IsNull() || v.IsUnknown() {
		return "", false
	}
	switch v.ValueString() {
	case string(together.EndpointNewParamsVisibilityVisibilityPrivate):
		return together.EndpointNewParamsVisibilityVisibilityPrivate, true
	case string(together.EndpointNewParamsVisibilityVisibilityInternal):
		return together.EndpointNewParamsVisibilityVisibilityInternal, true
	default:
		return "", false
	}
}

func visibilityUpdateParam(v types.String) (together.EndpointUpdateParamsVisibility, bool) {
	if v.IsNull() || v.IsUnknown() {
		return "", false
	}
	switch v.ValueString() {
	case string(together.EndpointUpdateParamsVisibilityVisibilityPrivate):
		return together.EndpointUpdateParamsVisibilityVisibilityPrivate, true
	case string(together.EndpointUpdateParamsVisibilityVisibilityInternal):
		return together.EndpointUpdateParamsVisibilityVisibilityInternal, true
	default:
		return "", false
	}
}

// ipAllowlistParam expands a Terraform list into the SDK nested param.
// Null/unknown → omitted (ok=false). Empty list is still ok=true with empty
// cidrs so callers can clear on update.
func ipAllowlistParam(ctx context.Context, list types.List) (together.EndpointIPAllowlistParam, bool, diag.Diagnostics) {
	var diags diag.Diagnostics
	if list.IsNull() || list.IsUnknown() {
		return together.EndpointIPAllowlistParam{}, false, diags
	}
	var cidrs []string
	diags.Append(list.ElementsAs(ctx, &cidrs, false)...)
	if diags.HasError() {
		return together.EndpointIPAllowlistParam{}, false, diags
	}
	if cidrs == nil {
		cidrs = []string{}
	}
	return together.EndpointIPAllowlistParam{Cidrs: cidrs}, true, diags
}

// ipAllowlistUpdateMask returns the REST updateMask field path for an
// ipAllowlist patch. Empty cidrs must target the nested cidrs field
// (updateMask=ipAllowlist.cidrs); non-empty updates keep the parent path.
func ipAllowlistUpdateMask(cidrs []string) string {
	if len(cidrs) == 0 {
		return "ipAllowlist.cidrs"
	}
	return "ipAllowlist"
}

func (r *Resource) Delete(ctx context.Context, req resource.DeleteRequest, resp *resource.DeleteResponse) {
	var data Model
	resp.Diagnostics.Append(req.State.Get(ctx, &data)...)
	if resp.Diagnostics.HasError() {
		return
	}

	etag, diags := providerutil.GetPrivateEtag(ctx, req.Private)
	resp.Diagnostics.Append(diags...)
	if resp.Diagnostics.HasError() {
		return
	}

	// Clear traffic, wait for already-draining children, refuse foreign READY
	// deployments (do not scale-to-zero shared/foreign deps), then DELETE.
	if err := r.deleteEndpoint(ctx, data, etag); err != nil {
		resp.Diagnostics.AddError("failed to delete endpoint", err.Error())
		return
	}
}

func (r *Resource) ImportState(ctx context.Context, req resource.ImportStateRequest, resp *resource.ImportStateResponse) {
	resource.ImportStatePassthroughID(ctx, path.Root("id"), req, resp)
}

func isConflict(err error) bool {
	var apierr *together.Error
	if errors.As(err, &apierr) {
		if apierr.StatusCode == http.StatusConflict || apierr.StatusCode == http.StatusPreconditionFailed {
			return true
		}
	}
	msg := strings.ToLower(err.Error())
	return strings.Contains(msg, " 409 ") ||
		strings.Contains(msg, "conflict") ||
		strings.Contains(msg, " 412 ") ||
		strings.Contains(msg, "precondition")
}
