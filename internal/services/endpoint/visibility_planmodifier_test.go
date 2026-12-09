package endpoint

import (
	"context"
	"testing"

	"github.com/hashicorp/terraform-plugin-framework/attr"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/planmodifier"
	"github.com/hashicorp/terraform-plugin-framework/types"
	"github.com/togethercomputer/terraform-provider-together/internal/cidrtypes"
)

func TestUseStateForIPAllowlistWhenConfigNull_emptyListConfigPreserved(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	elemType := cidrtypes.CIDRType{}

	empty, diags := types.ListValue(elemType, []attr.Value{})
	if diags.HasError() {
		t.Fatalf("empty: %v", diags)
	}
	prior, diags := types.ListValue(elemType, []attr.Value{
		cidrtypes.NewCIDRValue("203.0.113.0/24"),
	})
	if diags.HasError() {
		t.Fatalf("prior: %v", diags)
	}

	req := planmodifier.ListRequest{
		ConfigValue: empty,
		StateValue:  prior,
		PlanValue:   empty,
	}
	resp := &planmodifier.ListResponse{PlanValue: empty}
	useStateForIPAllowlistWhenConfigNull{}.PlanModifyList(ctx, req, resp)

	if resp.PlanValue.IsNull() {
		t.Fatal("ip_allowlist = [] must stay empty list in plan, not null (Framework rejects []→null rewrite)")
	}
	if len(resp.PlanValue.Elements()) != 0 {
		t.Fatalf("want empty list plan, got %#v", resp.PlanValue.Elements())
	}
}

func TestUseStateForIPAllowlistWhenConfigNull_omitKeepsPriorState(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	elemType := cidrtypes.CIDRType{}

	prior, diags := types.ListValue(elemType, []attr.Value{
		cidrtypes.NewCIDRValue("203.0.113.0/24"),
	})
	if diags.HasError() {
		t.Fatalf("prior: %v", diags)
	}

	req := planmodifier.ListRequest{
		ConfigValue: types.ListNull(elemType),
		StateValue:  prior,
		PlanValue:   types.ListNull(elemType),
	}
	resp := &planmodifier.ListResponse{PlanValue: types.ListNull(elemType)}
	useStateForIPAllowlistWhenConfigNull{}.PlanModifyList(ctx, req, resp)

	if resp.PlanValue.IsNull() || resp.PlanValue.IsUnknown() {
		t.Fatal("omit must keep prior non-null state")
	}
	var strs []string
	if diags := resp.PlanValue.ElementsAs(ctx, &strs, false); diags.HasError() {
		t.Fatalf("elements: %v", diags)
	}
	if len(strs) != 1 || strs[0] != "203.0.113.0/24" {
		t.Fatalf("omit plan want prior cidrs, got %#v", strs)
	}
}

func TestUseStateForIPAllowlistWhenConfigNull_omitWithNullStateStaysNull(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	elemType := cidrtypes.CIDRType{}

	req := planmodifier.ListRequest{
		ConfigValue: types.ListNull(elemType),
		StateValue:  types.ListNull(elemType),
		PlanValue:   types.ListNull(elemType),
	}
	resp := &planmodifier.ListResponse{PlanValue: types.ListNull(elemType)}
	useStateForIPAllowlistWhenConfigNull{}.PlanModifyList(ctx, req, resp)

	if !resp.PlanValue.IsNull() {
		t.Fatalf("omit + null state must stay null, got %#v", resp.PlanValue)
	}
}
