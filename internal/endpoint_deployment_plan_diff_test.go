package internal_test

import (
	"context"
	"fmt"
	"math/big"
	"strings"
	"testing"

	"github.com/hashicorp/terraform-plugin-framework/providerserver"
	"github.com/hashicorp/terraform-plugin-go/tfprotov6"
	"github.com/hashicorp/terraform-plugin-go/tftypes"
	"github.com/togethercomputer/terraform-provider-together/internal"
)

// Pure computed attrs that must never show a plan diff, including when
// autoscaling or model/config/placement updates force an in-place mutation
// or zero-downtime swap. id may be unknown on swap; name may be unknown
// only when config omits it.
var pureComputedPlanAttrs = []string{
	"created_at",
	"hardware",
	"desired_replicas",
	"ready_replicas",
	"status_message",
	"status_state",
	"traffic_mode",
	"updated_at",
}

func TestPlanResourceChange_PureComputedNoDiff(t *testing.T) {
	t.Parallel()

	ctx := context.Background()
	server, err := providerserver.NewProtocol6WithError(internal.NewProvider("test")())()
	if err != nil {
		t.Fatalf("NewProtocol6WithError: %v", err)
	}
	schemaResp, err := server.GetProviderSchema(ctx, &tfprotov6.GetProviderSchemaRequest{})
	if err != nil {
		t.Fatalf("GetProviderSchema: %v", err)
	}
	rs := schemaResp.ResourceSchemas["tg_endpoint_deployment"]
	if rs == nil {
		t.Fatal("missing tg_endpoint_deployment schema")
	}
	typ := rs.ValueType()

	prior := deploymentPlanObject(t, typ, deploymentPlanSpec{
		name:            "primary",
		model:           "projects/p/models/m",
		config:          "projects/p/configs/c",
		minReplicas:     1,
		maxReplicas:     1,
		trafficWeight:   1,
		hardware:        "2x_nvidia_h100_80gb_sxm",
		trafficMode:     "TRAFFIC_MODE_LIVE",
		statusState:     "DEPLOYMENT_STATE_READY",
		statusMessage:   "ok",
		readyReplicas:   1,
		desiredReplicas: 1,
		createdAt:       "2026-01-01T00:00:00Z",
		updatedAt:       "2026-01-02T00:00:00Z",
		id:              "dep_1",
	})

	t.Run("autoscaling", func(t *testing.T) {
		t.Parallel()
		cfg := deploymentPlanObject(t, typ, deploymentPlanSpec{
			name: "primary", model: "projects/p/models/m", config: "projects/p/configs/c",
			minReplicas: 2, maxReplicas: 4, trafficWeight: 1,
			configuredOnly: true,
		})
		// Terraform merges non-null config onto prior, so unchanged computed
		// children (windows) arrive as prior values, not null.
		proposed := withAutoscalingMinMax(t, prior, 2, 4)
		// A drifted known computed value must still pin prior state.
		proposed = copyWith(t, proposed, map[string]tftypes.Value{
			"hardware":         tftypes.NewValue(tftypes.String, "drift-hw"),
			"desired_replicas": tftypes.NewValue(tftypes.Number, 9),
			"updated_at":       tftypes.NewValue(tftypes.String, "2099-01-01T00:00:00Z"),
			"status_state":     tftypes.NewValue(tftypes.String, "DEPLOYMENT_STATE_SCALING"),
		})
		planned := planDeployment(t, server, typ, prior, proposed, cfg)
		assertPureComputedPinned(t, prior, planned)
		assertKnownEqual(t, planned, "id", "dep_1")
		if n := numAttr(t, nestedAttr(t, planned, "autoscaling"), "min_replicas"); n != "2" {
			t.Fatalf("autoscaling.min_replicas config diff must stay visible, got %s", n)
		}
		assertAutoscalingChildrenPinned(t, prior, planned)
		assertOnlyDiffs(t, prior, planned, "autoscaling")
	})

	t.Run("autoscaling_null_proposed_computed", func(t *testing.T) {
		t.Parallel()
		cfg := deploymentPlanObject(t, typ, deploymentPlanSpec{
			name: "primary", model: "projects/p/models/m", config: "projects/p/configs/c",
			minReplicas: 2, maxReplicas: 4, trafficWeight: 1,
			configuredOnly: true,
		})
		proposed := withAutoscalingMinMax(t, prior, 2, 4)
		nulls := map[string]tftypes.Value{}
		for _, name := range pureComputedPlanAttrs {
			nulls[name] = tftypes.NewValue(attrType(t, typ, name), nil)
		}
		proposed = copyWith(t, proposed, nulls)
		planned := planDeployment(t, server, typ, prior, proposed, cfg)
		assertPureComputedPinned(t, prior, planned)
		assertKnownEqual(t, planned, "id", "dep_1")
		assertAutoscalingChildrenPinned(t, prior, planned)
		assertOnlyDiffs(t, prior, planned, "autoscaling")
	})

	t.Run("model_swap_named", func(t *testing.T) {
		t.Parallel()
		cfg := deploymentPlanObject(t, typ, deploymentPlanSpec{
			name: "primary", model: "projects/p/models/new", config: "projects/p/configs/c",
			minReplicas: 1, maxReplicas: 1, trafficWeight: 1,
			configuredOnly: true,
		})
		proposed := copyWith(t, prior, map[string]tftypes.Value{
			"model": tftypes.NewValue(tftypes.String, "projects/p/models/new"),
		})
		for _, name := range pureComputedPlanAttrs {
			proposed = copyWith(t, proposed, map[string]tftypes.Value{
				name: tftypes.NewValue(attrType(t, typ, name), tftypes.UnknownValue),
			})
		}
		planned := planDeployment(t, server, typ, prior, proposed, cfg)
		assertPureComputedPinned(t, prior, planned)
		if id := attrOf(t, planned, "id"); id.IsKnown() {
			t.Fatalf("named model swap may mark id unknown, got known %s", id)
		}
		assertKnownEqual(t, planned, "model", "projects/p/models/new")
		assertKnownEqual(t, planned, "name", "primary")
		assertOnlyDiffs(t, prior, planned, "model", "id")
	})

	t.Run("model_swap_omitted_name", func(t *testing.T) {
		t.Parallel()
		priorOmitted := copyWith(t, prior, map[string]tftypes.Value{
			"name": tftypes.NewValue(tftypes.String, "td-a1b2c3d4e5"),
		})
		cfg := deploymentPlanObject(t, typ, deploymentPlanSpec{
			model: "projects/p/models/new", config: "projects/p/configs/c",
			minReplicas: 1, maxReplicas: 1, trafficWeight: 1,
			configuredOnly: true,
		})
		proposed := copyWith(t, priorOmitted, map[string]tftypes.Value{
			"model": tftypes.NewValue(tftypes.String, "projects/p/models/new"),
		})
		planned := planDeployment(t, server, typ, priorOmitted, proposed, cfg)
		assertPureComputedPinned(t, priorOmitted, planned)
		if id := attrOf(t, planned, "id"); id.IsKnown() {
			t.Fatalf("omitted-name swap may mark id unknown, got known %s", id)
		}
		if name := attrOf(t, planned, "name"); name.IsKnown() {
			t.Fatalf("omitted-name swap plans name unknown until suffix alloc, got %s", name)
		}
		assertKnownEqual(t, planned, "model", "projects/p/models/new")
		assertOnlyDiffs(t, priorOmitted, planned, "model", "id", "name")
	})

	t.Run("traffic_weight", func(t *testing.T) {
		t.Parallel()
		cfg := deploymentPlanObject(t, typ, deploymentPlanSpec{
			name: "primary", model: "projects/p/models/m", config: "projects/p/configs/c",
			minReplicas: 1, maxReplicas: 1, trafficWeight: 0,
			configuredOnly: true,
		})
		proposed := copyWith(t, prior, map[string]tftypes.Value{
			"traffic_weight": tftypes.NewValue(tftypes.Number, 0),
		})
		planned := planDeployment(t, server, typ, prior, proposed, cfg)
		assertPureComputedPinned(t, prior, planned)
		assertKnownEqual(t, planned, "id", "dep_1")
		assertKnownEqual(t, planned, "name", "primary")
		if n := numAttr(t, planned, "traffic_weight"); n != "0" {
			t.Fatalf("traffic_weight config diff must stay visible, got %s", n)
		}
		assertOnlyDiffs(t, prior, planned, "traffic_weight")
	})

	t.Run("config_swap", func(t *testing.T) {
		t.Parallel()
		cfg := deploymentPlanObject(t, typ, deploymentPlanSpec{
			name: "primary", model: "projects/p/models/m", config: "projects/p/configs/c2",
			minReplicas: 1, maxReplicas: 1, trafficWeight: 1,
			configuredOnly: true,
		})
		proposed := copyWith(t, prior, map[string]tftypes.Value{
			"config": tftypes.NewValue(tftypes.String, "projects/p/configs/c2"),
		})
		planned := planDeployment(t, server, typ, prior, proposed, cfg)
		assertPureComputedPinned(t, prior, planned)
		assertKnownEqual(t, planned, "config", "projects/p/configs/c2")
		assertOnlyDiffs(t, prior, planned, "config", "id")
	})
}

