package endpoint_deployment

import (
	"testing"
	"time"

	"github.com/hashicorp/terraform-plugin-framework/types"
	"github.com/togethercomputer/together-go"
)

func TestFlattenDeployment_clearsLiveUnknown(t *testing.T) {
	t.Parallel()

	data := &Model{
		Name:            types.StringValue("primary"),
		TrafficMode:     types.StringUnknown(),
		StatusState:     types.StringUnknown(),
		StatusMessage:   types.StringUnknown(),
		ReadyReplicas:   types.Int64Unknown(),
		DesiredReplicas: types.Int64Unknown(),
		UpdatedAt:       types.StringUnknown(),
		CreatedAt:       types.StringUnknown(),
	}
	dep := &together.EndpointDeployment{
		ID:          "dep_1",
		EndpointID:  "ep_1",
		ProjectID:   "proj",
		Name:        "primary",
		Model:       "projects/p/models/m",
		Config:      "projects/p/configs/c",
		Hardware:    "hw",
		TrafficMode: together.EndpointDeploymentTrafficModeTrafficModeLive,
		Status: together.DeploymentStatus{
			State:         together.DeploymentStatusStateDeploymentStateReady,
			Message:       "ok",
			ReadyReplicas: 1,
		},
		DesiredReplicas: 1,
		CreatedAt:       time.Date(2026, 1, 1, 0, 0, 0, 0, time.UTC),
		UpdatedAt:       time.Time{}, // zero — must still clear Unknown
	}

	_ = flattenDeployment(dep, data)

	for _, pair := range []struct {
		name string
		unk  bool
	}{
		{"traffic_mode", data.TrafficMode.IsUnknown()},
		{"status_state", data.StatusState.IsUnknown()},
		{"status_message", data.StatusMessage.IsUnknown()},
		{"ready_replicas", data.ReadyReplicas.IsUnknown()},
		{"desired_replicas", data.DesiredReplicas.IsUnknown()},
		{"updated_at", data.UpdatedAt.IsUnknown()},
		{"created_at", data.CreatedAt.IsUnknown()},
	} {
		if pair.unk {
			t.Fatalf("%s still Unknown after flatten", pair.name)
		}
	}
	if !data.UpdatedAt.IsNull() {
		t.Fatalf("zero UpdatedAt should flatten to null, got %v", data.UpdatedAt)
	}
	if data.StatusState.ValueString() != string(together.DeploymentStatusStateDeploymentStateReady) {
		t.Fatalf("status_state=%q", data.StatusState.ValueString())
	}
}

func TestFlattenDeployment_prefersConfiguredManagedName(t *testing.T) {
	t.Parallel()

	data := &Model{
		Name: types.StringValue("primary"),
	}
	dep := &together.EndpointDeployment{
		ID:         "dep_1",
		EndpointID: "ep_1",
		ProjectID:  "proj",
		Name:       "proj/ep/primary-a1b2c3d4e5",
		Model:      "projects/p/models/m",
		Config:     "projects/p/configs/c",
		Status: together.DeploymentStatus{
			State: together.DeploymentStatusStateDeploymentStateReady,
		},
	}
	_ = flattenDeployment(dep, data)
	if data.Name.ValueString() != "primary" {
		t.Fatalf("PreferConfigured managed name: got %q want primary", data.Name.ValueString())
	}
}

func TestFlattenDeployment_prefersConfiguredModel(t *testing.T) {
	t.Parallel()

	const configured = "projects/p/models/m"
	data := &Model{
		Name:  types.StringValue("primary"),
		Model: types.StringValue(configured),
	}
	dep := &together.EndpointDeployment{
		ID:         "dep_1",
		EndpointID: "ep_1",
		ProjectID:  "proj",
		Name:       "proj/ep/primary",
		Model:      configured + "/revisions/rv_abc",
		Config:     "projects/p/configs/c",
		Status: together.DeploymentStatus{
			State: together.DeploymentStatusStateDeploymentStateReady,
		},
	}

	_ = flattenDeployment(dep, data)
	if data.Model.ValueString() != configured {
		t.Fatalf("model=%q, want configured form %q", data.Model.ValueString(), configured)
	}
}

