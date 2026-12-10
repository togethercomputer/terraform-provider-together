package endpoint_deployment

import (
	"context"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/hashicorp/terraform-plugin-framework/diag"
	"github.com/hashicorp/terraform-plugin-framework/types"
	"github.com/togethercomputer/terraform-provider-together/internal/providerutil"
	"github.com/togethercomputer/together-go"
	"github.com/togethercomputer/together-go/option"
)

type memPrivate struct {
	mu   sync.Mutex
	data map[string][]byte
}

func (m *memPrivate) GetKey(_ context.Context, key string) ([]byte, diag.Diagnostics) {
	m.mu.Lock()
	defer m.mu.Unlock()
	if m.data == nil {
		return nil, nil
	}
	return m.data[key], nil
}

func (m *memPrivate) SetKey(_ context.Context, key string, value []byte) diag.Diagnostics {
	m.mu.Lock()
	defer m.mu.Unlock()
	if m.data == nil {
		m.data = map[string][]byte{}
	}
	if len(value) == 0 {
		delete(m.data, key)
		return nil
	}
	m.data[key] = append([]byte(nil), value...)
	return nil
}

func (m *memPrivate) swapNewID(t *testing.T) string {
	t.Helper()
	id, diags := getSwapNewID(context.Background(), m)
	if diags.HasError() {
		t.Fatalf("getSwapNewID: %v", diags)
	}
	return id
}

func (m *memPrivate) swapOldID(t *testing.T) string {
	t.Helper()
	id, diags := getSwapOldID(context.Background(), m)
	if diags.HasError() {
		t.Fatalf("getSwapOldID: %v", diags)
	}
	return id
}

func (m *memPrivate) etag(t *testing.T) string {
	t.Helper()
	etag, diags := providerutil.GetPrivateEtag(context.Background(), m)
	if diags.HasError() {
		t.Fatalf("GetPrivateEtag: %v", diags)
	}
	return etag
}

func swapTestModel(id, model string) Model {
	return Model{
		ID:                              types.StringValue(id),
		EndpointID:                      types.StringValue("ep_1"),
		ProjectID:                       types.StringValue("proj"),
		Name:                            types.StringValue("primary"),
		Model:                           types.StringValue(model),
		Config:                          types.StringValue("projects/p/configs/c"),
		InactiveTimeout:                 types.Int64Value(60),
		MaxConcurrentRequestsPerReplica: types.StringValue("1"),
		TrafficWeight:                   types.Float64Value(1),
		Placement: &PlacementModel{
			Profile: types.StringValue("pp_1"),
			Inline:  types.ObjectNull(placementInlineAttrTypes()),
		},
		Autoscaling: &AutoscalingModel{
			MinReplicas:     types.Int64Value(1),
			MaxReplicas:     types.Int64Value(1),
			ScaleDownWindow: types.StringValue("5m"),
			ScalingMetrics:  types.ListNull(scalingMetricObjectType()),
			ScaleUp:         types.ObjectNull(scalingRulesAttrTypes()),
			ScaleDown:       types.ObjectNull(scalingRulesAttrTypes()),
		},
	}
}

func deploymentBody(id, state, model string, min, max int64) string {
	if model == "" {
		model = "projects/p/models/m"
	}
	return fmt.Sprintf(`{
		"id": %q,
		"endpointId": "ep_1",
		"projectId": "proj",
		"name": "proj/ep/primary-aabbccddee",
		"model": %q,
		"config": "projects/p/configs/c",
		"hardware": "hw",
		"etag": "etag-%s",
		"inactiveTimeout": 60,
		"maxConcurrentRequestsPerReplica": "1",
		"desiredReplicas": %d,
		"trafficMode": "TRAFFIC_MODE_LIVE",
		"createdAt": "2026-01-01T00:00:00Z",
		"updatedAt": "2026-01-02T00:00:00Z",
		"autoscaling": {"minReplicas": %d, "maxReplicas": %d, "scaleDownWindow": "5m"},
		"placement": {"profile": "pp_1"},
		"status": {"state": %q, "message": "ok", "readyReplicas": %d}
	}`, id, model, id, max, min, max, state, max)
}

func endpointBody(split string) string {
	return fmt.Sprintf(`{
		"id": "ep_1",
		"projectId": "proj",
		"name": "proj/ep",
		"etag": "ep-etag",
		"endpointType": "ENDPOINT_TYPE_DEDICATED",
		"visibility": "VISIBILITY_PRIVATE",
		"createdAt": "2026-01-01T00:00:00Z",
		"updatedAt": "2026-01-02T00:00:00Z",
		"deployments": [],
		"trafficSplit": %s
	}`, split)
}

func TestSwapDeployments_finishCleanupDoesNotDestroyLivePrimary(t *testing.T) {
	t.Parallel()

	var deleted atomic.Value
	deleted.Store("")
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		switch {
		case r.Method == http.MethodGet && strings.HasSuffix(r.URL.Path, "/deployments/dep_new"):
			_, _ = io.WriteString(w, deploymentBody("dep_new", "DEPLOYMENT_STATE_READY", "", 1, 1))
		case r.Method == http.MethodGet && r.URL.Path == "/v2/projects/proj/endpoints/ep_1":
			_, _ = io.WriteString(w, endpointBody(`[{"deploymentId":"dep_new","weight":1}]`))
		case r.Method == http.MethodDelete:
			id := r.URL.Path[strings.LastIndex(r.URL.Path, "/")+1:]
			deleted.Store(id)
			t.Errorf("must not DELETE live primary %q during finish-cleanup with no swap_old_id", id)
			http.Error(w, `{"message":"unexpected delete"}`, http.StatusInternalServerError)
		default:
			t.Errorf("unexpected %s %s", r.Method, r.URL.Path)
			http.NotFound(w, r)
		}
	}))
	t.Cleanup(srv.Close)

	client := together.NewClient(option.WithBaseURL(srv.URL), option.WithAPIKey("test"))
	r := &Resource{client: &client}
	priv := &memPrivate{}
	if diags := setSwapNewID(context.Background(), priv, "dep_new"); diags.HasError() {
		t.Fatalf("setSwapNewID: %v", diags)
	}
	if diags := setNameSuffix(context.Background(), priv, "aabbccddee"); diags.HasError() {
		t.Fatalf("setNameSuffix: %v", diags)
	}

	// Half-finish: state already NEW, swap_new_id == NEW, no OLD recorded.
	state := swapTestModel("dep_new", "projects/p/models/new")
	plan := swapTestModel("dep_new", "projects/p/models/new")
	plan.ID = types.StringUnknown()

	_, diags := r.swapDeployments(context.Background(), &plan, state, "primary", priv)
	if diags.HasError() {
		t.Fatalf("swapDeployments: %v", diags)
	}
	if plan.ID.ValueString() != "dep_new" {
		t.Fatalf("plan.id=%q want dep_new", plan.ID.ValueString())
	}
	if got := priv.swapNewID(t); got != "" {
		t.Fatalf("swap_new_id=%q want cleared", got)
	}
	if id, _ := deleted.Load().(string); id != "" {
		t.Fatalf("deleted %q", id)
	}
}

