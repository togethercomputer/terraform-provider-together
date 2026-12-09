package endpoint_deployment

import (
	"context"

	"github.com/hashicorp/terraform-plugin-framework-timeouts/resource/timeouts"
	"github.com/hashicorp/terraform-plugin-framework/resource"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/booldefault"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/int64planmodifier"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/listplanmodifier"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/objectplanmodifier"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/planmodifier"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/stringplanmodifier"
	"github.com/hashicorp/terraform-plugin-framework/schema/validator"
	"github.com/hashicorp/terraform-plugin-framework/types"
)

func ResourceSchema(ctx context.Context) schema.Schema {
	return schema.Schema{
		MarkdownDescription: "Manages a model deployment under a Together dedicated endpoint.\n\n" +
			"Set `traffic_weight` for this deployment's relative share of the endpoint's live " +
			"traffic. Sibling weights are relative (they need not sum to 1); the API normalizes. " +
			"`0` keeps the deployment out of the live split.\n\n" +
			"Optional `name` is a PreferConfigured **base** when set: plan/state keep the configured " +
			"string (never Unknown / never rewritten); the API name is `name-<suffix>` stored via " +
			"private state. Renaming the base after create is rejected at plan time. " +
			"`model` / `config` / `placement` changes use a **zero-downtime swap** that allocates a " +
			"new suffix under the same base.\n\n" +
			"Omit `name` for a provider-managed `td-<suffix>` name (computed `name` holds the final " +
			"API name). `model` / `config` / `placement` changes then also swap with a fresh " +
			"`td-<suffix>`. Swap creates a new deployment with the same `traffic_weight` (dual full " +
			"weight is OK), waits until `READY` (`timeouts.create`), then DELETEs the old one. " +
			"On timeout/`FAILED` the provider deletes the new deployment and leaves the old one serving.\n\n" +
			"`placement` is **optional** — omit it to use the API default. When set, provide exactly one of " +
			"`profile` or `inline` (ExactlyOneOf).\n\n" +
			"Optimistic-concurrency etags are kept in provider private state and are never user-configurable.\n\n" +
			"Set `wait_for_ready = true` to block Create until the deployment reaches `READY` " +
			"(fails on `FAILED`). Swap always waits for ready regardless of this flag. " +
			"Polling is bounded by `timeouts.create` (default **90 minutes**; " +
			"cold image pulls on large GPUs can take 45–50m+). Default `wait_for_ready = false` returns " +
			"once create + traffic upsert succeed (often still `PROVISIONING`).\n\n" +
			"On destroy the provider scales every target (swap sides + primary) to " +
			"`min_replicas=0` / `max_replicas=0`, waits drains in parallel, then DELETEs " +
			"(sides before primary). Bounded by `timeouts.delete` (default **45 minutes**). " +
			"The backend removes deployments from the endpoint traffic split automatically.",
		Attributes: map[string]schema.Attribute{
			"id": schema.StringAttribute{
				MarkdownDescription: "Unique deployment identifier.",
				Computed:            true,
				PlanModifiers: []planmodifier.String{
					stringplanmodifier.UseStateForUnknown(),
				},
			},
			"endpoint_id": schema.StringAttribute{
				MarkdownDescription: "ID of the parent endpoint.",
				Required:            true,
				PlanModifiers: []planmodifier.String{
					stringplanmodifier.RequiresReplace(),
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
				MarkdownDescription: "Optional PreferConfigured deployment name base. When set, plan/state keep the " +
					"configured form (bare vs project-qualified are equal) and never plan Unknown or a rewritten " +
					"`name-<suffix>` string — the managed API suffix lives in private state. Renaming the base " +
					"after create is rejected at plan time. `model` / `config` / `placement` changes allocate a " +
					"new `name-<suffix>` via zero-downtime swap. Omit `name` for a provider-managed `td-<suffix>` " +
					"name (computed `name` then holds the final API name) with the same swap behavior. Import " +
					"keeps the remote name verbatim until the next swap.",
				Optional: true,
				Computed: true,
				PlanModifiers: []planmodifier.String{
					managedDeploymentName(),
				},
			},
			"model": schema.StringAttribute{
				MarkdownDescription: "Model resource name in the form `projects/{projectId}/models/{modelId}[/revisions/{revisionId}]`. " +
					"Prefer values from `data.tg_supported_model` or `tg_model`. Omit the revision segment to pin the latest " +
					"revision at create — the API always returns a `/revisions/rv_...` form, but state keeps your configured " +
					"string (bare vs revision-qualified are treated as equal for plan/swap). " +
					"Changing to a different model triggers a zero-downtime deployment swap (new managed suffix under the " +
					"same PreferConfigured base, or a fresh `td-<suffix>` when `name` is omitted).",
				Optional: true,
				Computed: true,
				PlanModifiers: []planmodifier.String{
					stringplanmodifier.UseStateForUnknown(),
					suppressModelRevisionDriftModifier(),
				},
			},
			"config": schema.StringAttribute{
				MarkdownDescription: "Pinned immutable config revision in the form `projects/{projectId}/configs/{configRevisionId}`. Prefer values from a supported-model deployment profile. Changing this triggers a zero-downtime deployment swap (new managed suffix under the PreferConfigured base, or a fresh `td-<suffix>` when `name` is omitted).",
				Optional:            true,
				Computed:            true,
				PlanModifiers: []planmodifier.String{
					stringplanmodifier.UseStateForUnknown(),
				},
			},
			"inactive_timeout": schema.Int64Attribute{
				MarkdownDescription: "Minutes without an inference request before the deployment stops automatically. `0` disables automatic stopping; otherwise 30–1440. Mutable on update.",
				Optional:            true,
				Computed:            true,
				PlanModifiers: []planmodifier.Int64{
					int64planmodifier.UseStateForUnknown(),
				},
			},
			"max_concurrent_requests_per_replica": schema.StringAttribute{
				MarkdownDescription: "Maximum in-flight inference requests per replica. If omitted, the platform uses one less than the config's per-replica concurrency limit (health-check slot). `0` means unlimited when the config limit is 1 or less. Mutable without restarting replicas.",
				Optional:            true,
				Computed:            true,
				PlanModifiers: []planmodifier.String{
					stringplanmodifier.UseStateForUnknown(),
				},
			},
			"placement": schema.SingleNestedAttribute{
				MarkdownDescription: "Where the deployment is scheduled. **Optional** — omit to use the API default. " +
					"When set, provide exactly one of `profile` or `inline`. Changing placement triggers a zero-downtime deployment swap (new managed suffix under the PreferConfigured base, or a fresh `td-<suffix>` when `name` is omitted).",
				Optional: true,
				Validators: []validator.Object{
					// Custom: skip when placement is null (omit = API default).
					// Stock ExactlyOneOf incorrectly requires a child even when parent is omitted.
					placementOneOfValidator(),
				},
				Attributes: map[string]schema.Attribute{
					"profile": schema.StringAttribute{
						MarkdownDescription: "UID of a saved placement profile.",
						Optional:            true,
					},
					"inline": schema.SingleNestedAttribute{
						MarkdownDescription: "Inline placement: regions + enforcement constraint.",
						Optional:            true,
						Attributes: map[string]schema.Attribute{
							"regions": schema.ListAttribute{
								MarkdownDescription: "Regions where the deployment may run. Multiple regions allow best-effort replica spreading.",
								ElementType:         types.StringType,
								Optional:            true,
							},
							"constraint": schema.StringAttribute{
								MarkdownDescription: "How strictly regions are enforced: `ENFORCEMENT_REQUIRED` or `ENFORCEMENT_PREFERRED`.",
								Optional:            true,
							},
							"hipaa": schema.BoolAttribute{
								MarkdownDescription: "When true, restrict placement to HIPAA-attested clusters.",
								Optional:            true,
							},
						},
					},
				},
			},
			"autoscaling": schema.SingleNestedAttribute{
				MarkdownDescription: "Replica bounds, stabilization windows, scaling metrics, and rate-limit policies.",
				Required:            true,
				Attributes: map[string]schema.Attribute{
					"min_replicas": schema.Int64Attribute{
						MarkdownDescription: "Minimum number of replicas.",
						Required:            true,
					},
					"max_replicas": schema.Int64Attribute{
						MarkdownDescription: "Maximum number of replicas. Defaults to min_replicas when omitted by the API.",
						Optional:            true,
						Computed:            true,
						PlanModifiers: []planmodifier.Int64{
							int64planmodifier.UseStateForUnknown(),
						},
					},
					"scale_up_window": schema.StringAttribute{
						MarkdownDescription: "Stabilization window before scaling up (duration string, e.g. `0s`, `30s`).",
						Optional:            true,
						Computed:            true,
						PlanModifiers: []planmodifier.String{
							stringplanmodifier.UseStateForUnknown(),
							suppressDurationEquivalentDriftModifier(),
						},
					},
					"scale_down_window": schema.StringAttribute{
						MarkdownDescription: "Time a lower replica recommendation must remain stable before scaling down. Defaults to `5m`.",
						Optional:            true,
						Computed:            true,
						PlanModifiers: []planmodifier.String{
							stringplanmodifier.UseStateForUnknown(),
							suppressDurationEquivalentDriftModifier(),
						},
					},
					"scale_to_zero_window": schema.StringAttribute{
						MarkdownDescription: "Idle period after which the deployment automatically stops and releases replicas (duration string).",
						Optional:            true,
						Computed:            true,
						PlanModifiers: []planmodifier.String{
							stringplanmodifier.UseStateForUnknown(),
							suppressDurationEquivalentDriftModifier(),
						},
					},
					"scaling_metrics": schema.ListNestedAttribute{
						MarkdownDescription: "Metrics and targets that drive replica recommendations. When omitted, the platform uses concurrent in-flight requests per replica.",
						Optional:            true,
						Computed:            true,
						PlanModifiers: []planmodifier.List{
							listplanmodifier.UseStateForUnknown(),
						},
						NestedObject: schema.NestedAttributeObject{
							Attributes: map[string]schema.Attribute{
								"name": schema.StringAttribute{
									MarkdownDescription: "Allowlisted metric name (e.g. `inflight_requests`, `gpu_utilization`, `ttft`).",
									Required:            true,
								},
								"type": schema.StringAttribute{
									MarkdownDescription: "Target type: `METRIC_TARGET_TYPE_VALUE`, `METRIC_TARGET_TYPE_UTILIZATION`, or `METRIC_TARGET_TYPE_AVERAGE_VALUE`.",
									Required:            true,
								},
								"target": schema.Float64Attribute{
									MarkdownDescription: "Target interpreted according to `type`.",
									Required:            true,
								},
								"percentile": schema.StringAttribute{
									MarkdownDescription: "For latency metrics: `p50`, `p90`, `p95`, or `p99`.",
									Optional:            true,
								},
							},
						},
					},
					"scale_up":   scalingRulesAttribute("Rate limits applied after scale-up stabilization."),
					"scale_down": scalingRulesAttribute("Rate limits applied after scale-down stabilization."),
				},
				PlanModifiers: []planmodifier.Object{
					objectplanmodifier.UseStateForUnknown(),
				},
			},
			"traffic_weight": schema.Float64Attribute{
				MarkdownDescription: "Relative live-traffic weight for this deployment on its endpoint. " +
					"Required; `0` is allowed and means the deployment is not in the live split. " +
					"Weights across sibling deployments are relative — they are **not** required to sum to 1; " +
					"the API normalizes.",
				Required: true,
			},
			"wait_for_ready": schema.BoolAttribute{
				MarkdownDescription: "When true, Create polls until `status_state` is `DEPLOYMENT_STATE_READY` and " +
					"fails if the deployment reaches `DEPLOYMENT_STATE_FAILED`. Defaults to `false` so Create " +
					"returns after POST + traffic upsert (often while still `DEPLOYMENT_STATE_PROVISIONING`). " +
					"Zero-downtime swaps always wait for ready regardless of this flag. " +
					"Poll duration is controlled by `timeouts.create` (default **90 minutes**).",
				Optional: true,
				Computed: true,
				Default:  booldefault.StaticBool(false),
			},
			"hardware": schema.StringAttribute{
				MarkdownDescription: "Hardware selected by the deployment config. Pure computed — never planned " +
					"Unknown (even on swap/mutate); refreshed on Read.",
				Computed: true,
				PlanModifiers: []planmodifier.String{
					stringplanmodifier.UseStateForUnknown(),
				},
			},
			"traffic_mode": schema.StringAttribute{
				MarkdownDescription: "Whether the deployment serves live or shadow traffic. Pure computed server " +
					"state — always UseStateForUnknown; never appears as (known after apply). Refreshed on Read.",
				Computed: true,
				PlanModifiers: []planmodifier.String{
					stringplanmodifier.UseStateForUnknown(),
				},
			},
			"status_state": schema.StringAttribute{
				MarkdownDescription: "High-level lifecycle state of the deployment. Pure computed server state — " +
					"always UseStateForUnknown (even when autoscaling/traffic mutate). Refreshed on Read.",
				Computed: true,
				PlanModifiers: []planmodifier.String{
					stringplanmodifier.UseStateForUnknown(),
				},
			},
			"status_message": schema.StringAttribute{
				MarkdownDescription: "Human-readable explanation of the current state. Pure computed; never planned Unknown.",
				Computed:            true,
				PlanModifiers: []planmodifier.String{
					stringplanmodifier.UseStateForUnknown(),
				},
			},
			"ready_replicas": schema.Int64Attribute{
				MarkdownDescription: "Replicas currently ready to serve requests. Pure computed; never planned Unknown.",
				Computed:            true,
				PlanModifiers: []planmodifier.Int64{
					int64planmodifier.UseStateForUnknown(),
				},
			},
			"desired_replicas": schema.Int64Attribute{
				MarkdownDescription: "Replicas the autoscaler currently wants. Pure computed; never planned Unknown.",
				Computed:            true,
				PlanModifiers: []planmodifier.Int64{
					int64planmodifier.UseStateForUnknown(),
				},
			},
			"created_at": schema.StringAttribute{
				MarkdownDescription: "Creation timestamp (RFC3339). Pure computed — never planned Unknown " +
					"(even on swap/mutate); refreshed on Read.",
				Computed: true,
				PlanModifiers: []planmodifier.String{
					stringplanmodifier.UseStateForUnknown(),
				},
			},
			"updated_at": schema.StringAttribute{
				MarkdownDescription: "Last update timestamp (RFC3339). Pure computed; never planned Unknown. Refreshed on Read.",
				Computed:            true,
				PlanModifiers: []planmodifier.String{
					stringplanmodifier.UseStateForUnknown(),
				},
			},
		},
		Blocks: map[string]schema.Block{
			"timeouts": timeouts.Block(ctx, timeouts.Opts{
				Create: true,
				CreateDescription: "Timeout for Create when `wait_for_ready = true`, and for zero-downtime swap readiness of the **new** deployment (default `90m`). " +
					"Cold image pulls on large GPUs (e.g. B300) can take 45–50 minutes; raise this if Create/swap times out while still provisioning.",
				Delete: true,
				DeleteDescription: "Timeout for Destroy: scale all targets to 0/0, parallel drain, then DELETE (default `45m`). " +
					"Raise this if destroy times out while waiting for replicas to drain.",
			}),
		},
	}
}

func scalingRulesAttribute(desc string) schema.SingleNestedAttribute {
	return schema.SingleNestedAttribute{
		MarkdownDescription: desc,
		Optional:            true,
		Computed:            true,
		PlanModifiers: []planmodifier.Object{
			objectplanmodifier.UseStateForUnknown(),
		},
		Attributes: map[string]schema.Attribute{
			"select_policy": schema.StringAttribute{
				MarkdownDescription: "`SCALING_POLICY_SELECT_MAX`, `SCALING_POLICY_SELECT_MIN`, or `SCALING_POLICY_SELECT_DISABLED`.",
				Optional:            true,
			},
			"policies": schema.ListNestedAttribute{
				MarkdownDescription: "Trailing-window rate-limit policies.",
				Optional:            true,
				NestedObject: schema.NestedAttributeObject{
					Attributes: map[string]schema.Attribute{
						"period_seconds": schema.Int64Attribute{
							MarkdownDescription: "Trailing rate-limit window in seconds (1–1800).",
							Required:            true,
						},
						"type": schema.StringAttribute{
							MarkdownDescription: "`SCALING_POLICY_TYPE_PODS` or `SCALING_POLICY_TYPE_PERCENT`.",
							Required:            true,
						},
						"value": schema.Int64Attribute{
							MarkdownDescription: "Positive replica count or percentage used as the rate-limit amount.",
							Required:            true,
						},
					},
				},
			},
		},
	}
}

func (r *Resource) Schema(ctx context.Context, _ resource.SchemaRequest, resp *resource.SchemaResponse) {
	resp.Schema = ResourceSchema(ctx)
}