type deploymentPlanSpec struct {
	name, model, config            string
	minReplicas, maxReplicas       int
	trafficWeight                  int
	hardware, trafficMode          string
	statusState, statusMessage     string
	readyReplicas, desiredReplicas int
	createdAt, updatedAt, id       string
	configuredOnly                 bool
}

func deploymentPlanObject(t *testing.T, typ tftypes.Type, spec deploymentPlanSpec) tftypes.Value {
	t.Helper()
	obj, ok := typ.(tftypes.Object)
	if !ok {
		t.Fatalf("resource type %T, want object", typ)
	}
	vals := map[string]tftypes.Value{}
	for name, at := range obj.AttributeTypes {
		vals[name] = tftypes.NewValue(at, nil)
	}
	setStr := func(name, v string) {
		if v == "" {
			return
		}
		vals[name] = tftypes.NewValue(tftypes.String, v)
	}
	setStr("endpoint_id", "ep_1")
	setStr("name", spec.name)
	setStr("model", spec.model)
	setStr("config", spec.config)
	vals["traffic_weight"] = tftypes.NewValue(tftypes.Number, spec.trafficWeight)
	vals["wait_for_ready"] = tftypes.NewValue(tftypes.Bool, false)
	vals["autoscaling"] = autoscalingValue(t, obj.AttributeTypes["autoscaling"], spec.minReplicas, spec.maxReplicas, false)
	if !spec.configuredOnly {
		setStr("id", spec.id)
		setStr("hardware", spec.hardware)
		setStr("traffic_mode", spec.trafficMode)
		setStr("status_state", spec.statusState)
		setStr("status_message", spec.statusMessage)
		setStr("created_at", spec.createdAt)
		setStr("updated_at", spec.updatedAt)
		vals["ready_replicas"] = tftypes.NewValue(tftypes.Number, spec.readyReplicas)
		vals["desired_replicas"] = tftypes.NewValue(tftypes.Number, spec.desiredReplicas)
		// Optional+computed config attrs the API fills. Omitted from config,
		// so a plan must keep these rather than flipping them to unknown.
		vals["inactive_timeout"] = tftypes.NewValue(tftypes.Number, 60)
		vals["max_concurrent_requests_per_replica"] = tftypes.NewValue(tftypes.String, "8")
	}
	return tftypes.NewValue(obj, vals)
}

