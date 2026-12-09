package endpoint_deployment

import (
	"context"
	"testing"

	"github.com/hashicorp/terraform-plugin-framework-timeouts/resource/timeouts"
	"github.com/hashicorp/terraform-plugin-framework/attr"
	"github.com/hashicorp/terraform-plugin-framework/resource"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema"
	"github.com/hashicorp/terraform-plugin-framework/types"
)

func TestStableComputedAttrs_HaveUseStateForUnknown(t *testing.T) {
	t.Parallel()
	s := ResourceSchema(context.Background())

	for _, name := range []string{
		"hardware", "created_at", "traffic_mode", "status_state", "status_message", "updated_at",
	} {
		attr, ok := s.Attributes[name].(schema.StringAttribute)
		if !ok {
			t.Fatalf("%s: want StringAttribute", name)
		}
		if !attr.Computed || attr.Optional || attr.Required {
			t.Fatalf("%s: want Computed-only", name)
		}
		if len(attr.PlanModifiers) == 0 {
			t.Fatalf("%s: missing UseStateForUnknown plan modifier", name)
		}
	}
	for _, name := range []string{"ready_replicas", "desired_replicas"} {
		attr, ok := s.Attributes[name].(schema.Int64Attribute)
		if !ok {
			t.Fatalf("%s: want Int64Attribute", name)
		}
		if !attr.Computed || attr.Optional || attr.Required {
			t.Fatalf("%s: want Computed-only", name)
		}
		if len(attr.PlanModifiers) == 0 {
			t.Fatalf("%s: missing UseStateForUnknown plan modifier", name)
		}
	}
}

func TestAutoscalingChanged_equal(t *testing.T) {
	t.Parallel()
	a := &AutoscalingModel{
		MinReplicas:       types.Int64Value(1),
		MaxReplicas:       types.Int64Value(2),
		ScaleUpWindow:     types.StringValue("0s"),
		ScaleDownWindow:   types.StringValue("5m"),
		ScaleToZeroWindow: types.StringNull(),
		ScalingMetrics:    types.ListNull(scalingMetricObjectType()),
		ScaleUp:           types.ObjectNull(scalingRulesAttrTypes()),
		ScaleDown:         types.ObjectNull(scalingRulesAttrTypes()),
	}
	b := &AutoscalingModel{
		MinReplicas:       types.Int64Value(1),
		MaxReplicas:       types.Int64Value(2),
		ScaleUpWindow:     types.StringValue("0s"),
		ScaleDownWindow:   types.StringValue("5m"),
		ScaleToZeroWindow: types.StringNull(),
		ScalingMetrics:    types.ListNull(scalingMetricObjectType()),
		ScaleUp:           types.ObjectNull(scalingRulesAttrTypes()),
		ScaleDown:         types.ObjectNull(scalingRulesAttrTypes()),
	}
	if autoscalingChanged(a, b) {
		t.Fatal("equal autoscaling must not report changed")
	}
	b.MinReplicas = types.Int64Value(2)
	if !autoscalingChanged(a, b) {
		t.Fatal("min_replicas change must report changed")
	}
}

func TestInplaceConfigChanged_autoscalingVisible(t *testing.T) {
	t.Parallel()
	state := Model{
		Autoscaling: &AutoscalingModel{
			MinReplicas:       types.Int64Value(1),
			MaxReplicas:       types.Int64Value(2),
			ScaleUpWindow:     types.StringValue("0s"),
			ScaleDownWindow:   types.StringValue("5m"),
			ScaleToZeroWindow: types.StringNull(),
			ScalingMetrics:    types.ListNull(scalingMetricObjectType()),
			ScaleUp:           types.ObjectNull(scalingRulesAttrTypes()),
			ScaleDown:         types.ObjectNull(scalingRulesAttrTypes()),
		},
		TrafficWeight: types.Float64Value(1),
	}
	plan := state
	plan.Autoscaling = &AutoscalingModel{
		MinReplicas:       types.Int64Value(2),
		MaxReplicas:       types.Int64Value(4),
		ScaleUpWindow:     types.StringValue("0s"),
		ScaleDownWindow:   types.StringValue("5m"),
		ScaleToZeroWindow: types.StringNull(),
		ScalingMetrics:    types.ListNull(scalingMetricObjectType()),
		ScaleUp:           types.ObjectNull(scalingRulesAttrTypes()),
		ScaleDown:         types.ObjectNull(scalingRulesAttrTypes()),
	}
	if !inplaceConfigChanged(plan, state) {
		t.Fatal("min/max replica config change must stay plan-visible")
	}
}