func TestSwapDeployments_oldDeleteFailureAdoptsNewKeepsOldID(t *testing.T) {
	t.Parallel()

	const newModel = "projects/p/models/new"
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		switch {
		case r.Method == http.MethodGet && strings.HasSuffix(r.URL.Path, "/deployments/dep_new"):
			_, _ = io.WriteString(w, deploymentBody("dep_new", "DEPLOYMENT_STATE_READY", newModel, 1, 1))
		case r.Method == http.MethodGet && strings.HasSuffix(r.URL.Path, "/deployments/dep_old"):
			_, _ = io.WriteString(w, deploymentBody("dep_old", "DEPLOYMENT_STATE_READY", "projects/p/models/old", 1, 1))
		case r.Method == http.MethodPatch || r.Method == http.MethodPut || r.Method == http.MethodPost:
			// Scale-to-zero fails so OLD destroy fails mid-flight (no traffic clear).
			if strings.Contains(r.URL.Path, "/deployments/dep_old") {
				http.Error(w, `{"message":"scale to zero failed"}`, http.StatusInternalServerError)
				return
			}
			_, _ = io.WriteString(w, deploymentBody("dep_old", "DEPLOYMENT_STATE_READY", "projects/p/models/old", 1, 1))
		default:
			t.Errorf("unexpected %s %s", r.Method, r.URL.Path)
			http.NotFound(w, r)
		}
	}))
	t.Cleanup(srv.Close)

	client := together.NewClient(option.WithBaseURL(srv.URL), option.WithAPIKey("test"))
	r := &Resource{client: &client}
	priv := &memPrivate{}
	_ = setSwapNewID(context.Background(), priv, "dep_new")
	_ = setSwapOldID(context.Background(), priv, "dep_old")
	_ = setNameSuffix(context.Background(), priv, "aabbccddee")

	state := swapTestModel("dep_old", "projects/p/models/old")
	plan := swapTestModel("dep_old", "projects/p/models/new")
	plan.ID = types.StringUnknown()

	_, diags := r.swapDeployments(context.Background(), &plan, state, "primary", priv)
	if !diags.HasError() {
		t.Fatal("expected OLD delete failure")
	}
	// Adopt NEW so next apply takes finish-cleanup (swap_new_id == state.id).
	if plan.ID.ValueString() != "dep_new" {
		t.Fatalf("plan.id=%q want dep_new after OLD delete failure", plan.ID.ValueString())
	}
	if got := priv.swapNewID(t); got != "dep_new" {
		t.Fatalf("swap_new_id=%q want dep_new retained", got)
	}
	if got := priv.swapOldID(t); got != "dep_old" {
		t.Fatalf("swap_old_id=%q want dep_old retained", got)
	}
}

func TestSwapDeployments_secondApplyFinishesOldCleanup(t *testing.T) {
	t.Parallel()

	var (
		mu      sync.Mutex
		deleted []string
	)
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		switch {
		case r.Method == http.MethodGet && strings.HasSuffix(r.URL.Path, "/deployments/dep_old"):
			_, _ = io.WriteString(w, deploymentBody("dep_old", "DEPLOYMENT_STATE_STOPPED", "", 0, 0))
		case r.Method == http.MethodGet && strings.HasSuffix(r.URL.Path, "/deployments/dep_new"):
			t.Errorf("finish-cleanup must not GET/destroy live NEW")
			http.Error(w, "no", http.StatusInternalServerError)
		case r.Method == http.MethodGet && r.URL.Path == "/v2/projects/proj/endpoints/ep_1":
			_, _ = io.WriteString(w, endpointBody(`[{"deploymentId":"dep_new","weight":1}]`))
		case r.Method == http.MethodPatch || r.Method == http.MethodPut:
			if strings.Contains(r.URL.Path, "/deployments/dep_old") {
				_, _ = io.WriteString(w, deploymentBody("dep_old", "DEPLOYMENT_STATE_STOPPED", "", 0, 0))
				return
			}
			t.Errorf("unexpected mutate %s %s", r.Method, r.URL.Path)
			http.Error(w, "no", http.StatusBadRequest)
		case r.Method == http.MethodDelete && strings.HasSuffix(r.URL.Path, "/deployments/dep_old"):
			mu.Lock()
			deleted = append(deleted, "dep_old")
			mu.Unlock()
			w.WriteHeader(http.StatusOK)
			_, _ = io.WriteString(w, `{"id":"dep_old"}`)
		case r.Method == http.MethodDelete:
			t.Errorf("unexpected DELETE %s", r.URL.Path)
			http.Error(w, "no", http.StatusInternalServerError)
		default:
			t.Errorf("unexpected %s %s", r.Method, r.URL.Path)
			http.NotFound(w, r)
		}
	}))
	t.Cleanup(srv.Close)

	client := together.NewClient(option.WithBaseURL(srv.URL), option.WithAPIKey("test"))
	r := &Resource{client: &client}
	priv := &memPrivate{}
	_ = setSwapNewID(context.Background(), priv, "dep_new")
	_ = setSwapOldID(context.Background(), priv, "dep_old")
	_ = setNameSuffix(context.Background(), priv, "aabbccddee")

	// Second apply: state already NEW, config unchanged — finish-cleanup only.
	state := swapTestModel("dep_new", "projects/p/models/new")
	plan := swapTestModel("dep_new", "projects/p/models/new")
	plan.ID = types.StringUnknown()

	_, diags := r.swapDeployments(context.Background(), &plan, state, "primary", priv)
	if diags.HasError() {
		t.Fatalf("finish-cleanup: %v", diags)
	}
	if plan.ID.ValueString() != "dep_new" {
		t.Fatalf("plan.id=%q want dep_new (NEW must stay)", plan.ID.ValueString())
	}
	if got := priv.swapNewID(t); got != "" {
		t.Fatalf("swap_new_id=%q want cleared", got)
	}
	if got := priv.swapOldID(t); got != "" {
		t.Fatalf("swap_old_id=%q want cleared", got)
	}
	mu.Lock()
	defer mu.Unlock()
	if len(deleted) != 1 || deleted[0] != "dep_old" {
		t.Fatalf("deleted=%v want [dep_old]", deleted)
	}
}

