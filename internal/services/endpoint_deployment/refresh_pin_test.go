package endpoint_deployment

import (
	"context"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"sync/atomic"
	"testing"
	"time"

	"github.com/hashicorp/terraform-plugin-framework/attr"
	"github.com/hashicorp/terraform-plugin-framework/types"
	"github.com/togethercomputer/together-go"
	"github.com/togethercomputer/together-go/option"
)

// Create/Update refreshDeploymentState and swap waitUntilReady pin plan values
// for rewrite-prone attrs so apply matches plan (no inconsistent-result).
// Read takes API so console drift is visible.

func TestFlattenRefresh_pinPlanSurvivesSecondAPIRead(t *testing.T) {
	t.Parallel()

	data := knownConfigModel(t)
	first := divergentDeployment("63", "from-api-1", "hw-1", 4)
	second := divergentDeployment("1", "from-api-2", "hw-2", 8)
	second.InactiveTimeout = 240
	second.Config = "projects/p/configs/third"
	second.Model = "projects/p/models/m/revisions/rv_later"
	second.Autoscaling.MinReplicas = 4
	second.Placement.Profile = "pp_third"

	_ = flattenDeploymentPinPlan(first, data)
	assertKnownConfigPinned(t, data)
	if data.StatusMessage.ValueString() != "from-api-1" || data.Hardware.ValueString() != "hw-1" || data.ReadyReplicas.ValueInt64() != 4 {
		t.Fatalf("live computed must take the first API read, got status=%q hw=%q ready=%d",
			data.StatusMessage.ValueString(), data.Hardware.ValueString(), data.ReadyReplicas.ValueInt64())
	}

	_ = flattenDeploymentPinPlan(second, data)
	assertKnownConfigPinned(t, data)
	if data.StatusMessage.ValueString() != "from-api-2" || data.Hardware.ValueString() != "hw-2" || data.ReadyReplicas.ValueInt64() != 8 {
		t.Fatalf("second API read must refresh live computed, got status=%q hw=%q ready=%d",
			data.StatusMessage.ValueString(), data.Hardware.ValueString(), data.ReadyReplicas.ValueInt64())
	}
	if data.TrafficWeight.ValueFloat64() != 2 {
		t.Fatalf("traffic_weight=%v after pin flatten, want planned 2", data.TrafficWeight)
	}
}

func TestFlattenRefresh_readSurfacesZeroConfigDrift(t *testing.T) {
	t.Parallel()

	regions, diags := types.ListValue(types.StringType, []attr.Value{types.StringValue("us-central-1")})
	if diags.HasError() {
		t.Fatalf("regions: %v", diags)
	}
	inline := mustObject(t, placementInlineAttrTypes(), map[string]attr.Value{
		"regions":    regions,
		"constraint": types.StringValue("ENFORCEMENT_REQUIRED"),
		"hipaa":      types.BoolValue(true),
	})
	data := &Model{
		Name:                            types.StringValue("primary"),
		Model:                           types.StringValue("projects/p/models/m"),
		Config:                          types.StringValue("projects/p/configs/c"),
		InactiveTimeout:                 types.Int64Value(0),
		MaxConcurrentRequestsPerReplica: types.StringValue("0"),
		TrafficWeight:                   types.Float64Value(0),
		Placement: &PlacementModel{
			Profile: types.StringNull(),
			Inline:  inline,
		},
		Autoscaling: &AutoscalingModel{
			MinReplicas:     types.Int64Value(0),
			MaxReplicas:     types.Int64Value(0),
			ScaleDownWindow: types.StringValue("0s"),
			ScalingMetrics:  types.ListNull(scalingMetricObjectType()),
			ScaleUp:         types.ObjectNull(scalingRulesAttrTypes()),
			ScaleDown:       types.ObjectNull(scalingRulesAttrTypes()),
		},
	}
	dep := divergentDeployment("63", "api", "hw", 1)
	dep.InactiveTimeout = 90
	dep.Autoscaling.MinReplicas = 2
	dep.Autoscaling.MaxReplicas = 3
	dep.Autoscaling.ScaleDownWindow = "5m"
	dep.Placement = together.EndpointDeploymentPlacementUnion{
		Inline: together.DeploymentPlacementConfig{
			Regions:    []string{"eu-west-1"},
			Constraint: "ENFORCEMENT_PREFERRED",
		},
	}

	_ = flattenDeployment(dep, data)
	if data.InactiveTimeout.ValueInt64() != 90 {
		t.Fatalf("Read inactive_timeout=%d want API 90", data.InactiveTimeout.ValueInt64())
	}
	if data.MaxConcurrentRequestsPerReplica.ValueString() != "63" {
		t.Fatalf("Read max_concurrent=%q want API 63", data.MaxConcurrentRequestsPerReplica.ValueString())
	}
	if data.Autoscaling.MinReplicas.ValueInt64() != 2 || data.Autoscaling.MaxReplicas.ValueInt64() != 3 {
		t.Fatalf("Read autoscaling want API 2–3, got min=%v max=%v", data.Autoscaling.MinReplicas, data.Autoscaling.MaxReplicas)
	}
	if data.Autoscaling.ScaleDownWindow.ValueString() != "5m" {
		t.Fatalf("Read scale_down_window=%q want API 5m", data.Autoscaling.ScaleDownWindow.ValueString())
	}
	if data.Placement == nil || data.Placement.Inline.IsNull() {
		t.Fatalf("Read placement want API inline, got %#v", data.Placement)
	}
	// Traffic is owned by Read after flatten — API-first.
	setTrafficWeightState(data, 5)
	if data.TrafficWeight.ValueFloat64() != 5 {
		t.Fatalf("Read traffic want API 5, got %v", data.TrafficWeight)
	}
}

