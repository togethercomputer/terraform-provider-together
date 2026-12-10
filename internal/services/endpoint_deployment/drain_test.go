package endpoint_deployment

import (
	"context"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/hashicorp/terraform-plugin-framework/types"
	"github.com/togethercomputer/together-go"
	"github.com/togethercomputer/together-go/option"
)

func TestDeploymentDrained(t *testing.T) {
	t.Parallel()
	cases := []struct {
		name string
		dep  *together.EndpointDeployment
		want bool
	}{
		{"nil", nil, false},
		{
			"stopped",
			&together.EndpointDeployment{
				Status: together.DeploymentStatus{State: together.DeploymentStatusStateDeploymentStateStopped},
			},
			true,
		},
		{
			"stopping with replicas",
			&together.EndpointDeployment{
				Status: together.DeploymentStatus{
					State:         together.DeploymentStatusStateDeploymentStateStopping,
					ReadyReplicas: 1,
				},
				DesiredReplicas: 0,
			},
			false,
		},
		{
			// Live API refuses DELETE while STOPPING (409 failed-precondition).
			"stopping drained",
			&together.EndpointDeployment{
				Status: together.DeploymentStatus{
					State:         together.DeploymentStatusStateDeploymentStateStopping,
					ReadyReplicas: 0,
				},
				DesiredReplicas: 0,
			},
			false,
		},
		{
			"degraded crashloop zero replicas",
			&together.EndpointDeployment{
				Status: together.DeploymentStatus{
					State:         together.DeploymentStatusStateDeploymentStateDegraded,
					ReadyReplicas: 0,
				},
				DesiredReplicas: 0,
			},
			true,
		},
		{
			"degraded with scheduled replicas",
			&together.EndpointDeployment{
				Status: together.DeploymentStatus{
					State:             together.DeploymentStatusStateDeploymentStateDegraded,
					ReadyReplicas:     0,
					ScheduledReplicas: 1,
				},
				DesiredReplicas: 0,
			},
			false,
		},
		{
			"failed zero",
			&together.EndpointDeployment{
				Status: together.DeploymentStatus{
					State: together.DeploymentStatusStateDeploymentStateFailed,
				},
				DesiredReplicas: 0,
			},
			true,
		},
		{
			"ready",
			&together.EndpointDeployment{
				Status: together.DeploymentStatus{
					State:         together.DeploymentStatusStateDeploymentStateReady,
					ReadyReplicas: 1,
				},
				DesiredReplicas: 1,
			},
			false,
		},
		{
			"scaling to zero",
			&together.EndpointDeployment{
				Status: together.DeploymentStatus{
					State:         together.DeploymentStatusStateDeploymentStateScaling,
					ReadyReplicas: 0,
				},
				DesiredReplicas: 0,
			},
			true,
		},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			if got := deploymentDrained(tc.dep); got != tc.want {
				t.Fatalf("deploymentDrained() = %v, want %v", got, tc.want)
			}
		})
	}
}

func TestDeleteBlockedByTraffic(t *testing.T) {
	t.Parallel()
	if deleteBlockedByTraffic(nil) {
		t.Fatal("nil should not match")
	}
	if !deleteBlockedByTraffic(errString("cannot delete: still in trafficSplit")) {
		t.Fatal("expected traffic match")
	}
	if deleteBlockedByTraffic(errString("connection refused")) {
		t.Fatal("did not expect match")
	}
}

func TestIsConflictStatus(t *testing.T) {
	t.Parallel()
	if !isConflictStatus(errString("DELETE x: 409 Conflict {\"code\":10}")) {
		t.Fatal("expected 409 match")
	}
	if !isConflictStatus(errString("412 Precondition Failed")) {
		t.Fatal("expected 412 match")
	}
	if isConflictStatus(errors.New("500 internal")) {
		t.Fatal("did not expect match")
	}
}

type errString string

func (e errString) Error() string { return string(e) }