func TestSwapDeployments_resumeDeletesRealOld(t *testing.T) {
	t.Parallel()

	const newModel = "projects/p/models/new"
	var (
		mu      sync.Mutex
		deleted []string
	)
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		switch {
		case r.Method == http.MethodGet && strings.HasSuffix(r.URL.Path, "/deployments/dep_new"):
			_, _ = io.WriteString(w, deploymentBody("dep_new", "DEPLOYMENT_STATE_READY", newModel, 1, 1))
		case r.Method == http.MethodGet && strings.HasSuffix(r.URL.Path, "/deployments/dep_old"):
			_, _ = io.WriteString(w, deploymentBody("dep_old", "DEPLOYMENT_STATE_STOPPED", "projects/p/models/old", 0, 0))
		case r.Method == http.MethodGet && r.URL.Path == "/v2/projects/proj/endpoints/ep_1":
			_, _ = io.WriteString(w, endpointBody(`[{"deploymentId":"dep_new","weight":1}]`))
		case r.Method == http.MethodPatch || r.Method == http.MethodPut:
			if strings.Contains(r.URL.Path, "/deployments/dep_old") {
				_, _ = io.WriteString(w, deploymentBody("dep_old", "DEPLOYMENT_STATE_STOPPED", "projects/p/models/old", 0, 0))
				return
			}
			if r.URL.Path == "/v2/projects/proj/endpoints/ep_1" {
				_, _ = io.WriteString(w, endpointBody(`[{"deploymentId":"dep_new","weight":1}]`))
				return
			}
			http.Error(w, "unexpected patch", http.StatusBadRequest)
		case r.Method == http.MethodDelete && strings.HasSuffix(r.URL.Path, "/deployments/dep_old"):
			mu.Lock()
			deleted = append(deleted, "dep_old")
			mu.Unlock()
			w.WriteHeader(http.StatusOK)
			_, _ = io.WriteString(w, `{"id":"dep_old"}`)
		case r.Method == http.MethodDelete:
			t.Errorf("unexpected DELETE %s", r.URL.Path)
			http.Error(w, "no", http.StatusInternalServerError)
		default:
			t.Errorf("unexpected %s %s", r.Method, r.URL.Path)
			http.NotFound(w, r)
		}
	}))
	t.Cleanup(srv.Close)

	client := together.NewClient(option.WithBaseURL(srv.URL), option.WithAPIKey("test"))
	r := &Resource{client: &client}
	priv := &memPrivate{}
	_ = setSwapNewID(context.Background(), priv, "dep_new")
	_ = setSwapOldID(context.Background(), priv, "dep_old")
	_ = setNameSuffix(context.Background(), priv, "aabbccddee")

	state := swapTestModel("dep_old", "projects/p/models/old")
	plan := swapTestModel("dep_old", "projects/p/models/new")
	plan.ID = types.StringUnknown()

	_, diags := r.swapDeployments(context.Background(), &plan, state, "primary", priv)
	if diags.HasError() {
		t.Fatalf("swapDeployments: %v", diags)
	}
	if plan.ID.ValueString() != "dep_new" {
		t.Fatalf("plan.id=%q want dep_new", plan.ID.ValueString())
	}
	if got := priv.swapNewID(t); got != "" {
		t.Fatalf("swap_new_id=%q want cleared", got)
	}
	if got := priv.swapOldID(t); got != "" {
		t.Fatalf("swap_old_id=%q want cleared", got)
	}
	mu.Lock()
	defer mu.Unlock()
	if len(deleted) != 1 || deleted[0] != "dep_old" {
		t.Fatalf("deleted=%v want [dep_old]", deleted)
	}
}

func TestSwapDeployments_readyTimeoutCleanupUsesFreshContext(t *testing.T) {
	t.Parallel()

	var (
		mu      sync.Mutex
		apiHits int
		deleted bool
	)
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		mu.Lock()
		apiHits++
		mu.Unlock()
		w.Header().Set("Content-Type", "application/json")
		switch {
		case r.Method == http.MethodGet && strings.HasSuffix(r.URL.Path, "/deployments/dep_new"):
			// Already drained so cleanup scale/drain finish without long polling.
			_, _ = io.WriteString(w, deploymentBody("dep_new", "DEPLOYMENT_STATE_STOPPED", "", 0, 0))
		case r.Method == http.MethodGet && r.URL.Path == "/v2/projects/proj/endpoints/ep_1":
			_, _ = io.WriteString(w, endpointBody(`[{"deploymentId":"dep_new","weight":1}]`))
		case r.Method == http.MethodPatch || r.Method == http.MethodPut:
			if r.URL.Path == "/v2/projects/proj/endpoints/ep_1" {
				_, _ = io.WriteString(w, endpointBody(`[]`))
				return
			}
			_, _ = io.WriteString(w, deploymentBody("dep_new", "DEPLOYMENT_STATE_STOPPED", "", 0, 0))
		case r.Method == http.MethodDelete && strings.HasSuffix(r.URL.Path, "/deployments/dep_new"):
			mu.Lock()
			deleted = true
			mu.Unlock()
			w.WriteHeader(http.StatusOK)
			_, _ = io.WriteString(w, `{"id":"dep_new"}`)
		default:
			t.Errorf("unexpected %s %s", r.Method, r.URL.Path)
			http.NotFound(w, r)
		}
	}))
	t.Cleanup(srv.Close)

	client := together.NewClient(option.WithBaseURL(srv.URL), option.WithAPIKey("test"))
	r := &Resource{client: &client}
	priv := &memPrivate{}
	_ = setSwapNewID(context.Background(), priv, "dep_new")
	_ = providerutil.SetPrivateEtag(context.Background(), priv, "etag-dep_old")

	state := swapTestModel("dep_old", "projects/p/models/old")
	plan := swapTestModel("dep_old", "projects/p/models/new")
	plan.ID = types.StringUnknown()

	// Expire immediately so waitUntilReady fails; cleanup must still reach API.
	ctx, cancel := context.WithTimeout(context.Background(), time.Millisecond)
	defer cancel()
	time.Sleep(2 * time.Millisecond)

	_, diags := r.swapDeployments(ctx, &plan, state, "primary", priv)
	if !diags.HasError() {
		t.Fatal("expected ready timeout error")
	}
	errText := diagsErrors(diags)
	if !strings.Contains(errText, "replacement deployment deleted") {
		t.Fatalf("expected successful cleanup message, got: %s", errText)
	}

	mu.Lock()
	defer mu.Unlock()
	if apiHits == 0 {
		t.Fatal("cleanup made no API calls — still using cancelled timeouts.create ctx")
	}
	if !deleted {
		t.Fatal("expected DELETE of replacement during cleanup")
	}
	if got := priv.swapNewID(t); got != "" {
		t.Fatalf("swap_new_id=%q want cleared after successful cleanup", got)
	}
	if got := priv.etag(t); got != "etag-dep_old" {
		t.Fatalf("private etag=%q want etag-dep_old (OLD) after rolled-back swap", got)
	}
}

