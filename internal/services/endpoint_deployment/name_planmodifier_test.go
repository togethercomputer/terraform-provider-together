package endpoint_deployment

import (
	"context"
	"testing"

	"github.com/hashicorp/terraform-plugin-framework-timeouts/resource/timeouts"
	"github.com/hashicorp/terraform-plugin-framework/attr"
	"github.com/hashicorp/terraform-plugin-framework/path"
	"github.com/hashicorp/terraform-plugin-framework/resource"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/planmodifier"
	"github.com/hashicorp/terraform-plugin-framework/tfsdk"
	"github.com/hashicorp/terraform-plugin-framework/types"
)

func TestManagedNamePlanModifier_ConfiguredName(t *testing.T) {
	t.Parallel()
	mod := managedDeploymentName()
	sch := ResourceSchema(context.Background())

	cases := []struct {
		name      string
		config    string
		state     types.String
		plan      types.String
		wantError bool
		wantPlan  string
	}{
		{
			name:     "create_keeps_prefer_configured",
			config:   "primary",
			state:    types.StringNull(),
			plan:     types.StringUnknown(),
			wantPlan: "primary",
		},
		{
			name:     "refresh_prefer_configured",
			config:   "primary",
			state:    types.StringValue("proj/ep/primary"),
			plan:     types.StringValue("primary"),
			wantPlan: "primary",
		},
		{
			name:     "managed_suffix_state_matches_base",
			config:   "primary",
			state:    types.StringValue("primary-a1b2c3d4e5"),
			plan:     types.StringValue("primary"),
			wantPlan: "primary",
		},
		{
			name:      "rename_errors",
			config:    "new-name",
			state:     types.StringValue("old-name"),
			plan:      types.StringValue("new-name"),
			wantError: true,
		},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			cfg := testConfigWithName(t, sch, tc.config)
			req := planmodifier.StringRequest{
				Config:      cfg,
				ConfigValue: types.StringValue(tc.config),
				StateValue:  tc.state,
				PlanValue:   tc.plan,
				Path:        path.Root("name"),
			}
			resp := &planmodifier.StringResponse{PlanValue: tc.plan}
			mod.PlanModifyString(context.Background(), req, resp)
			if resp.Diagnostics.HasError() != tc.wantError {
				t.Fatalf("HasError=%v want %v; diags=%v", resp.Diagnostics.HasError(), tc.wantError, resp.Diagnostics)
			}
			if tc.wantError {
				return
			}
			if resp.PlanValue.IsUnknown() || resp.PlanValue.IsNull() || resp.PlanValue.ValueString() != tc.wantPlan {
				t.Fatalf("PlanValue=%v want %q (must not be Unknown)", resp.PlanValue, tc.wantPlan)
			}
		})
	}
}

func TestManagedNamePlanModifier_OmittedName(t *testing.T) {
	t.Parallel()
	mod := managedDeploymentName()
	sch := ResourceSchema(context.Background())

	t.Run("create_unknown", func(t *testing.T) {
		t.Parallel()
		cfg := testConfigWithName(t, sch, "")
		req := planmodifier.StringRequest{
			Config:      cfg,
			ConfigValue: types.StringNull(),
			StateValue:  types.StringNull(),
			PlanValue:   types.StringUnknown(),
			Path:        path.Root("name"),
		}
		resp := &planmodifier.StringResponse{PlanValue: types.StringUnknown()}
		mod.PlanModifyString(context.Background(), req, resp)
		if resp.Diagnostics.HasError() {
			t.Fatalf("unexpected diags: %v", resp.Diagnostics)
		}
		if !resp.PlanValue.IsUnknown() {
			t.Fatalf("create with omitted name must plan Unknown name, got %v", resp.PlanValue)
		}
	})

	t.Run("stable_keeps_managed", func(t *testing.T) {
		t.Parallel()
		cfg := testConfigWithName(t, sch, "")
		state := types.StringValue("td-a1b2c3d4e5")
		req := planmodifier.StringRequest{
			Config:      cfg,
			ConfigValue: types.StringNull(),
			StateValue:  state,
			PlanValue:   types.StringUnknown(),
			Path:        path.Root("name"),
		}
		resp := &planmodifier.StringResponse{PlanValue: types.StringUnknown()}
		mod.PlanModifyString(context.Background(), req, resp)
		if resp.Diagnostics.HasError() {
			t.Fatalf("unexpected diags: %v", resp.Diagnostics)
		}
		if !resp.PlanValue.Equal(state) {
			t.Fatalf("stable omitted name must keep state name, got %v", resp.PlanValue)
		}
	})

	t.Run("imported_verbatim_stable", func(t *testing.T) {
		t.Parallel()
		cfg := testConfigWithName(t, sch, "")
		state := types.StringValue("legacy-imported")
		req := planmodifier.StringRequest{
			Config:      cfg,
			ConfigValue: types.StringNull(),
			StateValue:  state,
			PlanValue:   types.StringUnknown(),
			Path:        path.Root("name"),
		}
		resp := &planmodifier.StringResponse{PlanValue: types.StringUnknown()}
		mod.PlanModifyString(context.Background(), req, resp)
		if resp.Diagnostics.HasError() {
			t.Fatalf("unexpected diags: %v", resp.Diagnostics)
		}
		if !resp.PlanValue.Equal(state) {
			t.Fatalf("omitted name with imported state must keep state, got %v", resp.PlanValue)
		}
	})
}