func TestFlattenDeployment_readSurfacesConsoleDrift(t *testing.T) {
	t.Parallel()

	data := &Model{
		Name:                            types.StringValue("primary"),
		MaxConcurrentRequestsPerReplica: types.StringValue("127"),
		InactiveTimeout:                 types.Int64Value(60),
		Config:                          types.StringValue("projects/p/configs/c"),
		Autoscaling: &AutoscalingModel{
			MinReplicas:     types.Int64Value(1),
			MaxReplicas:     types.Int64Value(2),
			ScaleDownWindow: types.StringValue("5m"),
			ScalingMetrics:  types.ListNull(scalingMetricObjectType()),
			ScaleUp:         types.ObjectNull(scalingRulesAttrTypes()),
			ScaleDown:       types.ObjectNull(scalingRulesAttrTypes()),
		},
		Placement: &PlacementModel{
			Profile: types.StringValue("pp_configured"),
			Inline:  types.ObjectNull(placementInlineAttrTypes()),
		},
	}
	dep := &together.EndpointDeployment{
		ID:                              "dep_1",
		EndpointID:                      "ep_1",
		ProjectID:                       "proj",
		Name:                            "primary-a1b2c3d4e5",
		Model:                           "projects/p/models/m",
		Config:                          "projects/p/configs/other",
		InactiveTimeout:                 120,
		MaxConcurrentRequestsPerReplica: "63",
		Autoscaling: together.EndpointDeploymentAutoscaling{
			DeploymentAutoscaling: together.DeploymentAutoscaling{
				MinReplicas:     3,
				MaxReplicas:     9,
				ScaleDownWindow: "10m",
			},
		},
		Placement: together.EndpointDeploymentPlacementUnion{Profile: "pp_api"},
		Status: together.DeploymentStatus{
			State: together.DeploymentStatusStateDeploymentStateReady,
		},
	}

	_ = flattenDeployment(dep, data)
	if data.MaxConcurrentRequestsPerReplica.ValueString() != "63" {
		t.Fatalf("Read max_concurrent=%q want API 63 (console drift)", data.MaxConcurrentRequestsPerReplica.ValueString())
	}
	if data.InactiveTimeout.ValueInt64() != 120 {
		t.Fatalf("Read inactive_timeout=%d want API 120", data.InactiveTimeout.ValueInt64())
	}
	if data.Config.ValueString() != "projects/p/configs/other" {
		t.Fatalf("Read config=%q want API other (drift)", data.Config.ValueString())
	}
	if data.Autoscaling.MinReplicas.ValueInt64() != 3 || data.Autoscaling.MaxReplicas.ValueInt64() != 9 {
		t.Fatalf("Read autoscaling want API 3–9, got min=%v max=%v", data.Autoscaling.MinReplicas, data.Autoscaling.MaxReplicas)
	}
	if data.Autoscaling.ScaleDownWindow.ValueString() != "10m" {
		t.Fatalf("Read scale_down_window=%q want API 10m", data.Autoscaling.ScaleDownWindow.ValueString())
	}
	if data.Placement == nil || data.Placement.Profile.ValueString() != "pp_api" {
		t.Fatalf("Read placement want API pp_api, got %#v", data.Placement)
	}
}