func TestIsNotFound(t *testing.T) {
	t.Parallel()
	if isNotFound(nil) || isNotFound(errors.New("nope")) {
		t.Fatal("expected false")
	}
	err := &together.Error{StatusCode: http.StatusNotFound}
	if !isNotFound(err) {
		t.Fatal("expected 404 match")
	}
	if !isNotFound(fmt.Errorf("read: %w", err)) {
		t.Fatal("expected wrapped 404 match")
	}
}

func TestScaleAndDrain_404IsSuccess(t *testing.T) {
	t.Parallel()

	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		http.NotFound(w, r)
	}))
	t.Cleanup(srv.Close)

	client := together.NewClient(option.WithBaseURL(srv.URL), option.WithAPIKey("test"))
	r := &Resource{client: &client}
	data := Model{
		ID:         types.StringValue("dep_gone"),
		EndpointID: types.StringValue("ep_1"),
		ProjectID:  types.StringValue("proj"),
	}

	if _, err := r.scaleDeploymentToZero(context.Background(), &data); err != nil {
		t.Fatalf("scaleDeploymentToZero 404: %v", err)
	}
	if _, err := r.waitUntilDrained(context.Background(), data); err != nil {
		t.Fatalf("waitUntilDrained 404: %v", err)
	}
}

func TestDestroyDeploymentFully_404IsSuccess(t *testing.T) {
	t.Parallel()

	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		// Destroy no longer PATCHes the endpoint traffic split; only deployment
		// scale/drain/delete run — 404 on the deployment is success.
		http.NotFound(w, r)
	}))
	t.Cleanup(srv.Close)

	client := together.NewClient(option.WithBaseURL(srv.URL), option.WithAPIKey("test"))
	r := &Resource{client: &client}
	data := Model{
		ID:         types.StringValue("dep_gone"),
		EndpointID: types.StringValue("ep_1"),
		ProjectID:  types.StringValue("proj"),
	}
	if err := r.destroyDeploymentFully(context.Background(), data); err != nil {
		t.Fatalf("destroyDeploymentFully when deployment 404: %v", err)
	}
}

// TestScaleDeploymentToZero_Patch404IsSuccess covers the race where GET still
// sees the deployment but the subsequent scale PATCH returns 404 (already gone).
func TestScaleDeploymentToZero_Patch404IsSuccess(t *testing.T) {
	t.Parallel()

	var gets atomic.Int32
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		switch r.Method {
		case http.MethodGet:
			if gets.Add(1) == 1 {
				_, _ = io.WriteString(w, `{
					"id": "dep_race",
					"etag": "e1",
					"autoscaling": {"minReplicas": 1, "maxReplicas": 1, "scaleDownWindow": "5m"},
					"desiredReplicas": 1,
					"status": {"state": "DEPLOYMENT_STATE_READY", "readyReplicas": 1}
				}`)
				return
			}
			http.NotFound(w, r)
		case http.MethodPatch, http.MethodPut:
			http.NotFound(w, r)
		default:
			http.NotFound(w, r)
		}
	}))
	t.Cleanup(srv.Close)

	client := together.NewClient(option.WithBaseURL(srv.URL), option.WithAPIKey("test"))
	r := &Resource{client: &client}
	data := Model{
		ID:         types.StringValue("dep_race"),
		EndpointID: types.StringValue("ep_1"),
		ProjectID:  types.StringValue("proj"),
	}
	if _, err := r.scaleDeploymentToZero(context.Background(), &data); err != nil {
		t.Fatalf("scaleDeploymentToZero PATCH 404: %v", err)
	}
}

// TestWaitUntilDrained_Settle404IsSuccess: first poll shows drained, settle
// re-GET returns 404 (deleted mid-drain) → success.
func TestWaitUntilDrained_Settle404IsSuccess(t *testing.T) {
	t.Parallel()

	var gets atomic.Int32
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		n := gets.Add(1)
		if n == 1 {
			_, _ = io.WriteString(w, `{
				"id": "dep_drain",
				"etag": "e1",
				"autoscaling": {"minReplicas": 0, "maxReplicas": 0, "scaleDownWindow": "5m"},
				"desiredReplicas": 0,
				"status": {"state": "DEPLOYMENT_STATE_STOPPED", "readyReplicas": 0}
			}`)
			return
		}
		http.NotFound(w, r)
	}))
	t.Cleanup(srv.Close)

	client := together.NewClient(option.WithBaseURL(srv.URL), option.WithAPIKey("test"))
	r := &Resource{client: &client}
	data := Model{
		ID:         types.StringValue("dep_drain"),
		EndpointID: types.StringValue("ep_1"),
		ProjectID:  types.StringValue("proj"),
	}
	if _, err := r.waitUntilDrained(context.Background(), data); err != nil {
		t.Fatalf("waitUntilDrained settle 404: %v", err)
	}
}