func TestInplaceConfigChanged_liveComputedOnly(t *testing.T) {
	t.Parallel()
	state := basePlanStateModel()
	plan := state
	// Server-only drift in plan values must not count as config change.
	plan.StatusState = types.StringValue("DEPLOYMENT_STATE_SCALING")
	plan.StatusMessage = types.StringValue("scaling")
	plan.ReadyReplicas = types.Int64Value(0)
	plan.DesiredReplicas = types.Int64Value(3)
	plan.UpdatedAt = types.StringValue("2026-06-01T00:00:00Z")
	plan.TrafficMode = types.StringValue("TRAFFIC_MODE_SHADOW")
	if inplaceConfigChanged(plan, state) {
		t.Fatal("live computed drift must not trigger inplace mutation")
	}
	if replaceForcingAttrsChanged(plan, state) {
		t.Fatal("live computed drift must not trigger swap")
	}
}

func TestPreserveComputedFromState(t *testing.T) {
	t.Parallel()
	state := &Model{
		ID:              types.StringValue("dep_1"),
		Hardware:        types.StringValue("hw"),
		TrafficMode:     types.StringValue("LIVE"),
		StatusState:     types.StringValue("RUNNING"),
		StatusMessage:   types.StringValue("ok"),
		ReadyReplicas:   types.Int64Value(1),
		DesiredReplicas: types.Int64Value(1),
		CreatedAt:       types.StringValue("2026-01-01T00:00:00Z"),
		UpdatedAt:       types.StringValue("2026-01-02T00:00:00Z"),
	}
	plan := &Model{
		ID:              types.StringUnknown(),
		Hardware:        types.StringUnknown(),
		TrafficMode:     types.StringUnknown(),
		StatusState:     types.StringUnknown(),
		StatusMessage:   types.StringUnknown(),
		ReadyReplicas:   types.Int64Unknown(),
		DesiredReplicas: types.Int64Unknown(),
		CreatedAt:       types.StringUnknown(),
		UpdatedAt:       types.StringUnknown(),
	}
	preserveComputedFromState(plan, state)
	if !plan.Hardware.Equal(state.Hardware) || !plan.CreatedAt.Equal(state.CreatedAt) {
		t.Fatalf("stable computed attrs must copy from state, got hardware=%v created_at=%v", plan.Hardware, plan.CreatedAt)
	}
	// Live fields are not copied by preserveComputedFromState (mutation path keeps Unknown).
	if !plan.StatusState.IsUnknown() || !plan.DesiredReplicas.IsUnknown() {
		t.Fatalf("preserveComputedFromState must leave live Unknown, got status=%v desired=%v", plan.StatusState, plan.DesiredReplicas)
	}
	preserveLiveComputedFromState(plan, state)
	if !plan.StatusState.Equal(state.StatusState) || !plan.DesiredReplicas.Equal(state.DesiredReplicas) ||
		!plan.UpdatedAt.Equal(state.UpdatedAt) || !plan.TrafficMode.Equal(state.TrafficMode) {
		t.Fatalf("preserveLiveComputedFromState must copy live attrs from state")
	}
}