func withAutoscalingMinMax(t *testing.T, prior tftypes.Value, minR, maxR int) tftypes.Value {
	t.Helper()
	as := copyWith(t, attrOf(t, prior, "autoscaling"), map[string]tftypes.Value{
		"min_replicas": tftypes.NewValue(tftypes.Number, minR),
		"max_replicas": tftypes.NewValue(tftypes.Number, maxR),
	})
	return copyWith(t, prior, map[string]tftypes.Value{"autoscaling": as})
}

func autoscalingValue(t *testing.T, typ tftypes.Type, minR, maxR int, configLike bool) tftypes.Value {
	t.Helper()
	obj, ok := typ.(tftypes.Object)
	if !ok {
		t.Fatalf("autoscaling type %T, want object", typ)
	}
	vals := map[string]tftypes.Value{}
	for name, at := range obj.AttributeTypes {
		vals[name] = tftypes.NewValue(at, nil)
	}
	vals["min_replicas"] = tftypes.NewValue(tftypes.Number, minR)
	vals["max_replicas"] = tftypes.NewValue(tftypes.Number, maxR)
	if !configLike {
		vals["scale_up_window"] = tftypes.NewValue(tftypes.String, "0s")
		vals["scale_down_window"] = tftypes.NewValue(tftypes.String, "5m")
	}
	return tftypes.NewValue(obj, vals)
}

