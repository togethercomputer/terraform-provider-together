package model

import (
	"context"
	"errors"
	"net/http"
	"strings"

	"github.com/hashicorp/terraform-plugin-framework/path"
	"github.com/hashicorp/terraform-plugin-framework/resource"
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
	resp.TypeName = req.ProviderTypeName + "_model"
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

	// Visibility is not exposed; omit so the API applies its default.
	params := together.ModelNewParams{
		ProjectID:   providerutil.ProjectIDOpt(data.ProjectID),
		BaseModelID: data.BaseModelID.ValueString(),
		Name:        data.Name.ValueString(),
		Type:        data.Type.ValueString(),
	}
	if !data.Description.IsNull() && !data.Description.IsUnknown() {
		params.Description = together.String(data.Description.ValueString())
	}

	m, err := r.client.Models.New(ctx, params, option.WithMiddleware(logging.Middleware(ctx)))
	if err != nil {
		resp.Diagnostics.AddError("failed to create model", err.Error())
		return
	}

	flattenModel(m, &data)

	resp.Diagnostics.Append(resp.State.Set(ctx, &data)...)
}

func (r *Resource) Read(ctx context.Context, req resource.ReadRequest, resp *resource.ReadResponse) {
	var data Model
	resp.Diagnostics.Append(req.State.Get(ctx, &data)...)
	if resp.Diagnostics.HasError() {
		return
	}

	m, err := r.client.Models.Get(
		ctx,
		data.ID.ValueString(),
		together.ModelGetParams{ProjectID: providerutil.ProjectIDOpt(data.ProjectID)},
		option.WithMiddleware(logging.Middleware(ctx)),
	)
	if err != nil {
		var apierr *together.Error
		if errors.As(err, &apierr) && apierr.StatusCode == http.StatusNotFound {
			resp.Diagnostics.AddWarning("Resource not found", "The model was not found on the server and will be removed from state.")
			resp.State.RemoveResource(ctx)
			return
		}
		resp.Diagnostics.AddError("failed to read model", err.Error())
		return
	}
	flattenModel(m, &data)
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

	params := together.ModelUpdateParams{
		ProjectID: providerutil.ProjectIDOpt(plan.ProjectID),
		Name:      together.String(plan.Name.ValueString()),
	}
	masks := []string{"name"}
	if !plan.Description.IsNull() && !plan.Description.IsUnknown() {
		params.Description = together.String(plan.Description.ValueString())
		masks = append(masks, "description")
	}
	params.UpdateMask = together.String(strings.Join(masks, ","))

	m, err := r.client.Models.Update(
		ctx,
		state.ID.ValueString(),
		params,
		option.WithMiddleware(logging.Middleware(ctx)),
	)
	if err != nil {
		resp.Diagnostics.AddError("failed to update model", err.Error())
		return
	}
	flattenModel(m, &plan)
	// Create-only type: prefer plan (config) over null state after import.
	if plan.Type.IsNull() || plan.Type.IsUnknown() || plan.Type.ValueString() == "" {
		plan.Type = state.Type
	}
	resp.Diagnostics.Append(resp.State.Set(ctx, &plan)...)
}

func (r *Resource) Delete(ctx context.Context, req resource.DeleteRequest, resp *resource.DeleteResponse) {
	var data Model
	resp.Diagnostics.Append(req.State.Get(ctx, &data)...)
	if resp.Diagnostics.HasError() {
		return
	}

	_, err := r.client.Models.Delete(
		ctx,
		data.ID.ValueString(),
		together.ModelDeleteParams{ProjectID: providerutil.ProjectIDOpt(data.ProjectID)},
		option.WithMiddleware(logging.Middleware(ctx)),
	)
	if err != nil {
		var apierr *together.Error
		if errors.As(err, &apierr) && apierr.StatusCode == http.StatusNotFound {
			return
		}
		resp.Diagnostics.AddError("failed to delete model", err.Error())
		return
	}
}

func (r *Resource) ImportState(ctx context.Context, req resource.ImportStateRequest, resp *resource.ImportStateResponse) {
	resource.ImportStatePassthroughID(ctx, path.Root("id"), req, resp)
}