func TestModifyPlan_NamedModelChangeKeepsPreferConfigured(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	r := &Resource{}
	sch := ResourceSchema(ctx)

	stateModel := testNamingModel("primary", "projects/p/models/old")
	stateModel.ID = types.StringValue("dep_1")
	stateModel.Hardware = types.StringValue("hw")
	stateModel.CreatedAt = types.StringValue("2026-01-01T00:00:00Z")
	planModel := stateModel
	planModel.Model = types.StringValue("projects/p/models/new")

	cfg := testFullConfig(t, sch, "primary", "projects/p/models/new")
	planVal := testTFPlan(t, sch, planModel)
	priorState := testTFState(t, sch, stateModel)

	req := resource.ModifyPlanRequest{
		Config: cfg,
		Plan:   planVal,
		State:  priorState,
	}
	resp := &resource.ModifyPlanResponse{
		Plan: planVal,
	}
	r.ModifyPlan(ctx, req, resp)
	if resp.Diagnostics.HasError() {
		t.Fatalf("named model change must swap, not plan-error: %v", resp.Diagnostics)
	}
	var out Model
	if diags := resp.Plan.Get(ctx, &out); diags.HasError() {
		t.Fatalf("plan get: %v", diags)
	}
	if out.Name.IsUnknown() || out.Name.IsNull() || out.Name.ValueString() != "primary" {
		t.Fatalf("named swap must PreferConfigured plan name=primary, got %v", out.Name)
	}
	if !out.ID.IsUnknown() {
		t.Fatalf("named swap must mark id Unknown, got %v", out.ID)
	}
	if out.Hardware.IsUnknown() || out.CreatedAt.IsUnknown() {
		t.Fatalf("named swap must keep hardware/created_at known, got hardware=%v created_at=%v",
			out.Hardware, out.CreatedAt)
	}
}

func TestModifyPlan_OmittedNameModelChangeMarksUnknown(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	r := &Resource{}
	sch := ResourceSchema(ctx)

	stateModel := testNamingModel("", "projects/p/models/old")
	stateModel.ID = types.StringValue("dep_1")
	stateModel.Name = types.StringValue("td-a1b2c3d4e5")
	stateModel.Hardware = types.StringValue("hw")
	stateModel.CreatedAt = types.StringValue("2026-01-01T00:00:00Z")
	planModel := stateModel
	planModel.Model = types.StringValue("projects/p/models/new")

	cfg := testFullConfig(t, sch, "", "projects/p/models/new")
	planVal := testTFPlan(t, sch, planModel)
	priorState := testTFState(t, sch, stateModel)

	req := resource.ModifyPlanRequest{
		Config: cfg,
		Plan:   planVal,
		State:  priorState,
	}
	resp := &resource.ModifyPlanResponse{
		Plan: planVal,
	}
	r.ModifyPlan(ctx, req, resp)
	if resp.Diagnostics.HasError() {
		t.Fatalf("omitted-name swap path must not error: %v", resp.Diagnostics)
	}
	var out Model
	if diags := resp.Plan.Get(ctx, &out); diags.HasError() {
		t.Fatalf("plan get: %v", diags)
	}
	if !out.Name.IsUnknown() || !out.ID.IsUnknown() {
		t.Fatalf("swap plan must mark name/id Unknown, got name=%v id=%v", out.Name, out.ID)
	}
	if out.Hardware.IsUnknown() || out.CreatedAt.IsUnknown() {
		t.Fatalf("swap plan must keep hardware/created_at known from state, got hardware=%v created_at=%v",
			out.Hardware, out.CreatedAt)
	}
	if !out.Hardware.Equal(stateModel.Hardware) || !out.CreatedAt.Equal(stateModel.CreatedAt) {
		t.Fatalf("hardware/created_at must match prior state through swap plan")
	}
}