func TestSwapDeployments_createThenFailedKeepsOldEtag(t *testing.T) {
	t.Parallel()

	var (
		mu      sync.Mutex
		deleted bool
		gets    int
	)
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		switch {
		case r.Method == http.MethodPost && strings.HasSuffix(r.URL.Path, "/deployments"):
			// NEW create — distinct etag from OLD. Must not land in private state
			// until cutover; this path fails before READY.
			_, _ = io.WriteString(w, deploymentBody("dep_new", "DEPLOYMENT_STATE_PENDING", "", 1, 1))
		case r.Method == http.MethodGet && strings.HasSuffix(r.URL.Path, "/deployments/dep_new"):
			mu.Lock()
			gets++
			n := gets
			mu.Unlock()
			if n == 1 {
				// waitUntilReady sees FAILED → rollback.
				_, _ = io.WriteString(w, deploymentBody("dep_new", "DEPLOYMENT_STATE_FAILED", "", 0, 0))
				return
			}
			// Cleanup scale/drain.
			_, _ = io.WriteString(w, deploymentBody("dep_new", "DEPLOYMENT_STATE_STOPPED", "", 0, 0))
		case r.Method == http.MethodGet && r.URL.Path == "/v2/projects/proj/endpoints/ep_1":
			_, _ = io.WriteString(w, endpointBody(`[{"deploymentId":"dep_old","weight":1}]`))
		case r.Method == http.MethodPatch || r.Method == http.MethodPut:
			if r.URL.Path == "/v2/projects/proj/endpoints/ep_1" {
				_, _ = io.WriteString(w, endpointBody(`[{"deploymentId":"dep_old","weight":1},{"deploymentId":"dep_new","weight":1}]`))
				return
			}
			_, _ = io.WriteString(w, deploymentBody("dep_new", "DEPLOYMENT_STATE_STOPPED", "", 0, 0))
		case r.Method == http.MethodDelete && strings.HasSuffix(r.URL.Path, "/deployments/dep_new"):
			mu.Lock()
			deleted = true
			mu.Unlock()
			w.WriteHeader(http.StatusOK)
			_, _ = io.WriteString(w, `{"id":"dep_new"}`)
		default:
			t.Errorf("unexpected %s %s", r.Method, r.URL.Path)
			http.NotFound(w, r)
		}
	}))
	t.Cleanup(srv.Close)

	client := together.NewClient(option.WithBaseURL(srv.URL), option.WithAPIKey("test"))
	r := &Resource{client: &client}
	priv := &memPrivate{}
	_ = providerutil.SetPrivateEtag(context.Background(), priv, "etag-dep_old")
	_ = setNameSuffix(context.Background(), priv, "oldsuffix01")

	state := swapTestModel("dep_old", "projects/p/models/old")
	plan := swapTestModel("dep_old", "projects/p/models/new")
	plan.ID = types.StringUnknown()

	_, diags := r.swapDeployments(context.Background(), &plan, state, "primary", priv)
	if !diags.HasError() {
		t.Fatal("expected FAILED replacement error")
	}
	mu.Lock()
	defer mu.Unlock()
	if !deleted {
		t.Fatal("expected NEW deleted on rollback")
	}
	if got := priv.swapNewID(t); got != "" {
		t.Fatalf("swap_new_id=%q want cleared after rollback", got)
	}
	if got := priv.etag(t); got != "etag-dep_old" {
		t.Fatalf("private etag=%q want etag-dep_old — must not keep NEW etag after rollback", got)
	}
	if plan.ID.ValueString() == "dep_new" {
		t.Fatal("plan must not adopt NEW after rollback")
	}
}

func TestSwapDeployments_readyTimeoutKeepsSwapIDWhenCleanupFails(t *testing.T) {
	t.Parallel()

	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		// Destroy no longer clears traffic first; fail scale/drain GETs so
		// cleanup returns quickly and retains swap_new_id.
		http.Error(w, `{"message":"cleanup boom"}`, http.StatusInternalServerError)
	}))
	t.Cleanup(srv.Close)

	client := together.NewClient(option.WithBaseURL(srv.URL), option.WithAPIKey("test"))
	r := &Resource{client: &client}
	priv := &memPrivate{}
	_ = setSwapNewID(context.Background(), priv, "dep_new")
	_ = providerutil.SetPrivateEtag(context.Background(), priv, "etag-dep_old")

	state := swapTestModel("dep_old", "projects/p/models/old")
	plan := swapTestModel("dep_old", "projects/p/models/new")
	plan.ID = types.StringUnknown()

	ctx, cancel := context.WithTimeout(context.Background(), time.Millisecond)
	defer cancel()
	time.Sleep(2 * time.Millisecond)

	_, diags := r.swapDeployments(ctx, &plan, state, "primary", priv)
	if !diags.HasError() {
		t.Fatal("expected error")
	}
	if !strings.Contains(diagsErrors(diags), "swap_new_id retained") {
		t.Fatalf("expected retained swap_new_id message, got: %s", diagsErrors(diags))
	}
	if got := priv.swapNewID(t); got != "dep_new" {
		t.Fatalf("swap_new_id=%q want dep_new", got)
	}
	if got := priv.etag(t); got != "etag-dep_old" {
		t.Fatalf("private etag=%q want etag-dep_old while state stays on OLD", got)
	}
}