func drainedBody(id string) string {
	return fmt.Sprintf(`{
		"id": %q,
		"etag": "e1",
		"autoscaling": {"minReplicas": 0, "maxReplicas": 0, "scaleDownWindow": "5m"},
		"desiredReplicas": 0,
		"status": {"state": "DEPLOYMENT_STATE_STOPPED", "readyReplicas": 0}
	}`, id)
}

func readyBody(id string) string {
	return fmt.Sprintf(`{
		"id": %q,
		"etag": "e1",
		"autoscaling": {"minReplicas": 1, "maxReplicas": 1, "scaleDownWindow": "5m"},
		"desiredReplicas": 1,
		"status": {"state": "DEPLOYMENT_STATE_READY", "readyReplicas": 1}
	}`, id)
}

// TestDestroyDeploymentsFully_ScalesAllBeforeDrain asserts every target is
// scaled to 0/0 before any drain poll starts, and DELETEs run in order.
func TestDestroyDeploymentsFully_ScalesAllBeforeDrain(t *testing.T) {
	t.Parallel()

	var (
		mu     sync.Mutex
		events []string
		scaled = map[string]bool{}
	)
	record := func(ev string) {
		mu.Lock()
		events = append(events, ev)
		mu.Unlock()
	}

	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		path := r.URL.Path
		id := ""
		for _, candidate := range []string{"dep_a", "dep_b"} {
			if strings.HasSuffix(path, "/deployments/"+candidate) {
				id = candidate
				break
			}
		}
		if id == "" {
			http.NotFound(w, r)
			return
		}

		switch r.Method {
		case http.MethodGet:
			mu.Lock()
			done := scaled[id]
			allScaled := scaled["dep_a"] && scaled["dep_b"]
			mu.Unlock()
			if !done {
				record("get-before-scale:" + id)
				_, _ = io.WriteString(w, readyBody(id))
				return
			}
			if allScaled {
				record("get-drain:" + id)
			} else {
				record("get-post-scale:" + id)
			}
			_, _ = io.WriteString(w, drainedBody(id))
		case http.MethodPatch, http.MethodPut:
			record("scale:" + id)
			mu.Lock()
			scaled[id] = true
			mu.Unlock()
			_, _ = io.WriteString(w, drainedBody(id))
		case http.MethodDelete:
			record("delete:" + id)
			w.WriteHeader(http.StatusOK)
			_, _ = io.WriteString(w, fmt.Sprintf(`{"id":%q}`, id))
		default:
			http.NotFound(w, r)
		}
	}))
	t.Cleanup(srv.Close)

	client := together.NewClient(option.WithBaseURL(srv.URL), option.WithAPIKey("test"))
	r := &Resource{client: &client}
	targets := []Model{
		{ID: types.StringValue("dep_a"), EndpointID: types.StringValue("ep_1"), ProjectID: types.StringValue("proj")},
		{ID: types.StringValue("dep_b"), EndpointID: types.StringValue("ep_1"), ProjectID: types.StringValue("proj")},
	}
	if err := r.destroyDeploymentsFully(context.Background(), targets); err != nil {
		t.Fatalf("destroyDeploymentsFully: %v", err)
	}

	mu.Lock()
	defer mu.Unlock()
	var scaleIdx, firstDrainIdx, deleteA, deleteB = -1, -1, -1, -1
	scaleCount := 0
	for i, ev := range events {
		switch {
		case strings.HasPrefix(ev, "scale:"):
			scaleCount++
			if scaleIdx < 0 {
				scaleIdx = i
			}
		case strings.HasPrefix(ev, "get-drain:") && firstDrainIdx < 0:
			firstDrainIdx = i
		case ev == "delete:dep_a":
			deleteA = i
		case ev == "delete:dep_b":
			deleteB = i
		}
	}
	if scaleCount != 2 {
		t.Fatalf("expected 2 scales, events=%v", events)
	}
	if firstDrainIdx < 0 || scaleIdx < 0 || firstDrainIdx < scaleIdx {
		t.Fatalf("expected all scales before drain polls, events=%v", events)
	}
	// Both scales must complete before the first drain poll.
	lastScale := -1
	for i, ev := range events {
		if strings.HasPrefix(ev, "scale:") {
			lastScale = i
		}
	}
	if firstDrainIdx <= lastScale {
		t.Fatalf("drain started before scales finished, events=%v", events)
	}
	if deleteA < 0 || deleteB < 0 || deleteA > deleteB {
		t.Fatalf("expected DELETE dep_a before dep_b, events=%v", events)
	}
}