func TestReplaceForcingAttrsChanged_Model(t *testing.T) {
	t.Parallel()
	state := Model{Model: types.StringValue("projects/p/models/a")}
	plan := Model{Model: types.StringValue("projects/p/models/b")}
	if !replaceForcingAttrsChanged(plan, state) {
		t.Fatal("different models must force swap/reject path")
	}
	plan.Model = types.StringValue("projects/p/models/a/revisions/rv_1")
	state.Model = types.StringValue("projects/p/models/a")
	if replaceForcingAttrsChanged(plan, state) {
		t.Fatal("bare vs revision-qualified must not force swap")
	}
}

func TestPlacementChanged_importSeedNoSwap(t *testing.T) {
	t.Parallel()
	// After Import Read seeds placement, matching config must not swap.
	state := &PlacementModel{
		Profile: types.StringValue("pp_api"),
		Inline:  types.ObjectNull(placementInlineAttrTypes()),
	}
	plan := &PlacementModel{
		Profile: types.StringValue("pp_api"),
		Inline:  types.ObjectNull(placementInlineAttrTypes()),
	}
	if placementChanged(plan, state) {
		t.Fatal("matching seeded placement must not swap")
	}
	if !placementChanged(plan, nil) {
		t.Fatal("plan set + state nil must swap")
	}
	if placementChanged(nil, state) {
		t.Fatal("omit plan vs seeded state must not swap (not managed)")
	}
	if !replaceForcingAttrsChanged(Model{Placement: plan}, Model{Placement: nil}) {
		t.Fatal("config placement vs null state must force swap path")
	}
	if replaceForcingAttrsChanged(Model{Placement: plan}, Model{Placement: state}) {
		t.Fatal("matching placement must not force swap")
	}
}

func TestAllocateManagedName_ConfiguredBase(t *testing.T) {
	t.Parallel()
	data := &Model{}
	suffix, err := allocateManagedName("primary", "", "", data)
	if err != nil {
		t.Fatal(err)
	}
	want := "primary-" + suffix
	if data.Name.ValueString() != want {
		t.Fatalf("API name=%q want %q", data.Name.ValueString(), want)
	}
}

func TestAllocateManagedName_ImportExactThenSwap(t *testing.T) {
	t.Parallel()
	data := &Model{}
	suffix, err := allocateManagedName("", "legacy-imported", "", data)
	if err != nil {
		t.Fatal(err)
	}
	want := "legacy-imported-" + suffix
	if data.Name.ValueString() != want {
		t.Fatalf("imported exact swap API name=%q want %q", data.Name.ValueString(), want)
	}
}

func TestAllocateManagedName_NoStackedSuffixes(t *testing.T) {
	t.Parallel()

	// Name removed from config: state holds final managed API name + private suffix.
	// Each swap must peel the prior suffix, not append onto it.
	first := &Model{}
	s1, err := allocateManagedName("", "primary-deadbeef01", "deadbeef01", first)
	if err != nil {
		t.Fatal(err)
	}
	want1 := "primary-" + s1
	if first.Name.ValueString() != want1 {
		t.Fatalf("first unnamed swap API name=%q want %q (stacked?)", first.Name.ValueString(), want1)
	}

	second := &Model{}
	s2, err := allocateManagedName("", first.Name.ValueString(), s1, second)
	if err != nil {
		t.Fatal(err)
	}
	want2 := "primary-" + s2
	if second.Name.ValueString() != want2 {
		t.Fatalf("second unnamed swap API name=%q want %q (stacked suffixes)", second.Name.ValueString(), want2)
	}

	// Already-stacked state heals by peeling only the stored trailing suffix.
	healed := &Model{}
	s3, err := allocateManagedName("", "primary-aaa11bbb22-ccc33ddd44", "ccc33ddd44", healed)
	if err != nil {
		t.Fatal(err)
	}
	want3 := "primary-aaa11bbb22-" + s3
	if healed.Name.ValueString() != want3 {
		t.Fatalf("heal stacked name=%q want %q", healed.Name.ValueString(), want3)
	}

	// td-<suffix> omitted path stays td-<newsuffix>, not td-old-new.
	td := &Model{}
	s4, err := allocateManagedName("", "td-aaaaaaaaaa", "aaaaaaaaaa", td)
	if err != nil {
		t.Fatal(err)
	}
	want4 := "td-" + s4
	if td.Name.ValueString() != want4 {
		t.Fatalf("td swap API name=%q want %q", td.Name.ValueString(), want4)
	}

	// PreferConfigured when name IS set: always config base, ignore stacked state.
	named := &Model{}
	s5, err := allocateManagedName("primary", "primary-deadbeef01-ffffffff01", "ffffffff01", named)
	if err != nil {
		t.Fatal(err)
	}
	want5 := "primary-" + s5
	if named.Name.ValueString() != want5 {
		t.Fatalf("PreferConfigured allocate=%q want %q", named.Name.ValueString(), want5)
	}
}