func TestSwapDeployments_successWritesNewEtag(t *testing.T) {
	t.Parallel()

	const newModel = "projects/p/models/new"
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		switch {
		case r.Method == http.MethodGet && strings.HasSuffix(r.URL.Path, "/deployments/dep_new"):
			_, _ = io.WriteString(w, deploymentBody("dep_new", "DEPLOYMENT_STATE_READY", newModel, 1, 1))
		case r.Method == http.MethodGet && strings.HasSuffix(r.URL.Path, "/deployments/dep_old"):
			_, _ = io.WriteString(w, deploymentBody("dep_old", "DEPLOYMENT_STATE_STOPPED", "projects/p/models/old", 0, 0))
		case r.Method == http.MethodGet && r.URL.Path == "/v2/projects/proj/endpoints/ep_1":
			_, _ = io.WriteString(w, endpointBody(`[{"deploymentId":"dep_new","weight":1}]`))
		case r.Method == http.MethodPatch || r.Method == http.MethodPut:
			if strings.Contains(r.URL.Path, "/deployments/dep_old") {
				_, _ = io.WriteString(w, deploymentBody("dep_old", "DEPLOYMENT_STATE_STOPPED", "projects/p/models/old", 0, 0))
				return
			}
			if r.URL.Path == "/v2/projects/proj/endpoints/ep_1" {
				_, _ = io.WriteString(w, endpointBody(`[{"deploymentId":"dep_new","weight":1}]`))
				return
			}
			http.Error(w, "unexpected patch", http.StatusBadRequest)
		case r.Method == http.MethodDelete && strings.HasSuffix(r.URL.Path, "/deployments/dep_old"):
			w.WriteHeader(http.StatusOK)
			_, _ = io.WriteString(w, `{"id":"dep_old"}`)
		default:
			t.Errorf("unexpected %s %s", r.Method, r.URL.Path)
			http.NotFound(w, r)
		}
	}))
	t.Cleanup(srv.Close)

	client := together.NewClient(option.WithBaseURL(srv.URL), option.WithAPIKey("test"))
	r := &Resource{client: &client}
	priv := &memPrivate{}
	_ = setSwapNewID(context.Background(), priv, "dep_new")
	_ = setSwapOldID(context.Background(), priv, "dep_old")
	_ = setNameSuffix(context.Background(), priv, "aabbccddee")
	_ = providerutil.SetPrivateEtag(context.Background(), priv, "etag-dep_old")

	state := swapTestModel("dep_old", "projects/p/models/old")
	plan := swapTestModel("dep_old", "projects/p/models/new")
	plan.ID = types.StringUnknown()

	_, diags := r.swapDeployments(context.Background(), &plan, state, "primary", priv)
	if diags.HasError() {
		t.Fatalf("swapDeployments: %v", diags)
	}
	if plan.ID.ValueString() != "dep_new" {
		t.Fatalf("plan.id=%q want dep_new", plan.ID.ValueString())
	}
	if got := priv.etag(t); got != "etag-dep_new" {
		t.Fatalf("private etag=%q want etag-dep_new after successful cutover", got)
	}
}

func TestSwapCleanupContextSurvivesCancel(t *testing.T) {
	t.Parallel()
	parent, cancel := context.WithCancel(context.Background())
	cancel()
	cleanupCtx, cleanupCancel := swapCleanupContext(parent)
	defer cleanupCancel()
	if err := cleanupCtx.Err(); err != nil {
		t.Fatalf("cleanup ctx already done: %v", err)
	}
	select {
	case <-cleanupCtx.Done():
		t.Fatal("cleanup ctx should not be cancelled yet")
	default:
	}
}

func TestApplyPendingSwapCleanupPlan_MarksIDUnknown(t *testing.T) {
	t.Parallel()
	plan := swapTestModel("dep_new", "projects/p/models/new")
	applyPendingSwapCleanupPlan(&plan)
	if !plan.ID.IsUnknown() {
		t.Fatalf("pending cleanup plan must mark id Unknown, got %v", plan.ID)
	}
}

func TestPendingSwapOldID(t *testing.T) {
	t.Parallel()
	if got := pendingSwapOldID("", "dep_a"); got != "" {
		t.Fatalf("empty old → %q", got)
	}
	if got := pendingSwapOldID("dep_a", "dep_a"); got != "" {
		t.Fatalf("old==state sticky → %q want empty", got)
	}
	if got := pendingSwapOldID("dep_old", "dep_new"); got != "dep_old" {
		t.Fatalf("distinct old → %q want dep_old", got)
	}
}

func TestReplacementMatchesPlan(t *testing.T) {
	t.Parallel()
	plan := swapTestModel("dep_x", "projects/p/models/new")
	dep := &together.EndpointDeployment{
		Model:  "projects/p/models/new",
		Config: "projects/p/configs/c",
		Placement: together.EndpointDeploymentPlacementUnion{
			Profile: "pp_1",
		},
	}
	if !replacementMatchesPlan(plan, dep) {
		t.Fatal("expected match")
	}
	dep.Model = "projects/p/models/other"
	if replacementMatchesPlan(plan, dep) {
		t.Fatal("model mismatch must not match")
	}
}