func TestRefreshDeploymentState_apiJSONCannotOverwriteKnownConfig(t *testing.T) {
	t.Parallel()

	var gets atomic.Int32
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodGet {
			t.Errorf("refresh must be GET, got %s %s", r.Method, r.URL.Path)
			http.Error(w, "method", http.StatusMethodNotAllowed)
			return
		}
		w.Header().Set("Content-Type", "application/json")
		n := gets.Add(1)
		switch {
		case r.URL.Path == "/v2/projects/proj/endpoints/ep_1/deployments/dep_1":
			_, _ = io.WriteString(w, deploymentJSON(n))
		case r.URL.Path == "/v2/projects/proj/endpoints/ep_1":
			_, _ = io.WriteString(w, endpointJSON)
		default:
			t.Errorf("unexpected path %s", r.URL.Path)
			http.NotFound(w, r)
		}
	}))
	t.Cleanup(srv.Close)

	client := together.NewClient(
		option.WithBaseURL(srv.URL),
		option.WithAPIKey("test"),
	)
	r := &Resource{client: &client}

	t.Run("create and update refresh", func(t *testing.T) {
		data := knownConfigModel(t)
		if _, err := r.refreshDeploymentState(context.Background(), data, 2); err != nil {
			t.Fatalf("first refresh: %v", err)
		}
		assertKnownConfigPinned(t, data)
		if data.Hardware.ValueString() != "hw-1" || data.StatusMessage.ValueString() != "from-api-1" {
			t.Fatalf("first refresh live computed: hw=%q status=%q", data.Hardware.ValueString(), data.StatusMessage.ValueString())
		}
		if _, err := r.refreshDeploymentState(context.Background(), data, 2); err != nil {
			t.Fatalf("second refresh: %v", err)
		}
		assertKnownConfigPinned(t, data)
		if data.Hardware.ValueString() != "hw-2" || data.ReadyReplicas.ValueInt64() != 8 {
			t.Fatalf("second refresh live computed: hw=%q ready=%d", data.Hardware.ValueString(), data.ReadyReplicas.ValueInt64())
		}
	})

	t.Run("swap wait", func(t *testing.T) {
		data := knownConfigModel(t)
		ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
		defer cancel()
		if _, err := r.waitUntilReady(ctx, data, 2); err != nil {
			t.Fatalf("waitUntilReady: %v", err)
		}
		assertKnownConfigPinned(t, data)
	})

	t.Run("read surfaces API drift", func(t *testing.T) {
		data := knownConfigModel(t)
		dep, err := r.getDeployment(context.Background(), *data)
		if err != nil {
			t.Fatalf("get deployment: %v", err)
		}
		_ = flattenDeployment(dep, data)
		weight, err := r.readTrafficWeight(context.Background(), *data)
		if err != nil {
			t.Fatalf("read traffic: %v", err)
		}
		if weight == 2 {
			t.Fatalf("fixture must return a different API weight than planned 2, got %v", weight)
		}
		setTrafficWeightState(data, weight)
		if data.MaxConcurrentRequestsPerReplica.ValueString() != "63" {
			t.Fatalf("Read max_concurrent=%q want API 63", data.MaxConcurrentRequestsPerReplica.ValueString())
		}
		if data.InactiveTimeout.ValueInt64() != 120 {
			t.Fatalf("Read inactive_timeout=%d want API 120", data.InactiveTimeout.ValueInt64())
		}
		if data.Config.ValueString() != "projects/p/configs/other" {
			t.Fatalf("Read config=%q want API other", data.Config.ValueString())
		}
		if data.TrafficWeight.ValueFloat64() != weight {
			t.Fatalf("Read traffic_weight=%v want API %v", data.TrafficWeight, weight)
		}
		// Semantic: bare model kept over revision-qualified API.
		if data.Model.ValueString() != "projects/p/models/m" {
			t.Fatalf("model=%q want semantic PreferConfigured bare form", data.Model.ValueString())
		}
		if data.Name.ValueString() != "primary" {
			t.Fatalf("name=%q want PreferConfigured base", data.Name.ValueString())
		}
	})
}

