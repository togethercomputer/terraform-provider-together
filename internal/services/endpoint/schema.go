package endpoint

import (
	"context"

	"github.com/hashicorp/terraform-plugin-framework/resource"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/listplanmodifier"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/planmodifier"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/stringplanmodifier"
	"github.com/togethercomputer/terraform-provider-together/internal/cidrtypes"
)

func ResourceSchema(_ context.Context) schema.Schema {
	return schema.Schema{
		MarkdownDescription: "Manages a Together dedicated inference endpoint. Create the endpoint first, then attach deployments and set each deployment's `traffic_weight` for live routing.\n\n" +
			"Optimistic-concurrency etags are kept in provider private state and are never user-configurable.\n\n" +
			"On destroy the provider clears the endpoint traffic split and waits for deployments already " +
			"draining via `tg_endpoint_deployment` Destroy. It does **not** scale-to-zero foreign / shared " +
			"deployments still `READY` — destroy fails with a listing instead.",
		Attributes: map[string]schema.Attribute{
			"id": schema.StringAttribute{
				MarkdownDescription: "Unique endpoint identifier.",
				Computed:            true,
				PlanModifiers: []planmodifier.String{
					stringplanmodifier.UseStateForUnknown(),
				},
			},
			"project_id": schema.StringAttribute{
				MarkdownDescription: "Project that owns the endpoint. Optional override — defaults to the provider `project_id` / `TOGETHER_PROJECT_ID`, or the project inferred from the API key via whoami.",
				Optional:            true,
				Computed:            true,
				PlanModifiers: []planmodifier.String{
					stringplanmodifier.RequiresReplaceIfConfigured(),
					stringplanmodifier.UseStateForUnknown(),
				},
			},
			"name": schema.StringAttribute{
				MarkdownDescription: "Inference-addressable endpoint name as configured (bare or qualified). " +
					"Immutable after create — renaming an existing endpoint fails at **plan** time " +
					"(the provider does not recreate/replace on name change). " +
					"Bare and project-qualified forms of the same name are treated as equal. " +
					"State stores this configured form even when the API returns a project-qualified name.",
				Required: true,
				PlanModifiers: []planmodifier.String{
					rejectEndpointNameChangeModifier(),
				},
			},
			"visibility": schema.StringAttribute{
				MarkdownDescription: "Who can discover the endpoint. `VISIBILITY_PRIVATE` (project-scoped) or `VISIBILITY_INTERNAL` (org-shared). Omit to let the API apply its default; the effective value is still read into state.",
				Optional:            true,
				Computed:            true,
				PlanModifiers: []planmodifier.String{
					stringplanmodifier.UseStateForUnknown(),
					useStateWhenConfigNull{},
				},
			},
			"ip_allowlist": schema.ListAttribute{
				MarkdownDescription: "CIDR ranges / addresses allowed to call this endpoint for inference (API `ipAllowlist.cidrs`). While set, requests from other addresses receive HTTP 403. At most 200 IPv4/IPv6 addresses or CIDRs. Bare hosts and host prefixes are treated as equal (`203.0.113.7` ≡ `203.0.113.7/32`, IPv6 host ≡ `/128`); state keeps the configured spelling. Omit to leave unrestricted / keep the prior value; set to `[]` to clear.",
				ElementType:         cidrtypes.CIDRType{},
				Optional:            true,
				Computed:            true,
				PlanModifiers: []planmodifier.List{
					listplanmodifier.UseStateForUnknown(),
					useStateForIPAllowlistWhenConfigNull{},
				},
			},
			"created_at": schema.StringAttribute{
				MarkdownDescription: "Creation timestamp (RFC3339).",
				Computed:            true,
				PlanModifiers: []planmodifier.String{
					stringplanmodifier.UseStateForUnknown(),
				},
			},
			// No UseStateForUnknown: the API bumps updatedAt on every PATCH, so an
			// in-place update must plan this as unknown. Keeping the prior value made
			// Terraform fail "Provider produced inconsistent result after apply".
			"updated_at": schema.StringAttribute{
				MarkdownDescription: "Last update timestamp (RFC3339).",
				Computed:            true,
			},
		},
	}
}

func (r *Resource) Schema(ctx context.Context, _ resource.SchemaRequest, resp *resource.SchemaResponse) {
	resp.Schema = ResourceSchema(ctx)
}
