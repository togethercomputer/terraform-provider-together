package endpoint_deployment

import (
	"context"

	"github.com/hashicorp/terraform-plugin-framework/resource/schema/planmodifier"
	"github.com/togethercomputer/terraform-provider-together/internal/providerutil"
)

// suppressModelRevisionDrift treats config without /revisions/rv_* as equal to
// the API's revision-qualified form so plans stay empty after import/read.
type suppressModelRevisionDrift struct{}

func suppressModelRevisionDriftModifier() planmodifier.String {
	return suppressModelRevisionDrift{}
}

func (m suppressModelRevisionDrift) Description(_ context.Context) string {
	return "Treats a model without a revision segment as equal to the same model with /revisions/rv_*."
}

func (m suppressModelRevisionDrift) MarkdownDescription(ctx context.Context) string {
	return m.Description(ctx)
}

func (m suppressModelRevisionDrift) PlanModifyString(_ context.Context, req planmodifier.StringRequest, resp *planmodifier.StringResponse) {
	if req.ConfigValue.IsNull() || req.ConfigValue.IsUnknown() ||
		req.StateValue.IsNull() || req.StateValue.IsUnknown() {
		return
	}
	cfg := req.ConfigValue.ValueString()
	st := req.StateValue.ValueString()
	if cfg == st {
		return
	}
	if !providerutil.ModelSemanticallyEqual(cfg, st) {
		return
	}
	// Prefer configured form in the plan so the next apply (if any) / state
	// converge on the bare pin-latest string without forcing a swap.
	resp.PlanValue = req.ConfigValue
}