func planDeployment(t *testing.T, server tfprotov6.ProviderServer, typ tftypes.Type, prior, proposed, config tftypes.Value) tftypes.Value {
	t.Helper()
	ctx := context.Background()
	priorDV, err := tfprotov6.NewDynamicValue(typ, prior)
	if err != nil {
		t.Fatalf("prior dynamic: %v", err)
	}
	propDV, err := tfprotov6.NewDynamicValue(typ, proposed)
	if err != nil {
		t.Fatalf("proposed dynamic: %v", err)
	}
	cfgDV, err := tfprotov6.NewDynamicValue(typ, config)
	if err != nil {
		t.Fatalf("config dynamic: %v", err)
	}
	resp, err := server.PlanResourceChange(ctx, &tfprotov6.PlanResourceChangeRequest{
		TypeName:         "tg_endpoint_deployment",
		PriorState:       &priorDV,
		ProposedNewState: &propDV,
		Config:           &cfgDV,
	})
	if err != nil {
		t.Fatalf("PlanResourceChange: %v", err)
	}
	var errs []string
	for _, d := range resp.Diagnostics {
		if d != nil && d.Severity == tfprotov6.DiagnosticSeverityError {
			errs = append(errs, d.Summary+": "+d.Detail)
		}
	}
	if len(errs) > 0 {
		t.Fatalf("PlanResourceChange errors: %s", strings.Join(errs, " | "))
	}
	if resp.PlannedState == nil {
		t.Fatal("nil planned state")
	}
	planned, err := resp.PlannedState.Unmarshal(typ)
	if err != nil {
		t.Fatalf("unmarshal planned: %v", err)
	}
	return planned
}

func assertPureComputedPinned(t *testing.T, prior, planned tftypes.Value) {
	t.Helper()
	var leaks []string
	for _, name := range pureComputedPlanAttrs {
		got := attrOf(t, planned, name)
		want := attrOf(t, prior, name)
		if !got.IsKnown() || got.IsNull() || !got.Equal(want) {
			leaks = append(leaks, fmt.Sprintf("%s plan=%s state=%s", name, got, want))
		}
	}
	if len(leaks) > 0 {
		t.Fatalf("pure computed leaked into plan:\n%s\nother diffs:\n%s", strings.Join(leaks, "\n"), strings.Join(otherDiffs(t, prior, planned), "\n"))
	}
}

func assertOnlyDiffs(t *testing.T, prior, planned tftypes.Value, allow ...string) {
	t.Helper()
	allowed := map[string]bool{}
	for _, n := range allow {
		allowed[n] = true
	}
	var extra []string
	for _, d := range otherDiffs(t, prior, planned) {
		name := d
		if i := strings.IndexByte(d, ' '); i > 0 {
			name = d[:i]
		}
		if allowed[name] {
			continue
		}
		extra = append(extra, d)
	}
	if len(extra) > 0 {
		t.Fatalf("unexpected plan diffs:\n%s", strings.Join(extra, "\n"))
	}
}