func TestRefreshDeploymentState_unsetMaxConcurrentTakesAPI(t *testing.T) {
	t.Parallel()

	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		if r.URL.Path != "/v2/projects/proj/endpoints/ep_1/deployments/dep_1" {
			http.NotFound(w, r)
			return
		}
		_, _ = io.WriteString(w, deploymentJSON(1))
	}))
	t.Cleanup(srv.Close)

	client := together.NewClient(
		option.WithBaseURL(srv.URL),
		option.WithAPIKey("test"),
	)
	r := &Resource{client: &client}
	data := &Model{
		ID:                              types.StringValue("dep_1"),
		EndpointID:                      types.StringValue("ep_1"),
		ProjectID:                       types.StringValue("proj"),
		Name:                            types.StringValue("primary"),
		MaxConcurrentRequestsPerReplica: types.StringNull(),
		InactiveTimeout:                 types.Int64Unknown(),
		TrafficWeight:                   types.Float64Value(2),
	}
	if _, err := r.refreshDeploymentState(context.Background(), data, 2); err != nil {
		t.Fatalf("refresh: %v", err)
	}
	if data.MaxConcurrentRequestsPerReplica.ValueString() != "63" {
		t.Fatalf("unset max_concurrent=%v want API 63", data.MaxConcurrentRequestsPerReplica)
	}
	if data.InactiveTimeout.ValueInt64() != 120 {
		t.Fatalf("unknown inactive_timeout=%v want API 120", data.InactiveTimeout)
	}
	if data.TrafficWeight.ValueFloat64() != 2 {
		t.Fatalf("planned traffic_weight=%v want 2", data.TrafficWeight)
	}
}

func TestFlattenDeployment_configRoundTripTakesAPIOnPin(t *testing.T) {
	t.Parallel()

	data := &Model{
		Name:   types.StringValue("primary"),
		Config: types.StringValue("projects/p/configs/c"),
	}
	dep := &together.EndpointDeployment{
		ID:         "dep_1",
		EndpointID: "ep_1",
		ProjectID:  "proj",
		Name:       "primary",
		Config:     "projects/p/configs/c", // round-trip
		Status: together.DeploymentStatus{
			State: together.DeploymentStatusStateDeploymentStateReady,
		},
	}
	_ = flattenDeploymentPinPlan(dep, data)
	if data.Config.ValueString() != "projects/p/configs/c" {
		t.Fatalf("round-trip config=%q", data.Config.ValueString())
	}
}