func TestSwapDeployments_createErrorClearsStickySwapOldID(t *testing.T) {
	t.Parallel()

	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method == http.MethodPost && strings.HasSuffix(r.URL.Path, "/deployments") {
			http.Error(w, `{"message":"invalid model"}`, http.StatusBadRequest)
			return
		}
		t.Errorf("unexpected %s %s", r.Method, r.URL.Path)
		http.NotFound(w, r)
	}))
	t.Cleanup(srv.Close)

	client := together.NewClient(option.WithBaseURL(srv.URL), option.WithAPIKey("test"))
	r := &Resource{client: &client}
	priv := &memPrivate{}
	_ = setNameSuffix(context.Background(), priv, "oldsuffix01")

	state := swapTestModel("dep_old", "projects/p/models/old")
	plan := swapTestModel("dep_old", "projects/p/models/bad")
	plan.ID = types.StringUnknown()

	_, diags := r.swapDeployments(context.Background(), &plan, state, "primary", priv)
	if !diags.HasError() {
		t.Fatal("expected create failure")
	}
	if got := priv.swapOldID(t); got != "" {
		t.Fatalf("swap_old_id=%q want cleared after create-time error", got)
	}
	if got := priv.swapNewID(t); got != "" {
		t.Fatalf("swap_new_id=%q want empty", got)
	}
}

func TestSwapDeployments_stickyOldIDEqualsStateDoesNotDestroyPrimary(t *testing.T) {
	t.Parallel()

	var deleted atomic.Value
	deleted.Store("")
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		switch {
		case r.Method == http.MethodPost && strings.HasSuffix(r.URL.Path, "/deployments"):
			t.Errorf("sticky swap_old_id==state.id must not start a new swap create")
			http.Error(w, `{"message":"no create"}`, http.StatusInternalServerError)
		case r.Method == http.MethodDelete:
			id := r.URL.Path[strings.LastIndex(r.URL.Path, "/")+1:]
			deleted.Store(id)
			t.Errorf("must not DELETE primary %q for sticky swap_old_id", id)
			http.Error(w, `{"message":"unexpected delete"}`, http.StatusInternalServerError)
		default:
			t.Errorf("unexpected %s %s", r.Method, r.URL.Path)
			http.NotFound(w, r)
		}
	}))
	t.Cleanup(srv.Close)

	client := together.NewClient(option.WithBaseURL(srv.URL), option.WithAPIKey("test"))
	r := &Resource{client: &client}
	priv := &memPrivate{}
	// Poison from a prior create failure: old id recorded, never cleared, equals state.
	_ = setSwapOldID(context.Background(), priv, "dep_old")

	state := swapTestModel("dep_old", "projects/p/models/old")
	plan := swapTestModel("dep_old", "projects/p/models/old") // no replace-forcing change

	_, diags := r.swapDeployments(context.Background(), &plan, state, "primary", priv)
	if diags.HasError() {
		t.Fatalf("swapDeployments: %v", diags)
	}
	if got := priv.swapOldID(t); got != "" {
		t.Fatalf("swap_old_id=%q want cleared sticky residue", got)
	}
	if id, _ := deleted.Load().(string); id != "" {
		t.Fatalf("deleted %q", id)
	}
}

func TestFinishSwapOldCleanup_PreservesPlanConfig(t *testing.T) {
	t.Parallel()

	var (
		mu      sync.Mutex
		deleted []string
	)
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		switch {
		case r.Method == http.MethodGet && strings.HasSuffix(r.URL.Path, "/deployments/dep_old"):
			_, _ = io.WriteString(w, deploymentBody("dep_old", "DEPLOYMENT_STATE_STOPPED", "projects/p/models/old", 0, 0))
		case r.Method == http.MethodGet && r.URL.Path == "/v2/projects/proj/endpoints/ep_1":
			_, _ = io.WriteString(w, endpointBody(`[{"deploymentId":"dep_new","weight":1}]`))
		case r.Method == http.MethodPatch || r.Method == http.MethodPut:
			if strings.Contains(r.URL.Path, "/deployments/dep_old") {
				_, _ = io.WriteString(w, deploymentBody("dep_old", "DEPLOYMENT_STATE_STOPPED", "projects/p/models/old", 0, 0))
				return
			}
			t.Errorf("unexpected mutate %s %s", r.Method, r.URL.Path)
			http.Error(w, "no", http.StatusBadRequest)
		case r.Method == http.MethodDelete && strings.HasSuffix(r.URL.Path, "/deployments/dep_old"):
			mu.Lock()
			deleted = append(deleted, "dep_old")
			mu.Unlock()
			w.WriteHeader(http.StatusOK)
			_, _ = io.WriteString(w, `{"id":"dep_old"}`)
		default:
			t.Errorf("unexpected %s %s", r.Method, r.URL.Path)
			http.NotFound(w, r)
		}
	}))
	t.Cleanup(srv.Close)

	client := together.NewClient(option.WithBaseURL(srv.URL), option.WithAPIKey("test"))
	r := &Resource{client: &client}
	priv := &memPrivate{}
	_ = setSwapNewID(context.Background(), priv, "dep_new")
	_ = setSwapOldID(context.Background(), priv, "dep_old")
	_ = setNameSuffix(context.Background(), priv, "aabbccddee")

	state := swapTestModel("dep_new", "projects/p/models/new")
	plan := swapTestModel("dep_new", "projects/p/models/new")
	plan.ID = types.StringUnknown()
	// Same-apply in-place change that must survive cleanup (not overwritten by state).
	plan.Autoscaling = &AutoscalingModel{
		MinReplicas:     types.Int64Value(1),
		MaxReplicas:     types.Int64Value(4),
		ScaleDownWindow: types.StringValue("5m"),
		ScalingMetrics:  types.ListNull(scalingMetricObjectType()),
		ScaleUp:         types.ObjectNull(scalingRulesAttrTypes()),
		ScaleDown:       types.ObjectNull(scalingRulesAttrTypes()),
	}

	_, diags := r.finishSwapOldCleanup(context.Background(), &plan, state, priv, "dep_old")
	if diags.HasError() {
		t.Fatalf("finishSwapOldCleanup: %v", diags)
	}
	if plan.ID.ValueString() != "dep_new" {
		t.Fatalf("plan.id=%q want dep_new", plan.ID.ValueString())
	}
	if plan.Autoscaling == nil || plan.Autoscaling.MaxReplicas.ValueInt64() != 4 {
		t.Fatalf("plan max_replicas lost after cleanup: %+v", plan.Autoscaling)
	}
	if got := priv.swapOldID(t); got != "" {
		t.Fatalf("swap_old_id=%q want cleared", got)
	}
	mu.Lock()
	defer mu.Unlock()
	if len(deleted) != 1 || deleted[0] != "dep_old" {
		t.Fatalf("deleted=%v want [dep_old]", deleted)
	}
}