func TestFlattenDeployment_pinPlanKeepsRewriteProneAttrs(t *testing.T) {
	t.Parallel()

	data := &Model{
		Name:                            types.StringValue("primary"),
		MaxConcurrentRequestsPerReplica: types.StringValue("127"),
		InactiveTimeout:                 types.Int64Value(60),
		Config:                          types.StringValue("projects/p/configs/c"),
		Autoscaling: &AutoscalingModel{
			MinReplicas:     types.Int64Value(1),
			MaxReplicas:     types.Int64Value(2),
			ScaleDownWindow: types.StringValue("5m"),
			ScalingMetrics:  types.ListNull(scalingMetricObjectType()),
			ScaleUp:         types.ObjectNull(scalingRulesAttrTypes()),
			ScaleDown:       types.ObjectNull(scalingRulesAttrTypes()),
		},
	}
	dep := &together.EndpointDeployment{
		ID:                              "dep_1",
		EndpointID:                      "ep_1",
		ProjectID:                       "proj",
		Name:                            "primary-a1b2c3d4e5",
		Model:                           "projects/p/models/m",
		Config:                          "projects/p/configs/other",
		InactiveTimeout:                 120,
		MaxConcurrentRequestsPerReplica: "63",
		Autoscaling: together.EndpointDeploymentAutoscaling{
			DeploymentAutoscaling: together.DeploymentAutoscaling{
				MinReplicas:     3,
				MaxReplicas:     9,
				ScaleDownWindow: "10m",
			},
		},
		Status: together.DeploymentStatus{
			State: together.DeploymentStatusStateDeploymentStateReady,
		},
	}

	_ = flattenDeploymentPinPlan(dep, data)
	if data.MaxConcurrentRequestsPerReplica.ValueString() != "127" {
		t.Fatalf("pin max_concurrent=%q want plan 127 (API had 63)", data.MaxConcurrentRequestsPerReplica.ValueString())
	}
	if data.InactiveTimeout.ValueInt64() != 60 {
		t.Fatalf("pin inactive_timeout=%d want plan 60", data.InactiveTimeout.ValueInt64())
	}
	// Config did not round-trip → pin keeps prior.
	if data.Config.ValueString() != "projects/p/configs/c" {
		t.Fatalf("pin config=%q want prior (API did not round-trip)", data.Config.ValueString())
	}
	if data.Autoscaling.MinReplicas.ValueInt64() != 1 || data.Autoscaling.MaxReplicas.ValueInt64() != 2 {
		t.Fatalf("pin autoscaling lost: min=%v max=%v", data.Autoscaling.MinReplicas, data.Autoscaling.MaxReplicas)
	}
	if data.Autoscaling.ScaleDownWindow.ValueString() != "5m" {
		t.Fatalf("pin scale_down_window=%q want plan 5m", data.Autoscaling.ScaleDownWindow.ValueString())
	}
}

func TestFlattenDeployment_readKeepsEquivalentDurationForm(t *testing.T) {
	t.Parallel()

	data := &Model{
		Name: types.StringValue("primary"),
		Autoscaling: &AutoscalingModel{
			MinReplicas:     types.Int64Value(1),
			MaxReplicas:     types.Int64Value(2),
			ScaleDownWindow: types.StringValue("5m"),
			ScalingMetrics:  types.ListNull(scalingMetricObjectType()),
			ScaleUp:         types.ObjectNull(scalingRulesAttrTypes()),
			ScaleDown:       types.ObjectNull(scalingRulesAttrTypes()),
		},
	}
	dep := &together.EndpointDeployment{
		ID:         "dep_1",
		EndpointID: "ep_1",
		ProjectID:  "proj",
		Name:       "primary",
		Autoscaling: together.EndpointDeploymentAutoscaling{
			DeploymentAutoscaling: together.DeploymentAutoscaling{
				MinReplicas:     1,
				MaxReplicas:     2,
				ScaleDownWindow: "300s", // equivalent to 5m
			},
		},
		Status: together.DeploymentStatus{
			State: together.DeploymentStatusStateDeploymentStateReady,
		},
	}
	_ = flattenDeployment(dep, data)
	if data.Autoscaling.ScaleDownWindow.ValueString() != "5m" {
		t.Fatalf("equivalent duration should keep prior form, got %q", data.Autoscaling.ScaleDownWindow.ValueString())
	}
}