func TestDeleteDeployment_RespectsDeadline(t *testing.T) {
	t.Parallel()

	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		switch r.Method {
		case http.MethodGet:
			_, _ = io.WriteString(w, drainedBody("dep_stuck"))
		case http.MethodDelete:
			http.Error(w, `{"message":"conflict"}`, http.StatusConflict)
		default:
			http.NotFound(w, r)
		}
	}))
	t.Cleanup(srv.Close)

	client := together.NewClient(option.WithBaseURL(srv.URL), option.WithAPIKey("test"))
	r := &Resource{client: &client}
	data := Model{
		ID:         types.StringValue("dep_stuck"),
		EndpointID: types.StringValue("ep_1"),
		ProjectID:  types.StringValue("proj"),
	}
	ctx, cancel := context.WithTimeout(context.Background(), 50*time.Millisecond)
	defer cancel()

	err := r.deleteDeployment(ctx, data)
	if err == nil {
		t.Fatal("expected deadline error")
	}
	if !errors.Is(err, context.DeadlineExceeded) && !strings.Contains(err.Error(), "cancelled") {
		t.Fatalf("expected cancelled/deadline error, got: %v", err)
	}
}

func TestDestroyDeploymentsFully_StopsBeforeLaterDeletes(t *testing.T) {
	t.Parallel()

	var (
		mu      sync.Mutex
		deleted []string
	)
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		id := ""
		for _, candidate := range []string{"dep_side", "dep_primary"} {
			if strings.HasSuffix(r.URL.Path, "/deployments/"+candidate) {
				id = candidate
				break
			}
		}
		if id == "" {
			http.NotFound(w, r)
			return
		}
		switch r.Method {
		case http.MethodGet:
			_, _ = io.WriteString(w, drainedBody(id))
		case http.MethodPatch, http.MethodPut:
			_, _ = io.WriteString(w, drainedBody(id))
		case http.MethodDelete:
			if id == "dep_side" {
				http.Error(w, `{"message":"side boom"}`, http.StatusInternalServerError)
				return
			}
			mu.Lock()
			deleted = append(deleted, id)
			mu.Unlock()
			w.WriteHeader(http.StatusOK)
			_, _ = io.WriteString(w, fmt.Sprintf(`{"id":%q}`, id))
		default:
			http.NotFound(w, r)
		}
	}))
	t.Cleanup(srv.Close)

	client := together.NewClient(option.WithBaseURL(srv.URL), option.WithAPIKey("test"))
	r := &Resource{client: &client}
	targets := []Model{
		{ID: types.StringValue("dep_side"), EndpointID: types.StringValue("ep_1"), ProjectID: types.StringValue("proj")},
		{ID: types.StringValue("dep_primary"), EndpointID: types.StringValue("ep_1"), ProjectID: types.StringValue("proj")},
	}
	err := r.destroyDeploymentsFully(context.Background(), targets)
	if err == nil {
		t.Fatal("expected side delete failure")
	}
	mu.Lock()
	defer mu.Unlock()
	if len(deleted) != 0 {
		t.Fatalf("primary must not DELETE after side failure, deleted=%v", deleted)
	}
}
