package endpoint

import (
	"context"
	"encoding/json"
	"testing"

	"github.com/hashicorp/terraform-plugin-framework/attr"
	"github.com/hashicorp/terraform-plugin-framework/types"
	"github.com/togethercomputer/terraform-provider-together/internal/cidrtypes"
	"github.com/togethercomputer/together-go"
)

func TestFlattenIPAllowlist_preferConfiguredBareIP(t *testing.T) {
	t.Parallel()
	ctx := context.Background()

	prior, diags := types.ListValue(cidrtypes.CIDRType{}, []attr.Value{
		cidrtypes.NewCIDRValue("203.0.113.7"),
		cidrtypes.NewCIDRValue("2001:db8::1"),
	})
	if diags.HasError() {
		t.Fatalf("prior: %v", diags)
	}

	ep := endpointWithIPAllowlist(t, []string{"203.0.113.7/32", "2001:db8::1/128"})
	got := flattenIPAllowlist(ctx, ep, prior)

	var strs []string
	if diags := got.ElementsAs(ctx, &strs, false); diags.HasError() {
		t.Fatalf("elements: %v", diags)
	}
	if len(strs) != 2 || strs[0] != "203.0.113.7" || strs[1] != "2001:db8::1" {
		t.Fatalf("apply/refresh must PreferConfigured bare forms, got %#v", strs)
	}
}

func TestFlattenIPAllowlist_unequalPrefixTakesAPI(t *testing.T) {
	t.Parallel()
	ctx := context.Background()

	prior, diags := types.ListValue(cidrtypes.CIDRType{}, []attr.Value{
		cidrtypes.NewCIDRValue("203.0.113.7"),
	})
	if diags.HasError() {
		t.Fatalf("prior: %v", diags)
	}

	ep := endpointWithIPAllowlist(t, []string{"203.0.113.8/32"})
	got := flattenIPAllowlist(ctx, ep, prior)

	var strs []string
	if diags := got.ElementsAs(ctx, &strs, false); diags.HasError() {
		t.Fatalf("elements: %v", diags)
	}
	if len(strs) != 1 || strs[0] != "203.0.113.8/32" {
		t.Fatalf("different membership must surface API, got %#v", strs)
	}
}

func TestFlattenEndpoint_ipAllowlistNoInconsistentResult(t *testing.T) {
	t.Parallel()
	ctx := context.Background()

	planAllow, diags := types.ListValue(cidrtypes.CIDRType{}, []attr.Value{
		cidrtypes.NewCIDRValue("203.0.113.7"),
	})
	if diags.HasError() {
		t.Fatalf("planAllow: %v", diags)
	}
	data := &Model{
		Name:        types.StringValue("demo"),
		IPAllowlist: planAllow,
	}
	ep := endpointWithIPAllowlist(t, []string{"203.0.113.7/32"})
	ep.ID = "ep_1"
	ep.ProjectID = "proj_1"
	ep.Name = "proj/demo"
	ep.Etag = "etag-1"

	_ = flattenEndpoint(ctx, ep, data)

	var strs []string
	if diags := data.IPAllowlist.ElementsAs(ctx, &strs, false); diags.HasError() {
		t.Fatalf("elements: %v", diags)
	}
	if len(strs) != 1 || strs[0] != "203.0.113.7" {
		t.Fatalf("post-apply state must match plan bare IP (no inconsistent-result), got %#v", strs)
	}
	if data.Name.ValueString() != "demo" {
		t.Fatalf("name PreferConfigured lost: %q", data.Name.ValueString())
	}
}

func TestFlattenIPAllowlist_emptyListConfigRoundTripsAfterClear(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	elemType := cidrtypes.CIDRType{}

	priorEmpty, diags := types.ListValue(elemType, []attr.Value{})
	if diags.HasError() {
		t.Fatalf("priorEmpty: %v", diags)
	}

	got := flattenIPAllowlist(ctx, endpointWithIPAllowlist(t, []string{}), priorEmpty)
	if got.IsNull() {
		t.Fatal("configured [] must round-trip as empty list when API returns empty cidrs, not null")
	}
	if len(got.Elements()) != 0 {
		t.Fatalf("want empty list, got %#v", got.Elements())
	}

	gotAbsent := flattenIPAllowlist(ctx, endpointWithoutIPAllowlist(t), priorEmpty)
	if gotAbsent.IsNull() {
		t.Fatal("configured [] must round-trip when API omits ipAllowlist, not null")
	}
	if len(gotAbsent.Elements()) != 0 {
		t.Fatalf("want empty list for absent API, got %#v", gotAbsent.Elements())
	}
}

func TestFlattenIPAllowlist_omittedConfigStaysNullWhenAPIEmpty(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	elemType := cidrtypes.CIDRType{}

	got := flattenIPAllowlist(ctx, endpointWithIPAllowlist(t, []string{}), types.ListNull(elemType))
	if !got.IsNull() {
		t.Fatalf("omit/null prior + empty API must stay null, got %#v", got)
	}

	gotAbsent := flattenIPAllowlist(ctx, endpointWithoutIPAllowlist(t), types.ListNull(elemType))
	if !gotAbsent.IsNull() {
		t.Fatalf("omit/null prior + absent API must stay null, got %#v", gotAbsent)
	}
}