func TestModifyPlan_ConfigUnchangedKeepsLiveComputed(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	r := &Resource{}
	sch := ResourceSchema(ctx)

	stateModel := basePlanStateModel()
	// Simulate plan arriving with live attrs Unknown (pre-UseStateForUnknown noise).
	planModel := stateModel
	planModel.StatusState = types.StringUnknown()
	planModel.StatusMessage = types.StringUnknown()
	planModel.ReadyReplicas = types.Int64Unknown()
	planModel.DesiredReplicas = types.Int64Unknown()
	planModel.UpdatedAt = types.StringUnknown()
	planModel.TrafficMode = types.StringUnknown()

	cfg := testFullConfig(t, sch, "primary", stateModel.Model.ValueString())
	planVal := testTFPlan(t, sch, planModel)
	priorState := testTFState(t, sch, stateModel)

	req := resource.ModifyPlanRequest{
		Config: cfg,
		Plan:   planVal,
		State:  priorState,
	}
	resp := &resource.ModifyPlanResponse{Plan: planVal}
	r.ModifyPlan(ctx, req, resp)
	if resp.Diagnostics.HasError() {
		t.Fatalf("no-op ModifyPlan must not error: %v", resp.Diagnostics)
	}
	var out Model
	if diags := resp.Plan.Get(ctx, &out); diags.HasError() {
		t.Fatalf("plan get: %v", diags)
	}
	if out.StatusState.IsUnknown() || out.DesiredReplicas.IsUnknown() ||
		out.ReadyReplicas.IsUnknown() || out.UpdatedAt.IsUnknown() ||
		out.TrafficMode.IsUnknown() || out.StatusMessage.IsUnknown() {
		t.Fatalf("config-unchanged plan must keep live computed known from state, got status=%v desired=%v",
			out.StatusState, out.DesiredReplicas)
	}
	if !out.StatusState.Equal(stateModel.StatusState) || !out.DesiredReplicas.Equal(stateModel.DesiredReplicas) {
		t.Fatalf("live computed must match prior state")
	}
}

func TestModifyPlan_TrafficChangeKeepsLiveComputed(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	r := &Resource{}
	sch := ResourceSchema(ctx)

	stateModel := basePlanStateModel()
	planModel := stateModel
	planModel.TrafficWeight = types.Float64Value(0.5)
	// Even if Framework leaves live attrs Unknown on a mutating plan, pin them.
	markPureComputedUnknown(&planModel)

	cfg := testFullConfig(t, sch, "primary", stateModel.Model.ValueString())
	planVal := testTFPlan(t, sch, planModel)
	priorState := testTFState(t, sch, stateModel)

	req := resource.ModifyPlanRequest{
		Config: cfg,
		Plan:   planVal,
		State:  priorState,
	}
	resp := &resource.ModifyPlanResponse{Plan: planVal}
	r.ModifyPlan(ctx, req, resp)
	if resp.Diagnostics.HasError() {
		t.Fatalf("traffic change ModifyPlan must not error: %v", resp.Diagnostics)
	}
	var out Model
	if diags := resp.Plan.Get(ctx, &out); diags.HasError() {
		t.Fatalf("plan get: %v", diags)
	}
	assertPureComputedEqual(t, stateModel, out)
	if out.ID.IsUnknown() || out.Name.IsUnknown() {
		t.Fatalf("in-place traffic update must keep id/name known")
	}
}