func TestSwapDeployments_resumeMismatchedModelDiscardsAndRecreates(t *testing.T) {
	t.Parallel()

	const (
		staleModel = "projects/p/models/stale"
		wantModel  = "projects/p/models/new"
	)
	var (
		mu        sync.Mutex
		deleted   []string
		created   int
		postedModel string
	)
	var staleGETs atomic.Int64
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		switch {
		case r.Method == http.MethodGet && strings.HasSuffix(r.URL.Path, "/deployments/dep_stale"):
			// First GET is the match probe (model still staleModel). Later GETs
			// are destroy drain — already stopped so waitUntilDrained finishes.
			n := staleGETs.Add(1)
			if n == 1 {
				_, _ = io.WriteString(w, deploymentBody("dep_stale", "DEPLOYMENT_STATE_READY", staleModel, 1, 1))
				return
			}
			_, _ = io.WriteString(w, deploymentBody("dep_stale", "DEPLOYMENT_STATE_STOPPED", staleModel, 0, 0))
		case r.Method == http.MethodGet && strings.HasSuffix(r.URL.Path, "/deployments/dep_fresh"):
			_, _ = io.WriteString(w, deploymentBody("dep_fresh", "DEPLOYMENT_STATE_READY", wantModel, 1, 1))
		case r.Method == http.MethodGet && strings.HasSuffix(r.URL.Path, "/deployments/dep_old"):
			_, _ = io.WriteString(w, deploymentBody("dep_old", "DEPLOYMENT_STATE_STOPPED", "projects/p/models/old", 0, 0))
		case r.Method == http.MethodGet && r.URL.Path == "/v2/projects/proj/endpoints/ep_1":
			_, _ = io.WriteString(w, endpointBody(`[{"deploymentId":"dep_old","weight":1}]`))
		case r.Method == http.MethodPost && strings.HasSuffix(r.URL.Path, "/deployments"):
			body, _ := io.ReadAll(r.Body)
			mu.Lock()
			created++
			postedModel = ""
			if strings.Contains(string(body), wantModel) {
				postedModel = wantModel
			}
			mu.Unlock()
			_, _ = io.WriteString(w, deploymentBody("dep_fresh", "DEPLOYMENT_STATE_PENDING", wantModel, 1, 1))
		case r.Method == http.MethodPatch || r.Method == http.MethodPut:
			if strings.Contains(r.URL.Path, "/deployments/dep_stale") {
				_, _ = io.WriteString(w, deploymentBody("dep_stale", "DEPLOYMENT_STATE_STOPPED", staleModel, 0, 0))
				return
			}
			if strings.Contains(r.URL.Path, "/deployments/dep_old") {
				_, _ = io.WriteString(w, deploymentBody("dep_old", "DEPLOYMENT_STATE_STOPPED", "projects/p/models/old", 0, 0))
				return
			}
			if r.URL.Path == "/v2/projects/proj/endpoints/ep_1" {
				_, _ = io.WriteString(w, endpointBody(`[{"deploymentId":"dep_fresh","weight":1}]`))
				return
			}
			http.Error(w, "unexpected patch", http.StatusBadRequest)
		case r.Method == http.MethodDelete && strings.HasSuffix(r.URL.Path, "/deployments/dep_stale"):
			mu.Lock()
			deleted = append(deleted, "dep_stale")
			mu.Unlock()
			w.WriteHeader(http.StatusOK)
			_, _ = io.WriteString(w, `{"id":"dep_stale"}`)
		case r.Method == http.MethodDelete && strings.HasSuffix(r.URL.Path, "/deployments/dep_old"):
			mu.Lock()
			deleted = append(deleted, "dep_old")
			mu.Unlock()
			w.WriteHeader(http.StatusOK)
			_, _ = io.WriteString(w, `{"id":"dep_old"}`)
		default:
			t.Errorf("unexpected %s %s", r.Method, r.URL.Path)
			http.NotFound(w, r)
		}
	}))
	t.Cleanup(srv.Close)

	client := together.NewClient(option.WithBaseURL(srv.URL), option.WithAPIKey("test"))
	r := &Resource{client: &client}
	priv := &memPrivate{}
	_ = setSwapNewID(context.Background(), priv, "dep_stale")
	_ = setSwapOldID(context.Background(), priv, "dep_old")
	_ = setNameSuffix(context.Background(), priv, "aabbccddee")

	state := swapTestModel("dep_old", "projects/p/models/old")
	plan := swapTestModel("dep_old", wantModel)
	plan.ID = types.StringUnknown()

	_, diags := r.swapDeployments(context.Background(), &plan, state, "primary", priv)
	if diags.HasError() {
		t.Fatalf("swapDeployments: %v", diags)
	}
	if plan.ID.ValueString() != "dep_fresh" {
		t.Fatalf("plan.id=%q want dep_fresh after discard+recreate", plan.ID.ValueString())
	}
	mu.Lock()
	defer mu.Unlock()
	if created != 1 {
		t.Fatalf("created=%d want 1 fresh POST", created)
	}
	if postedModel != wantModel {
		t.Fatalf("posted model=%q want %q", postedModel, wantModel)
	}
	if len(deleted) != 2 || deleted[0] != "dep_stale" || deleted[1] != "dep_old" {
		t.Fatalf("deleted=%v want [dep_stale dep_old]", deleted)
	}
	if got := priv.swapNewID(t); got != "" {
		t.Fatalf("swap_new_id=%q want cleared", got)
	}
}