func knownConfigModel(t *testing.T) *Model {
	t.Helper()
	metric := mustObject(t, scalingMetricAttrTypes(), map[string]attr.Value{
		"name":       types.StringValue("inflight_requests"),
		"type":       types.StringValue("METRIC_TARGET_TYPE_VALUE"),
		"target":     types.Float64Value(127),
		"percentile": types.StringNull(),
	})
	metrics, diags := types.ListValue(scalingMetricObjectType(), []attr.Value{metric})
	if diags.HasError() {
		t.Fatalf("metrics: %v", diags)
	}
	scaleUp := mustObject(t, scalingRulesAttrTypes(), map[string]attr.Value{
		"select_policy": types.StringValue("SCALING_POLICY_SELECT_MAX"),
		"policies":      types.ListNull(scalingPolicyObjectType()),
	})
	return &Model{
		ID:                              types.StringValue("dep_1"),
		EndpointID:                      types.StringValue("ep_1"),
		ProjectID:                       types.StringValue("proj"),
		Name:                            types.StringValue("primary"),
		Model:                           types.StringValue("projects/p/models/m"),
		Config:                          types.StringValue("projects/p/configs/c"),
		InactiveTimeout:                 types.Int64Value(60),
		MaxConcurrentRequestsPerReplica: types.StringValue("127"),
		TrafficWeight:                   types.Float64Value(2),
		Hardware:                        types.StringValue("plan-hw"),
		StatusMessage:                   types.StringValue("plan-status"),
		ReadyReplicas:                   types.Int64Value(1),
		Placement: &PlacementModel{
			Profile: types.StringValue("pp_configured"),
			Inline:  types.ObjectNull(placementInlineAttrTypes()),
		},
		Autoscaling: &AutoscalingModel{
			MinReplicas:     types.Int64Value(1),
			MaxReplicas:     types.Int64Value(2),
			ScaleDownWindow: types.StringValue("5m"),
			ScalingMetrics:  metrics,
			ScaleUp:         scaleUp,
			ScaleDown:       types.ObjectNull(scalingRulesAttrTypes()),
		},
	}
}

func assertKnownConfigPinned(t *testing.T, data *Model) {
	t.Helper()
	if data.MaxConcurrentRequestsPerReplica.ValueString() != "127" {
		t.Fatalf("max_concurrent=%q want pin 127 (API had 63)", data.MaxConcurrentRequestsPerReplica.ValueString())
	}
	if data.InactiveTimeout.ValueInt64() != 60 {
		t.Fatalf("inactive_timeout=%d want 60", data.InactiveTimeout.ValueInt64())
	}
	if data.Config.ValueString() != "projects/p/configs/c" {
		t.Fatalf("config=%q want pin (API did not round-trip)", data.Config.ValueString())
	}
	if data.Model.ValueString() != "projects/p/models/m" {
		t.Fatalf("model=%q want configured form without API revision", data.Model.ValueString())
	}
	if data.Name.ValueString() != "primary" {
		t.Fatalf("name=%q", data.Name.ValueString())
	}
	if data.TrafficWeight.ValueFloat64() != 2 {
		t.Fatalf("traffic_weight=%v want 2", data.TrafficWeight)
	}
	if data.Autoscaling == nil ||
		data.Autoscaling.MinReplicas.ValueInt64() != 1 ||
		data.Autoscaling.MaxReplicas.ValueInt64() != 2 ||
		data.Autoscaling.ScaleDownWindow.ValueString() != "5m" {
		t.Fatalf("autoscaling pin lost: %#v", data.Autoscaling)
	}
	if data.Autoscaling.ScalingMetrics.IsNull() || data.Autoscaling.ScalingMetrics.IsUnknown() || len(data.Autoscaling.ScalingMetrics.Elements()) != 1 {
		t.Fatalf("scaling_metrics pin lost: %#v", data.Autoscaling.ScalingMetrics)
	}
	metric, ok := data.Autoscaling.ScalingMetrics.Elements()[0].(types.Object)
	if !ok {
		t.Fatalf("scaling metric type %T", data.Autoscaling.ScalingMetrics.Elements()[0])
	}
	target, ok := metric.Attributes()["target"].(types.Float64)
	if !ok || target.ValueFloat64() != 127 {
		t.Fatalf("scaling metric target=%v want 127", metric.Attributes()["target"])
	}
	if !data.Autoscaling.ScaleUp.Equal(mustObject(t, scalingRulesAttrTypes(), map[string]attr.Value{
		"select_policy": types.StringValue("SCALING_POLICY_SELECT_MAX"),
		"policies":      types.ListNull(scalingPolicyObjectType()),
	})) {
		t.Fatalf("scale_up pin lost: %#v", data.Autoscaling.ScaleUp)
	}
	if data.Placement == nil || data.Placement.Profile.ValueString() != "pp_configured" || !data.Placement.Inline.IsNull() {
		t.Fatalf("placement pin lost: %#v", data.Placement)
	}
}