func TestFlattenEndpoint_emptyAllowlistClearNoInconsistentResult(t *testing.T) {
	t.Parallel()
	ctx := context.Background()

	empty, diags := types.ListValue(cidrtypes.CIDRType{}, []attr.Value{})
	if diags.HasError() {
		t.Fatalf("empty: %v", diags)
	}
	data := &Model{
		Name:        types.StringValue("demo"),
		IPAllowlist: empty,
	}
	ep := endpointWithIPAllowlist(t, []string{})
	ep.ID = "ep_1"
	ep.ProjectID = "proj_1"
	ep.Name = "proj/demo"
	ep.Etag = "etag-1"

	_ = flattenEndpoint(ctx, ep, data)

	if data.IPAllowlist.IsNull() {
		t.Fatal("post-clear apply state must stay empty list (match plan []), not null")
	}
	if len(data.IPAllowlist.Elements()) != 0 {
		t.Fatalf("want empty list state, got %#v", data.IPAllowlist.Elements())
	}
}

func TestIPAllowlistParam_emptyListClears_nullOmits(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	elemType := cidrtypes.CIDRType{}

	empty, diags := types.ListValue(elemType, []attr.Value{})
	if diags.HasError() {
		t.Fatalf("empty: %v", diags)
	}
	param, ok, diags := ipAllowlistParam(ctx, empty)
	if diags.HasError() {
		t.Fatalf("empty diags: %v", diags)
	}
	if !ok {
		t.Fatal("empty list must be sent (ok=true) so Update can clear")
	}
	if param.Cidrs == nil || len(param.Cidrs) != 0 {
		t.Fatalf("empty clear want cidrs=[], got %#v", param.Cidrs)
	}

	_, ok, diags = ipAllowlistParam(ctx, types.ListNull(elemType))
	if diags.HasError() {
		t.Fatalf("null diags: %v", diags)
	}
	if ok {
		t.Fatal("null/omit must not send ipAllowlist (ok=false)")
	}
}

func TestIPAllowlistUpdateMask_clearUsesNestedCidrs(t *testing.T) {
	t.Parallel()

	if got := ipAllowlistUpdateMask(nil); got != "ipAllowlist.cidrs" {
		t.Fatalf("nil/empty clear mask=%q want ipAllowlist.cidrs", got)
	}
	if got := ipAllowlistUpdateMask([]string{}); got != "ipAllowlist.cidrs" {
		t.Fatalf("empty slice clear mask=%q want ipAllowlist.cidrs", got)
	}
	if got := ipAllowlistUpdateMask([]string{"203.0.113.0/24"}); got != "ipAllowlist" {
		t.Fatalf("non-empty mask=%q want ipAllowlist", got)
	}
}

func endpointWithIPAllowlist(t *testing.T, cidrs []string) *together.Endpoint {
	t.Helper()
	return unmarshalEndpoint(t, map[string]any{
		"id":           "ep_test",
		"projectId":    "proj_test",
		"name":         "proj_test/demo",
		"etag":         "etag",
		"endpointType": "ENDPOINT_TYPE_DEDICATED",
		"visibility":   "VISIBILITY_PRIVATE",
		"createdAt":    "2024-01-01T00:00:00Z",
		"updatedAt":    "2024-01-01T00:00:00Z",
		"deployments":  []any{},
		"trafficSplit": []any{},
		"ipAllowlist": map[string]any{
			"cidrs": cidrs,
		},
	}, true)
}

func endpointWithoutIPAllowlist(t *testing.T) *together.Endpoint {
	t.Helper()
	return unmarshalEndpoint(t, map[string]any{
		"id":           "ep_test",
		"projectId":    "proj_test",
		"name":         "proj_test/demo",
		"etag":         "etag",
		"endpointType": "ENDPOINT_TYPE_DEDICATED",
		"visibility":   "VISIBILITY_PRIVATE",
		"createdAt":    "2024-01-01T00:00:00Z",
		"updatedAt":    "2024-01-01T00:00:00Z",
		"deployments":  []any{},
		"trafficSplit": []any{},
	}, false)
}

func unmarshalEndpoint(t *testing.T, body map[string]any, wantIPAllowlistValid bool) *together.Endpoint {
	t.Helper()
	raw, err := json.Marshal(body)
	if err != nil {
		t.Fatalf("marshal: %v", err)
	}
	var ep together.Endpoint
	if err := json.Unmarshal(raw, &ep); err != nil {
		t.Fatalf("unmarshal endpoint: %v", err)
	}
	if ep.JSON.IPAllowlist.Valid() != wantIPAllowlistValid {
		t.Fatalf("IPAllowlist.Valid()=%v want %v", ep.JSON.IPAllowlist.Valid(), wantIPAllowlistValid)
	}
	return &ep
}
