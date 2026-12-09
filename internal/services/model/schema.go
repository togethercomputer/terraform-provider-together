package model

import (
	"context"

	"github.com/hashicorp/terraform-plugin-framework/resource"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/planmodifier"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/stringplanmodifier"
)

// requiresReplaceIfModelTypeChanged replaces only when both state and config
// have a known volume type that differs (singular/plural forms equal). Null
// state after import does not force replace — Read seeds type from API weights.
func requiresReplaceIfModelTypeChanged() planmodifier.String {
	return stringplanmodifier.RequiresReplaceIf(
		func(_ context.Context, req planmodifier.StringRequest, resp *stringplanmodifier.RequiresReplaceIfFuncResponse) {
			if req.ConfigValue.IsNull() || req.ConfigValue.IsUnknown() ||
				req.StateValue.IsNull() || req.StateValue.IsUnknown() {
				// Import leaves type null until Read seeds it; do not destroy.
				resp.RequiresReplace = false
				return
			}
			resp.RequiresReplace = !modelTypeSemanticallyEqual(
				req.ConfigValue.ValueString(),
				req.StateValue.ValueString(),
			)
		},
		"Replace only when the volume type changes (`model`/`models` and `adapter`/`adapters` are equal).",
		"Replace only when the volume type changes (`model`/`models` and `adapter`/`adapters` are equal).",
	)
}

func ResourceSchema(_ context.Context) schema.Schema {
	return schema.Schema{
		MarkdownDescription: "Registers a custom model resource in a Together project. Upload or import model files separately before deploying. For Together-hosted base models, prefer `data.tg_supported_model` instead.",
		Attributes: map[string]schema.Attribute{
			"id": schema.StringAttribute{
				MarkdownDescription: "Unique model identifier.",
				Computed:            true,
				PlanModifiers: []planmodifier.String{
					stringplanmodifier.UseStateForUnknown(),
				},
			},
			"project_id": schema.StringAttribute{
				MarkdownDescription: "Project that owns the model. Optional override — defaults to the provider `project_id` / `TOGETHER_PROJECT_ID`, or the project inferred from the API key via whoami.",
				Optional:            true,
				Computed:            true,
				PlanModifiers: []planmodifier.String{
					stringplanmodifier.RequiresReplaceIfConfigured(),
					stringplanmodifier.UseStateForUnknown(),
				},
			},
			"name": schema.StringAttribute{
				MarkdownDescription: "Model name as configured (bare or `<project_slug>/<model_name>`). State stores this configured form even when the API returns a project-qualified name.",
				Required:            true,
			},
			"base_model_id": schema.StringAttribute{
				MarkdownDescription: "ID of the supported base model this custom model is derived from.",
				Required:            true,
				PlanModifiers: []planmodifier.String{
					stringplanmodifier.RequiresReplace(),
				},
			},
			"type": schema.StringAttribute{
				MarkdownDescription: "Volume type to create. One of `model`, `adapter` (plurals also accepted by the API).",
				Required:            true,
				PlanModifiers: []planmodifier.String{
					requiresReplaceIfModelTypeChanged(),
				},
			},
			"description": schema.StringAttribute{
				MarkdownDescription: "Human-readable description of the model.",
				Optional:            true,
				Computed:            true,
				PlanModifiers: []planmodifier.String{
					stringplanmodifier.UseStateForUnknown(),
				},
			},
			"resource_name": schema.StringAttribute{
				MarkdownDescription: "Canonical model resource path `projects/{projectId}/models/{modelId}` for use in deployments.",
				Computed:            true,
				PlanModifiers: []planmodifier.String{
					stringplanmodifier.UseStateForUnknown(),
				},
			},
			"organization_id": schema.StringAttribute{
				MarkdownDescription: "Organization that owns the model's project.",
				Computed:            true,
				PlanModifiers: []planmodifier.String{
					stringplanmodifier.UseStateForUnknown(),
				},
			},
		},
	}
}

func (r *Resource) Schema(ctx context.Context, _ resource.SchemaRequest, resp *resource.SchemaResponse) {
	resp.Schema = ResourceSchema(ctx)
}