func TestModifyPlan_AutoscalingChangeKeepsLiveComputed(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	r := &Resource{}
	sch := ResourceSchema(ctx)

	stateModel := basePlanStateModel()
	planModel := stateModel
	planModel.Autoscaling = &AutoscalingModel{
		MinReplicas:       types.Int64Value(2),
		MaxReplicas:       types.Int64Value(4),
		ScaleUpWindow:     types.StringValue("0s"),
		ScaleDownWindow:   types.StringValue("5m"),
		ScaleToZeroWindow: types.StringNull(),
		ScalingMetrics:    types.ListNull(scalingMetricObjectType()),
		ScaleUp:           types.ObjectNull(scalingRulesAttrTypes()),
		ScaleDown:         types.ObjectNull(scalingRulesAttrTypes()),
	}
	markPureComputedUnknown(&planModel)

	cfg := testFullConfig(t, sch, "primary", stateModel.Model.ValueString())
	planVal := testTFPlan(t, sch, planModel)
	priorState := testTFState(t, sch, stateModel)

	req := resource.ModifyPlanRequest{
		Config: cfg,
		Plan:   planVal,
		State:  priorState,
	}
	resp := &resource.ModifyPlanResponse{Plan: planVal}
	r.ModifyPlan(ctx, req, resp)
	if resp.Diagnostics.HasError() {
		t.Fatalf("autoscaling ModifyPlan must not error: %v", resp.Diagnostics)
	}
	var out Model
	if diags := resp.Plan.Get(ctx, &out); diags.HasError() {
		t.Fatalf("plan get: %v", diags)
	}
	assertPureComputedEqual(t, stateModel, out)
	if out.Autoscaling == nil || out.Autoscaling.MinReplicas.ValueInt64() != 2 {
		t.Fatalf("autoscaling config diff must remain plan-visible, got %+v", out.Autoscaling)
	}
}

func TestSnapshotLiveComputed_restore(t *testing.T) {
	t.Parallel()
	orig := basePlanStateModel()
	snap := snapshotLiveComputed(orig)
	mutated := orig
	mutated.StatusState = types.StringValue("DEPLOYMENT_STATE_SCALING")
	mutated.DesiredReplicas = types.Int64Value(9)
	mutated.UpdatedAt = types.StringValue("2099-01-01T00:00:00Z")
	mutated.Hardware = types.StringValue("other-hw")
	mutated.CreatedAt = types.StringValue("2099-01-01T00:00:00Z")
	snap.restore(&mutated)
	if !mutated.StatusState.Equal(orig.StatusState) ||
		!mutated.DesiredReplicas.Equal(orig.DesiredReplicas) ||
		!mutated.UpdatedAt.Equal(orig.UpdatedAt) ||
		!mutated.Hardware.Equal(orig.Hardware) ||
		!mutated.CreatedAt.Equal(orig.CreatedAt) {
		t.Fatalf("restore must reinstate planned pure computed")
	}
}

func TestModifyPlan_SwapKeepsHardwareCreatedAt(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	r := &Resource{}
	sch := ResourceSchema(ctx)

	stateModel := basePlanStateModel()
	stateModel.Name = types.StringValue("td-a1b2c3d4e5")
	planModel := stateModel
	planModel.Model = types.StringValue("projects/p/models/new")
	markPureComputedUnknown(&planModel)

	cfg := testFullConfig(t, sch, "", "projects/p/models/new")
	planVal := testTFPlan(t, sch, planModel)
	priorState := testTFState(t, sch, stateModel)

	req := resource.ModifyPlanRequest{
		Config: cfg,
		Plan:   planVal,
		State:  priorState,
	}
	resp := &resource.ModifyPlanResponse{Plan: planVal}
	r.ModifyPlan(ctx, req, resp)
	if resp.Diagnostics.HasError() {
		t.Fatalf("swap ModifyPlan must not error: %v", resp.Diagnostics)
	}
	var out Model
	if diags := resp.Plan.Get(ctx, &out); diags.HasError() {
		t.Fatalf("plan get: %v", diags)
	}
	assertPureComputedEqual(t, stateModel, out)
	if !out.ID.IsUnknown() {
		t.Fatalf("model swap may mark id Unknown, got %v", out.ID)
	}
	if out.Model.ValueString() != "projects/p/models/new" {
		t.Fatalf("model config diff must stay plan-visible, got %v", out.Model)
	}
}