func divergentDeployment(maxConcurrent, status, hardware string, ready int64) *together.EndpointDeployment {
	return &together.EndpointDeployment{
		ID:                              "dep_1",
		EndpointID:                      "ep_1",
		ProjectID:                       "proj",
		Name:                            "proj/ep/primary-a1b2c3d4e5",
		Model:                           "projects/p/models/m/revisions/rv_api",
		Config:                          "projects/p/configs/other",
		Hardware:                        hardware,
		InactiveTimeout:                 120,
		MaxConcurrentRequestsPerReplica: maxConcurrent,
		EstimatedEffectiveTrafficShare:  0.25,
		DesiredReplicas:                 ready,
		TrafficMode:                     together.EndpointDeploymentTrafficModeTrafficModeLive,
		Autoscaling: together.EndpointDeploymentAutoscaling{
			DeploymentAutoscaling: together.DeploymentAutoscaling{
				MinReplicas:     9,
				MaxReplicas:     9,
				ScaleDownWindow: "10m",
				ScaleUpWindow:   "1m",
				ScalingMetrics: []together.ScalingMetric{{
					Name:   "gpu_utilization",
					Type:   "METRIC_TARGET_TYPE_UTILIZATION",
					Target: 63,
				}},
				ScaleUp: together.ScalingRules{
					SelectPolicy: "SCALING_POLICY_SELECT_MIN",
					Policies: []together.ScalingPolicy{{
						PeriodSeconds: 30,
						Type:          "SCALING_POLICY_TYPE_PODS",
						Value:         8,
					}},
				},
			},
		},
		Placement: together.EndpointDeploymentPlacementUnion{Profile: "pp_api"},
		Status: together.DeploymentStatus{
			State:         together.DeploymentStatusStateDeploymentStateReady,
			Message:       status,
			ReadyReplicas: ready,
		},
	}
}

func deploymentJSON(n int32) string {
	hw, msg, ready := "hw-1", "from-api-1", 4
	if n > 1 {
		hw, msg, ready = "hw-2", "from-api-2", 8
	}
	return fmt.Sprintf(`{
		"id": "dep_1",
		"endpointId": "ep_1",
		"projectId": "proj",
		"name": "proj/ep/primary-a1b2c3d4e5",
		"model": "projects/p/models/m/revisions/rv_api",
		"config": "projects/p/configs/other",
		"hardware": %q,
		"etag": "etag-%d",
		"inactiveTimeout": 120,
		"maxConcurrentRequestsPerReplica": "63",
		"estimatedEffectiveTrafficShare": 0.25,
		"desiredReplicas": %d,
		"trafficMode": "TRAFFIC_MODE_LIVE",
		"createdAt": "2026-01-01T00:00:00Z",
		"updatedAt": "2026-01-02T00:00:00Z",
		"autoscaling": {
			"minReplicas": 9,
			"maxReplicas": 9,
			"scaleDownWindow": "10m",
			"scaleUpWindow": "1m",
			"scalingMetrics": [{"name": "gpu_utilization", "type": "METRIC_TARGET_TYPE_UTILIZATION", "target": 63}],
			"scaleUp": {"selectPolicy": "SCALING_POLICY_SELECT_MIN", "policies": [{"periodSeconds": 30, "type": "SCALING_POLICY_TYPE_PODS", "value": 8}]}
		},
		"placement": {"profile": "pp_api"},
		"status": {"state": "DEPLOYMENT_STATE_READY", "message": %q, "readyReplicas": %d}
	}`, hw, n, ready, msg, ready)
}

const endpointJSON = `{
	"id": "ep_1",
	"projectId": "proj",
	"name": "proj/ep",
	"etag": "ep-etag",
	"endpointType": "ENDPOINT_TYPE_DEDICATED",
	"visibility": "VISIBILITY_PRIVATE",
	"createdAt": "2026-01-01T00:00:00Z",
	"updatedAt": "2026-01-02T00:00:00Z",
	"deployments": [],
	"trafficSplit": [{"deploymentId": "dep_1", "weight": 1}]
}`

func mustObject(t *testing.T, attrTypes map[string]attr.Type, attrs map[string]attr.Value) types.Object {
	t.Helper()
	obj, diags := types.ObjectValue(attrTypes, attrs)
	if diags.HasError() {
		t.Fatalf("object: %v", diags)
	}
	return obj
}
