package endpoint_deployment

import (
	"context"

	"github.com/hashicorp/terraform-plugin-framework/resource/schema/planmodifier"
)

// suppressDurationEquivalentDrift treats parse-equivalent duration strings as
// equal so plans stay empty when state holds an API form like "300s" and config
// has "5m".
type suppressDurationEquivalentDrift struct{}

func suppressDurationEquivalentDriftModifier() planmodifier.String {
	return suppressDurationEquivalentDrift{}
}

func (m suppressDurationEquivalentDrift) Description(_ context.Context) string {
	return "Treats Go-parse-equivalent duration strings (e.g. 5m vs 300s) as equal."
}

func (m suppressDurationEquivalentDrift) MarkdownDescription(ctx context.Context) string {
	return m.Description(ctx)
}

func (m suppressDurationEquivalentDrift) PlanModifyString(_ context.Context, req planmodifier.StringRequest, resp *planmodifier.StringResponse) {
	if req.ConfigValue.IsNull() || req.ConfigValue.IsUnknown() ||
		req.StateValue.IsNull() || req.StateValue.IsUnknown() {
		return
	}
	cfg := req.ConfigValue.ValueString()
	st := req.StateValue.ValueString()
	if cfg == st {
		return
	}
	if !DurationSemanticallyEqual(cfg, st) {
		return
	}
	// Prefer configured form in the plan.
	resp.PlanValue = req.ConfigValue
}