func TestFlattenDeployment_fillsMaxConcurrentFromAPIWhenUnset(t *testing.T) {
	t.Parallel()

	data := &Model{
		Name:                            types.StringValue("primary"),
		MaxConcurrentRequestsPerReplica: types.StringNull(),
	}
	dep := &together.EndpointDeployment{
		ID:                              "dep_1",
		EndpointID:                      "ep_1",
		ProjectID:                       "proj",
		Name:                            "primary",
		MaxConcurrentRequestsPerReplica: "63",
		Status: together.DeploymentStatus{
			State: together.DeploymentStatusStateDeploymentStateReady,
		},
	}
	_ = flattenDeployment(dep, data)
	if data.MaxConcurrentRequestsPerReplica.ValueString() != "63" {
		t.Fatalf("unset max_concurrent should take API, got %v", data.MaxConcurrentRequestsPerReplica)
	}
}

func TestFlattenDeployment_seedsPlacementFromAPIWhenUnset(t *testing.T) {
	t.Parallel()

	// Import/Read: placement null in state — seed from API so a matching
	// placement block does not swap on first apply.
	data := &Model{
		Name:      types.StringValue("primary"),
		Placement: nil,
	}
	dep := &together.EndpointDeployment{
		ID:         "dep_1",
		EndpointID: "ep_1",
		ProjectID:  "proj",
		Name:       "primary",
		Placement:  together.EndpointDeploymentPlacementUnion{Profile: "pp_api"},
		Status: together.DeploymentStatus{
			State: together.DeploymentStatusStateDeploymentStateReady,
		},
	}
	_ = flattenDeployment(dep, data)
	if data.Placement == nil || data.Placement.Profile.ValueString() != "pp_api" {
		t.Fatalf("unset placement must seed from API, got %#v", data.Placement)
	}
	if !data.Placement.Inline.IsNull() {
		t.Fatalf("profile placement must null inline, got %#v", data.Placement.Inline)
	}
}

func TestFlattenDeployment_readTakesAPIPlacementDrift(t *testing.T) {
	t.Parallel()

	data := &Model{
		Name: types.StringValue("primary"),
		Placement: &PlacementModel{
			Profile: types.StringValue("pp_configured"),
			Inline:  types.ObjectNull(placementInlineAttrTypes()),
		},
	}
	dep := &together.EndpointDeployment{
		ID:         "dep_1",
		EndpointID: "ep_1",
		ProjectID:  "proj",
		Name:       "primary",
		Placement:  together.EndpointDeploymentPlacementUnion{Profile: "pp_api"},
		Status: together.DeploymentStatus{
			State: together.DeploymentStatusStateDeploymentStateReady,
		},
	}
	_ = flattenDeployment(dep, data)
	if data.Placement == nil || data.Placement.Profile.ValueString() != "pp_api" {
		t.Fatalf("Read placement want API pp_api, got %#v", data.Placement)
	}
}

func TestFlattenDeployment_pinPlanKeepsPlacement(t *testing.T) {
	t.Parallel()

	data := &Model{
		Name: types.StringValue("primary"),
		Placement: &PlacementModel{
			Profile: types.StringValue("pp_configured"),
			Inline:  types.ObjectNull(placementInlineAttrTypes()),
		},
	}
	dep := &together.EndpointDeployment{
		ID:         "dep_1",
		EndpointID: "ep_1",
		ProjectID:  "proj",
		Name:       "primary",
		Placement:  together.EndpointDeploymentPlacementUnion{Profile: "pp_api"},
		Status: together.DeploymentStatus{
			State: together.DeploymentStatusStateDeploymentStateReady,
		},
	}
	_ = flattenDeploymentPinPlan(dep, data)
	if data.Placement == nil || data.Placement.Profile.ValueString() != "pp_configured" {
		t.Fatalf("pin placement overwritten: %#v", data.Placement)
	}
}
