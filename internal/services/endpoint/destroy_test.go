package endpoint

import (
	"context"
	"errors"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync/atomic"
	"testing"

	"github.com/hashicorp/terraform-plugin-framework/types"
	"github.com/togethercomputer/together-go"
	"github.com/togethercomputer/together-go/option"
)

func TestDeploymentOKForEndpointDelete(t *testing.T) {
	t.Parallel()
	cases := []struct {
		name  string
		state together.DeploymentStatusState
		want  bool
	}{
		{"stopped", together.DeploymentStatusStateDeploymentStateStopped, true},
		{"failed", together.DeploymentStatusStateDeploymentStateFailed, true},
		{"ready", together.DeploymentStatusStateDeploymentStateReady, false},
		{"stopping", together.DeploymentStatusStateDeploymentStateStopping, false},
		{"scaling", together.DeploymentStatusStateDeploymentStateScaling, false},
		{"degraded", together.DeploymentStatusStateDeploymentStateDegraded, false},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			dep := &together.EndpointDeployment{
				Status: together.DeploymentStatus{State: tc.state},
			}
			if got := deploymentOKForEndpointDelete(dep); got != tc.want {
				t.Fatalf("state=%s got=%v want=%v", tc.state, got, tc.want)
			}
		})
	}
	if !deploymentOKForEndpointDelete(nil) {
		t.Fatal("nil should be ok")
	}
}

func TestDeploymentNotStoppedError(t *testing.T) {
	t.Parallel()
	if !deploymentNotStoppedError(errors.New(`409: deployment must be stopped or failed before deletion (current state: ready)`)) {
		t.Fatal("expected match")
	}
	if deploymentNotStoppedError(errors.New("500 internal")) {
		t.Fatal("expected no match")
	}
}

func TestDeploymentAlreadyDraining(t *testing.T) {
	t.Parallel()
	cases := []struct {
		name string
		dep  *together.EndpointDeployment
		want bool
	}{
		{"nil", nil, false},
		{
			"ready with capacity",
			&together.EndpointDeployment{
				Status: together.DeploymentStatus{State: together.DeploymentStatusStateDeploymentStateReady},
				Autoscaling: together.EndpointDeploymentAutoscaling{
					DeploymentAutoscaling: together.DeploymentAutoscaling{MinReplicas: 1, MaxReplicas: 2},
				},
			},
			false,
		},
		{
			"scaled to zero",
			&together.EndpointDeployment{
				Status: together.DeploymentStatus{State: together.DeploymentStatusStateDeploymentStateReady},
				Autoscaling: together.EndpointDeploymentAutoscaling{
					DeploymentAutoscaling: together.DeploymentAutoscaling{MinReplicas: 0, MaxReplicas: 0},
				},
			},
			true,
		},
		{
			"stopping",
			&together.EndpointDeployment{
				Status: together.DeploymentStatus{State: together.DeploymentStatusStateDeploymentStateStopping},
				Autoscaling: together.EndpointDeploymentAutoscaling{
					DeploymentAutoscaling: together.DeploymentAutoscaling{MinReplicas: 1, MaxReplicas: 1},
				},
			},
			true,
		},
		{
			"provisioning",
			&together.EndpointDeployment{
				Status: together.DeploymentStatus{State: together.DeploymentStatusStateDeploymentStateProvisioning},
				Autoscaling: together.EndpointDeploymentAutoscaling{
					DeploymentAutoscaling: together.DeploymentAutoscaling{MinReplicas: 1, MaxReplicas: 1},
				},
			},
			false,
		},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			if got := deploymentAlreadyDraining(tc.dep); got != tc.want {
				t.Fatalf("got %v want %v", got, tc.want)
			}
		})
	}
}

func TestFormatForeignDeployment(t *testing.T) {
	t.Parallel()
	got := formatForeignDeployment(&together.EndpointDeployment{
		ID:     "dep_1",
		Name:   "primary",
		Status: together.DeploymentStatus{State: together.DeploymentStatusStateDeploymentStateReady},
	})
	want := "dep_1 (primary) state=DEPLOYMENT_STATE_READY"
	if got != want {
		t.Fatalf("got %q want %q", got, want)
	}
}

// Incomplete list→GET-summary fallbacks used to synthesize READY deps with
// zero-value Autoscaling, which deploymentAlreadyDraining treats as 0/0 drain.
func TestDeploymentAlreadyDraining_incompleteSummaryLooksDraining(t *testing.T) {
	t.Parallel()
	dep := &together.EndpointDeployment{
		ID:     "dep_foreign",
		Status: together.DeploymentStatus{State: together.DeploymentStatusStateDeploymentStateReady},
		// Autoscaling intentionally unset — matches the old list-fail fallback.
	}
	if !deploymentAlreadyDraining(dep) {
		t.Fatal("zero-value autoscaling on READY looks draining; list must fail closed instead of synthesizing this")
	}
}

