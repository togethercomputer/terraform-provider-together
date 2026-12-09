package endpoint_deployment

import (
	"context"

	"github.com/hashicorp/terraform-plugin-framework/path"
	"github.com/hashicorp/terraform-plugin-framework/resource"
	"github.com/hashicorp/terraform-plugin-framework/types"
	"github.com/togethercomputer/terraform-provider-together/internal/providerutil"
)

var _ resource.ResourceWithModifyPlan = (*Resource)(nil)

// ModifyPlan coordinates zero-downtime swap plans when model/config/placement
// change: those attrs stay an Update (no RequiresReplace) while identity fields
// needed for the new deployment are marked Unknown so apply runs swap.
//
// When `name` is set, PreferConfigured keeps the configured base in the plan
// (never Unknown / never rewritten). When omitted, planned `name` is Unknown
// until swap allocates `td-<suffix>` (or a fresh suffix after import).
//
// Pure computed attrs (status_*, replicas, traffic_mode, updated_at, hardware,
// created_at) always keep prior state via UseStateForUnknown — they never
// appear as (known after apply), even when autoscaling/traffic/swap mutate.
// Fresh server values land on the next Read/refresh.
func (r *Resource) ModifyPlan(ctx context.Context, req resource.ModifyPlanRequest, resp *resource.ModifyPlanResponse) {
	// Destroy or missing plan/state.
	if req.Plan.Raw.IsNull() || req.State.Raw.IsNull() {
		return
	}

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

	// Whitelist: only config/API-surface attrs may Unknown or show diffs.
	// Pure live computed never leaves state values in the plan.
	preserveLiveComputedFromState(&plan, &state)

	// Omit placement = API default / not managed. Keep prior (Import-seeded)
	// placement in the plan so null config does not look like a removal swap.
	var configPlacement types.Object
	resp.Diagnostics.Append(req.Config.GetAttribute(ctx, path.Root("placement"), &configPlacement)...)
	if resp.Diagnostics.HasError() {
		return
	}
	if (configPlacement.IsNull() || configPlacement.IsUnknown()) && state.Placement != nil {
		plan.Placement = state.Placement
	}

	swapOldID, oldDiags := getSwapOldID(ctx, req.Private)
	resp.Diagnostics.Append(oldDiags...)
	if resp.Diagnostics.HasError() {
		return
	}
	// swap_old_id == state.id is sticky pre-create residue, not a pending DELETE.
	pendingOldCleanup := pendingSwapOldID(swapOldID, state.ID.ValueString()) != ""

	needsSwap := replaceForcingAttrsChanged(plan, state)
	if !needsSwap {
		// Pending OLD cleanup after a cutover must still plan an Update so a
		// bare `terraform apply` finishes destroy — private state alone is not
		// a config diff.
		if pendingOldCleanup {
			applyPendingSwapCleanupPlan(&plan)
		}
		resp.Diagnostics.Append(resp.Plan.Set(ctx, &plan)...)
		return
	}

	var configName types.String
	resp.Diagnostics.Append(req.Config.GetAttribute(ctx, path.Root("name"), &configName)...)
	if resp.Diagnostics.HasError() {
		return
	}

	// PreferConfigured named path: keep config `name` in plan. Unnamed: name
	// Unknown until swap allocates. id is Unknown during swap; hardware /
	// created_at and other pure computed stay pinned from prior state.
	if !stringAttrConfigured(configName) {
		plan.Name = types.StringUnknown()
	} else if plan.Name.IsUnknown() || plan.Name.IsNull() {
		plan.Name = configName
	}
	plan.ID = types.StringUnknown()

	resp.Diagnostics.Append(resp.Plan.Set(ctx, &plan)...)
}

// inplaceConfigChanged reports whether Update would PATCH or upsert traffic.
// Autoscaling min/max and other config attrs stay plan-visible when they differ.
func inplaceConfigChanged(plan, state Model) bool {
	if plan.Autoscaling != nil && autoscalingChanged(plan.Autoscaling, state.Autoscaling) {
		return true
	}
	if !plan.InactiveTimeout.Equal(state.InactiveTimeout) &&
		!plan.InactiveTimeout.IsNull() && !plan.InactiveTimeout.IsUnknown() {
		return true
	}
	if !plan.MaxConcurrentRequestsPerReplica.Equal(state.MaxConcurrentRequestsPerReplica) &&
		stringAttrSet(plan.MaxConcurrentRequestsPerReplica) {
		return true
	}
	if plannedTrafficWeight(plan) != plannedTrafficWeight(state) {
		return true
	}
	return false
}