func assertAutoscalingChildrenPinned(t *testing.T, prior, planned tftypes.Value) {
	t.Helper()
	for _, name := range []string{
		"scale_up_window", "scale_down_window", "scale_to_zero_window",
		"scaling_metrics", "scale_up", "scale_down",
	} {
		got := attrOf(t, nestedAttr(t, planned, "autoscaling"), name)
		want := attrOf(t, nestedAttr(t, prior, "autoscaling"), name)
		if !got.Equal(want) || !got.IsKnown() {
			t.Fatalf("autoscaling.%s leaked: plan=%s state=%s", name, got, want)
		}
	}
}

func otherDiffs(t *testing.T, prior, planned tftypes.Value) []string {
	t.Helper()
	var pm, gm map[string]tftypes.Value
	if err := prior.As(&pm); err != nil {
		t.Fatalf("prior as: %v", err)
	}
	if err := planned.As(&gm); err != nil {
		t.Fatalf("planned as: %v", err)
	}
	skip := map[string]bool{}
	for _, n := range pureComputedPlanAttrs {
		skip[n] = true
	}
	var out []string
	for name, pv := range pm {
		if skip[name] {
			continue
		}
		gv := gm[name]
		if gv.Equal(pv) {
			continue
		}
		out = append(out, fmt.Sprintf("%s plan=%s state=%s", name, gv, pv))
	}
	return out
}

func assertKnownEqual(t *testing.T, obj tftypes.Value, name, want string) {
	t.Helper()
	got := attrOf(t, obj, name)
	if !got.IsKnown() || got.IsNull() {
		t.Fatalf("%s want %q, got %s", name, want, got)
	}
	var s string
	if err := got.As(&s); err != nil {
		t.Fatalf("%s as string: %v (%s)", name, err, got)
	}
	if s != want {
		t.Fatalf("%s = %q, want %q", name, s, want)
	}
}

func attrOf(t *testing.T, obj tftypes.Value, name string) tftypes.Value {
	t.Helper()
	var m map[string]tftypes.Value
	if err := obj.As(&m); err != nil {
		t.Fatalf("object as map: %v", err)
	}
	v, ok := m[name]
	if !ok {
		t.Fatalf("missing attr %s", name)
	}
	return v
}

func nestedAttr(t *testing.T, obj tftypes.Value, name string) tftypes.Value {
	t.Helper()
	return attrOf(t, obj, name)
}

func numAttr(t *testing.T, obj tftypes.Value, name string) string {
	t.Helper()
	v := attrOf(t, obj, name)
	if !v.IsKnown() || v.IsNull() {
		return v.String()
	}
	n := big.NewFloat(0)
	if err := v.As(&n); err != nil {
		t.Fatalf("%s as number: %v", name, err)
	}
	return n.Text('f', -1)
}

func attrType(t *testing.T, typ tftypes.Type, name string) tftypes.Type {
	t.Helper()
	obj, ok := typ.(tftypes.Object)
	if !ok {
		t.Fatalf("type %T", typ)
	}
	at, ok := obj.AttributeTypes[name]
	if !ok {
		t.Fatalf("no attr type %s", name)
	}
	return at
}

func copyWith(t *testing.T, obj tftypes.Value, sets map[string]tftypes.Value) tftypes.Value {
	t.Helper()
	var m map[string]tftypes.Value
	if err := obj.As(&m); err != nil {
		t.Fatalf("copy as: %v", err)
	}
	// As shares the value's map; mutating it corrupts prior/proposed across cases.
	out := make(map[string]tftypes.Value, len(m))
	for k, v := range m {
		out[k] = v
	}
	for k, v := range sets {
		out[k] = v
	}
	return tftypes.NewValue(obj.Type(), out)
}