func TestEnsureEndpointClearForDelete_listFailureFailsClosed(t *testing.T) {
	t.Parallel()

	var patches atomic.Int32
	var endpointGets atomic.Int32
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch {
		case r.Method == http.MethodGet && r.URL.Path == "/v2/projects/proj/endpoints/ep_1/deployments":
			http.Error(w, `{"error":"forbidden"}`, http.StatusForbidden)
		case r.Method == http.MethodGet && r.URL.Path == "/v2/projects/proj/endpoints/ep_1":
			endpointGets.Add(1)
			// Tempting incomplete summary: READY with capacity would still look
			// draining if we only mapped id+state (old bug). Must not be used.
			w.Header().Set("Content-Type", "application/json")
			_, _ = io.WriteString(w, `{
				"id": "ep_1",
				"projectId": "proj",
				"name": "proj/ep",
				"etag": "ep-etag",
				"endpointType": "ENDPOINT_TYPE_DEDICATED",
				"visibility": "VISIBILITY_PRIVATE",
				"createdAt": "2026-01-01T00:00:00Z",
				"updatedAt": "2026-01-02T00:00:00Z",
				"deployments": [{
					"id": "dep_foreign",
					"name": "proj/ep/foreign",
					"state": "DEPLOYMENT_STATE_READY",
					"model": "projects/p/models/m",
					"modelId": "m",
					"trafficMode": "TRAFFIC_MODE_LIVE",
					"createdAt": "2026-01-01T00:00:00Z",
					"estimatedEffectiveTrafficShare": 1,
					"autoscaling": {"minReplicas": 1, "maxReplicas": 2}
				}],
				"trafficSplit": [{"deploymentId": "dep_foreign", "weight": 1}]
			}`)
		case r.Method == http.MethodPatch && strings.Contains(r.URL.Path, "/endpoints/ep_1"):
			patches.Add(1)
			http.Error(w, "unexpected traffic clear", http.StatusInternalServerError)
		default:
			t.Errorf("unexpected %s %s", r.Method, r.URL.Path)
			http.NotFound(w, r)
		}
	}))
	t.Cleanup(srv.Close)

	client := together.NewClient(
		option.WithBaseURL(srv.URL),
		option.WithAPIKey("test"),
	)
	r := &Resource{client: &client}
	data := Model{
		ID:        types.StringValue("ep_1"),
		ProjectID: types.StringValue("proj"),
	}

	err := r.ensureEndpointClearForDelete(context.Background(), data)
	if err == nil {
		t.Fatal("expected list failure to fail closed")
	}
	if !strings.Contains(err.Error(), "failed to list deployments") {
		t.Fatalf("error=%v want list failure", err)
	}
	if patches.Load() != 0 {
		t.Fatalf("cleared traffic on list failure (%d patches); must refuse", patches.Load())
	}
	if endpointGets.Load() != 0 {
		t.Fatalf("used endpoint GET fallback (%d gets); must fail closed on list error", endpointGets.Load())
	}
}

func TestEnsureEndpointClearForDelete_foreignReadyRefusesWithoutClearingTraffic(t *testing.T) {
	t.Parallel()

	var patches atomic.Int32
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch {
		case r.Method == http.MethodGet && r.URL.Path == "/v2/projects/proj/endpoints/ep_1/deployments":
			w.Header().Set("Content-Type", "application/json")
			_, _ = io.WriteString(w, `{
				"data": [{
					"id": "dep_foreign",
					"endpointId": "ep_1",
					"projectId": "proj",
					"name": "proj/ep/foreign",
					"model": "projects/p/models/m/revisions/rv",
					"modelId": "m",
					"modelRevisionId": "rv",
					"config": "projects/p/configs/c",
					"configId": "c",
					"hardware": "hw",
					"etag": "dep-etag",
					"trafficMode": "TRAFFIC_MODE_LIVE",
					"createdAt": "2026-01-01T00:00:00Z",
					"updatedAt": "2026-01-02T00:00:00Z",
					"autoscaling": {"minReplicas": 1, "maxReplicas": 2},
					"status": {"state": "DEPLOYMENT_STATE_READY", "message": "up", "readyReplicas": 1}
				}],
				"next_cursor": ""
			}`)
		case r.Method == http.MethodPatch && strings.Contains(r.URL.Path, "/endpoints/ep_1"):
			patches.Add(1)
			http.Error(w, "unexpected traffic clear", http.StatusInternalServerError)
		default:
			t.Errorf("unexpected %s %s", r.Method, r.URL.Path)
			http.NotFound(w, r)
		}
	}))
	t.Cleanup(srv.Close)

	client := together.NewClient(
		option.WithBaseURL(srv.URL),
		option.WithAPIKey("test"),
	)
	r := &Resource{client: &client}
	data := Model{
		ID:        types.StringValue("ep_1"),
		ProjectID: types.StringValue("proj"),
	}

	err := r.ensureEndpointClearForDelete(context.Background(), data)
	if err == nil {
		t.Fatal("expected foreign READY refuse")
	}
	if !strings.Contains(err.Error(), "foreign deployments") {
		t.Fatalf("error=%v want foreign deployments", err)
	}
	if !strings.Contains(err.Error(), "dep_foreign") {
		t.Fatalf("error=%v want dep id listed", err)
	}
	if patches.Load() != 0 {
		t.Fatalf("cleared traffic with foreign READY deps (%d patches)", patches.Load())
	}
}