func preserveLiveComputedFromState(plan, state *Model) {
	if plan.Hardware.IsUnknown() {
		plan.Hardware = state.Hardware
	}
	if plan.CreatedAt.IsUnknown() {
		plan.CreatedAt = state.CreatedAt
	}
	if plan.TrafficMode.IsUnknown() {
		plan.TrafficMode = state.TrafficMode
	}
	if plan.StatusState.IsUnknown() {
		plan.StatusState = state.StatusState
	}
	if plan.StatusMessage.IsUnknown() {
		plan.StatusMessage = state.StatusMessage
	}
	if plan.ReadyReplicas.IsUnknown() {
		plan.ReadyReplicas = state.ReadyReplicas
	}
	if plan.DesiredReplicas.IsUnknown() {
		plan.DesiredReplicas = state.DesiredReplicas
	}
	if plan.UpdatedAt.IsUnknown() {
		plan.UpdatedAt = state.UpdatedAt
	}
}

// snapshotLiveComputed copies pure computed fields so Update can restore them
// after a refresh (apply result must match UseStateForUnknown plan).
func snapshotLiveComputed(m Model) liveComputedSnapshot {
	return liveComputedSnapshot{
		Hardware:        m.Hardware,
		CreatedAt:       m.CreatedAt,
		TrafficMode:     m.TrafficMode,
		StatusState:     m.StatusState,
		StatusMessage:   m.StatusMessage,
		ReadyReplicas:   m.ReadyReplicas,
		DesiredReplicas: m.DesiredReplicas,
		UpdatedAt:       m.UpdatedAt,
	}
}

func (s liveComputedSnapshot) restore(m *Model) {
	m.Hardware = s.Hardware
	m.CreatedAt = s.CreatedAt
	m.TrafficMode = s.TrafficMode
	m.StatusState = s.StatusState
	m.StatusMessage = s.StatusMessage
	m.ReadyReplicas = s.ReadyReplicas
	m.DesiredReplicas = s.DesiredReplicas
	m.UpdatedAt = s.UpdatedAt
}

type liveComputedSnapshot struct {
	Hardware        types.String
	CreatedAt       types.String
	TrafficMode     types.String
	StatusState     types.String
	StatusMessage   types.String
	ReadyReplicas   types.Int64
	DesiredReplicas types.Int64
	UpdatedAt       types.String
}

func replaceForcingAttrsChanged(plan, state Model) bool {
	if modelAttrKnownDiff(plan.Model, state.Model) {
		return true
	}
	if stringAttrKnownDiff(plan.Config, state.Config) {
		return true
	}
	return placementChanged(plan.Placement, state.Placement)
}

func stringAttrKnownDiff(plan, state types.String) bool {
	if plan.IsUnknown() || state.IsUnknown() {
		return false
	}
	// Null vs empty: treat as equal for replace detection.
	pv, ps := "", ""
	if !plan.IsNull() {
		pv = plan.ValueString()
	}
	if !state.IsNull() {
		ps = state.ValueString()
	}
	return pv != ps
}

// modelAttrKnownDiff is like stringAttrKnownDiff but treats bare model vs
// .../revisions/rv_* as the same pin (no swap).
func modelAttrKnownDiff(plan, state types.String) bool {
	if plan.IsUnknown() || state.IsUnknown() {
		return false
	}
	pv, ps := "", ""
	if !plan.IsNull() {
		pv = plan.ValueString()
	}
	if !state.IsNull() {
		ps = state.ValueString()
	}
	if pv == ps {
		return false
	}
	return !providerutil.ModelSemanticallyEqual(pv, ps)
}

func placementChanged(plan, state *PlacementModel) bool {
	if plan == nil && state == nil {
		return false
	}
	// Config omitted placement (not managed). Prior state may hold an
	// Import/API-seeded value — leave remote placement alone (no swap).
	if plan == nil {
		return false
	}
	// Adding placement when state has none forces a swap (new scheduling).
	if state == nil {
		return true
	}
	if !plan.Profile.Equal(state.Profile) {
		// Unknown on either side → not a known change yet.
		if plan.Profile.IsUnknown() || state.Profile.IsUnknown() {
			return false
		}
		return true
	}
	if plan.Inline.IsUnknown() || state.Inline.IsUnknown() {
		return false
	}
	return !plan.Inline.Equal(state.Inline)
}