func TestSwapDeployments_resumeAbandonedReplacementDiscardsAndRecreates(t *testing.T) {
	t.Parallel()

	const (
		wantModel  = "projects/p/models/new"
		staleModel = wantModel // same model: only the stopped state makes it stale
	)
	var (
		mu          sync.Mutex
		deleted     []string
		created     int
		postedModel string
	)
	var staleGETs atomic.Int64
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		switch {
		case r.Method == http.MethodGet && strings.HasSuffix(r.URL.Path, "/deployments/dep_stale"):
			// First GET is the match probe: model matches the plan, but a failed
			// cleanup left it STOPPING at 0/0, so it can never reach READY. Later
			// GETs are destroy drain — stopped so waitUntilDrained finishes.
			n := staleGETs.Add(1)
			if n == 1 {
				_, _ = io.WriteString(w, deploymentBody("dep_stale", "DEPLOYMENT_STATE_STOPPING", staleModel, 0, 0))
				return
			}
			_, _ = io.WriteString(w, deploymentBody("dep_stale", "DEPLOYMENT_STATE_STOPPED", staleModel, 0, 0))
		case r.Method == http.MethodGet && strings.HasSuffix(r.URL.Path, "/deployments/dep_fresh"):
			_, _ = io.WriteString(w, deploymentBody("dep_fresh", "DEPLOYMENT_STATE_READY", wantModel, 1, 1))
		case r.Method == http.MethodGet && strings.HasSuffix(r.URL.Path, "/deployments/dep_old"):
			_, _ = io.WriteString(w, deploymentBody("dep_old", "DEPLOYMENT_STATE_STOPPED", "projects/p/models/old", 0, 0))
		case r.Method == http.MethodGet && r.URL.Path == "/v2/projects/proj/endpoints/ep_1":
			_, _ = io.WriteString(w, endpointBody(`[{"deploymentId":"dep_old","weight":1}]`))
		case r.Method == http.MethodPost && strings.HasSuffix(r.URL.Path, "/deployments"):
			body, _ := io.ReadAll(r.Body)
			mu.Lock()
			created++
			postedModel = ""
			if strings.Contains(string(body), wantModel) {
				postedModel = wantModel
			}
			mu.Unlock()
			_, _ = io.WriteString(w, deploymentBody("dep_fresh", "DEPLOYMENT_STATE_PENDING", wantModel, 1, 1))
		case r.Method == http.MethodPatch || r.Method == http.MethodPut:
			if strings.Contains(r.URL.Path, "/deployments/dep_stale") {
				_, _ = io.WriteString(w, deploymentBody("dep_stale", "DEPLOYMENT_STATE_STOPPED", staleModel, 0, 0))
				return
			}
			if strings.Contains(r.URL.Path, "/deployments/dep_old") {
				_, _ = io.WriteString(w, deploymentBody("dep_old", "DEPLOYMENT_STATE_STOPPED", "projects/p/models/old", 0, 0))
				return
			}
			if r.URL.Path == "/v2/projects/proj/endpoints/ep_1" {
				_, _ = io.WriteString(w, endpointBody(`[{"deploymentId":"dep_fresh","weight":1}]`))
				return
			}
			http.Error(w, "unexpected patch", http.StatusBadRequest)
		case r.Method == http.MethodDelete && strings.HasSuffix(r.URL.Path, "/deployments/dep_stale"):
			mu.Lock()
			deleted = append(deleted, "dep_stale")
			mu.Unlock()
			w.WriteHeader(http.StatusOK)
			_, _ = io.WriteString(w, `{"id":"dep_stale"}`)
		case r.Method == http.MethodDelete && strings.HasSuffix(r.URL.Path, "/deployments/dep_old"):
			mu.Lock()
			deleted = append(deleted, "dep_old")
			mu.Unlock()
			w.WriteHeader(http.StatusOK)
			_, _ = io.WriteString(w, `{"id":"dep_old"}`)
		default:
			t.Errorf("unexpected %s %s", r.Method, r.URL.Path)
			http.NotFound(w, r)
		}
	}))
	t.Cleanup(srv.Close)

	client := together.NewClient(option.WithBaseURL(srv.URL), option.WithAPIKey("test"))
	r := &Resource{client: &client}
	priv := &memPrivate{}
	_ = setSwapNewID(context.Background(), priv, "dep_stale")
	_ = setSwapOldID(context.Background(), priv, "dep_old")
	_ = setNameSuffix(context.Background(), priv, "aabbccddee")

	state := swapTestModel("dep_old", "projects/p/models/old")
	plan := swapTestModel("dep_old", wantModel)
	plan.ID = types.StringUnknown()

	_, diags := r.swapDeployments(context.Background(), &plan, state, "primary", priv)
	if diags.HasError() {
		t.Fatalf("swapDeployments: %v", diags)
	}
	if plan.ID.ValueString() != "dep_fresh" {
		t.Fatalf("plan.id=%q want dep_fresh after discard+recreate", plan.ID.ValueString())
	}
	mu.Lock()
	defer mu.Unlock()
	if created != 1 {
		t.Fatalf("created=%d want 1 fresh POST", created)
	}
	if postedModel != wantModel {
		t.Fatalf("posted model=%q want %q", postedModel, wantModel)
	}
	if len(deleted) != 2 || deleted[0] != "dep_stale" || deleted[1] != "dep_old" {
		t.Fatalf("deleted=%v want [dep_stale dep_old]", deleted)
	}
	if got := priv.swapNewID(t); got != "" {
		t.Fatalf("swap_new_id=%q want cleared", got)
	}
}

func TestCollectDestroyTargets_SidesBeforePrimary(t *testing.T) {
	t.Parallel()

	priv := &memPrivate{}
	_ = setSwapOldID(context.Background(), priv, "dep_old")
	_ = setSwapNewID(context.Background(), priv, "dep_orphan")
	state := swapTestModel("dep_primary", "projects/p/models/x")

	targets, diags := collectDestroyTargets(context.Background(), state, priv)
	if diags.HasError() {
		t.Fatalf("collectDestroyTargets: %v", diags)
	}
	want := []string{"dep_old", "dep_orphan", "dep_primary"}
	if len(targets) != len(want) {
		t.Fatalf("targets=%v want %v", targetIDs(targets), want)
	}
	for i, id := range want {
		if targets[i].ID.ValueString() != id {
			t.Fatalf("targets[%d]=%q want %q (full=%v)", i, targets[i].ID.ValueString(), id, targetIDs(targets))
		}
	}
}

func targetIDs(targets []Model) []string {
	out := make([]string, len(targets))
	for i, t := range targets {
		out[i] = t.ID.ValueString()
	}
	return out
}

func diagsErrors(d diag.Diagnostics) string {
	var b strings.Builder
	for _, item := range d {
		if item.Severity() == diag.SeverityError {
			fmt.Fprintf(&b, "%s: %s\n", item.Summary(), item.Detail())
		}
	}
	return b.String()
}