func TestConfigBaseFromState_StripsManagedSuffix(t *testing.T) {
	t.Parallel()
	cases := []struct {
		name                   string
		cfg, state, stateSuf   string
		want                   string
	}{
		{"prefer_configured", "primary", "primary-deadbeef01", "deadbeef01", "primary"},
		{"omit_peels_suffix", "", "primary-deadbeef01", "deadbeef01", "primary"},
		{"omit_peels_qualified", "", "proj/ep/primary-deadbeef01", "deadbeef01", "primary"},
		{"omit_td", "", "td-deadbeef01", "deadbeef01", ""},
		{"omit_import_verbatim", "", "legacy-imported", "", "legacy-imported"},
		{"omit_no_suffix_keeps_bare", "", "primary", "deadbeef01", "primary"},
		{"create_empty", "", "", "", ""},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			if got := configBaseFromState(tc.cfg, tc.state, tc.stateSuf); got != tc.want {
				t.Fatalf("configBaseFromState(%q,%q,%q)=%q want %q",
					tc.cfg, tc.state, tc.stateSuf, got, tc.want)
			}
		})
	}
}

func TestPreferDeploymentConfiguredName(t *testing.T) {
	t.Parallel()
	cases := []struct {
		cfg, api, want string
	}{
		{"primary", "primary", "primary"},
		{"primary", "proj/ep/primary", "primary"},
		{"primary", "primary-a1b2c3d4e5", "primary"},
		{"primary", "proj/ep/primary-a1b2c3d4e5", "primary"},
		{"", "td-a1b2c3d4e5", "td-a1b2c3d4e5"},
		{"primary", "other-a1b2c3d4e5", "other-a1b2c3d4e5"},
	}
	for _, tc := range cases {
		if got := preferDeploymentConfiguredName(tc.cfg, tc.api); got != tc.want {
			t.Errorf("preferDeploymentConfiguredName(%q,%q)=%q want %q", tc.cfg, tc.api, got, tc.want)
		}
	}
}

func testConfigWithName(t *testing.T, sch schema.Schema, name string) tfsdk.Config {
	t.Helper()
	return testFullConfig(t, sch, name, "projects/p/models/m")
}

func testNamingModel(name, model string) Model {
	m := Model{
		EndpointID:    types.StringValue("ep_1"),
		TrafficWeight: types.Float64Value(1),
		WaitForReady:  types.BoolValue(false),
		Model:         types.StringValue(model),
		Config:        types.StringValue("projects/p/configs/c"),
		Timeouts: timeouts.Value{
			Object: types.ObjectNull(map[string]attr.Type{
				"create": types.StringType,
				"delete": types.StringType,
			}),
		},
		Autoscaling: &AutoscalingModel{
			MinReplicas:    types.Int64Value(1),
			MaxReplicas:    types.Int64Value(1),
			ScalingMetrics: types.ListNull(scalingMetricObjectType()),
			ScaleUp:        types.ObjectNull(scalingRulesAttrTypes()),
			ScaleDown:      types.ObjectNull(scalingRulesAttrTypes()),
		},
	}
	if name != "" {
		m.Name = types.StringValue(name)
	} else {
		m.Name = types.StringNull()
	}
	return m
}

func testFullConfig(t *testing.T, sch schema.Schema, name, model string) tfsdk.Config {
	t.Helper()
	st := testTFState(t, sch, testNamingModel(name, model))
	return tfsdk.Config{Schema: sch, Raw: st.Raw}
}

func testTFState(t *testing.T, sch schema.Schema, m Model) tfsdk.State {
	t.Helper()
	st := tfsdk.State{Schema: sch}
	diags := st.Set(context.Background(), &m)
	if diags.HasError() {
		t.Fatalf("state.Set: %v", diags)
	}
	return st
}

func testTFPlan(t *testing.T, sch schema.Schema, m Model) tfsdk.Plan {
	t.Helper()
	p := tfsdk.Plan{Schema: sch}
	diags := p.Set(context.Background(), &m)
	if diags.HasError() {
		t.Fatalf("plan.Set: %v", diags)
	}
	return p
}