func markPureComputedUnknown(plan *Model) {
	plan.CreatedAt = types.StringUnknown()
	plan.Hardware = types.StringUnknown()
	plan.DesiredReplicas = types.Int64Unknown()
	plan.ReadyReplicas = types.Int64Unknown()
	plan.StatusMessage = types.StringUnknown()
	plan.StatusState = types.StringUnknown()
	plan.TrafficMode = types.StringUnknown()
	plan.UpdatedAt = types.StringUnknown()
}

func assertPureComputedEqual(t *testing.T, state, plan Model) {
	t.Helper()
	checks := []struct {
		name string
		ok   bool
	}{
		{"created_at", plan.CreatedAt.Equal(state.CreatedAt) && !plan.CreatedAt.IsUnknown()},
		{"hardware", plan.Hardware.Equal(state.Hardware) && !plan.Hardware.IsUnknown()},
		{"desired_replicas", plan.DesiredReplicas.Equal(state.DesiredReplicas) && !plan.DesiredReplicas.IsUnknown()},
		{"ready_replicas", plan.ReadyReplicas.Equal(state.ReadyReplicas) && !plan.ReadyReplicas.IsUnknown()},
		{"status_message", plan.StatusMessage.Equal(state.StatusMessage) && !plan.StatusMessage.IsUnknown()},
		{"status_state", plan.StatusState.Equal(state.StatusState) && !plan.StatusState.IsUnknown()},
		{"traffic_mode", plan.TrafficMode.Equal(state.TrafficMode) && !plan.TrafficMode.IsUnknown()},
		{"updated_at", plan.UpdatedAt.Equal(state.UpdatedAt) && !plan.UpdatedAt.IsUnknown()},
	}
	var leaks []string
	for _, c := range checks {
		if !c.ok {
			leaks = append(leaks, c.name)
		}
	}
	if len(leaks) > 0 {
		t.Fatalf("pure computed leaked: %v\nplan created_at=%v hardware=%v desired=%v ready=%v status_message=%v status_state=%v traffic_mode=%v updated_at=%v",
			leaks, plan.CreatedAt, plan.Hardware, plan.DesiredReplicas, plan.ReadyReplicas,
			plan.StatusMessage, plan.StatusState, plan.TrafficMode, plan.UpdatedAt)
	}
}

func basePlanStateModel() Model {
	return Model{
		ID:              types.StringValue("dep_1"),
		EndpointID:      types.StringValue("ep_1"),
		Name:            types.StringValue("primary"),
		Model:           types.StringValue("projects/p/models/m"),
		Config:          types.StringValue("projects/p/configs/c"),
		Hardware:        types.StringValue("hw"),
		TrafficWeight:   types.Float64Value(1),
		WaitForReady:    types.BoolValue(false),
		TrafficMode:     types.StringValue("TRAFFIC_MODE_LIVE"),
		StatusState:     types.StringValue("DEPLOYMENT_STATE_READY"),
		StatusMessage:   types.StringValue("ok"),
		ReadyReplicas:   types.Int64Value(1),
		DesiredReplicas: types.Int64Value(1),
		CreatedAt:       types.StringValue("2026-01-01T00:00:00Z"),
		UpdatedAt:       types.StringValue("2026-01-02T00:00:00Z"),
		Timeouts: timeouts.Value{
			Object: types.ObjectNull(map[string]attr.Type{
				"create": types.StringType,
				"delete": types.StringType,
			}),
		},
		Autoscaling: &AutoscalingModel{
			MinReplicas:       types.Int64Value(1),
			MaxReplicas:       types.Int64Value(1),
			ScaleUpWindow:     types.StringValue("0s"),
			ScaleDownWindow:   types.StringValue("5m"),
			ScaleToZeroWindow: types.StringNull(),
			ScalingMetrics:    types.ListNull(scalingMetricObjectType()),
			ScaleUp:           types.ObjectNull(scalingRulesAttrTypes()),
			ScaleDown:         types.ObjectNull(scalingRulesAttrTypes()),
		},
	}
}
