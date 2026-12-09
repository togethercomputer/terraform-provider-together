package endpoint

import (
	"context"

	"github.com/hashicorp/terraform-plugin-framework/resource/schema/planmodifier"
)

// useStateWhenConfigNull keeps the prior state value when config omits an
// Optional+Computed attribute (null config). That lets omit-on-create mean
// "API default", while subsequent plans stay stable after Read fills state.
type useStateWhenConfigNull struct{}

func (m useStateWhenConfigNull) Description(_ context.Context) string {
	return "If the attribute is omitted from configuration, keep the prior state value."
}

func (m useStateWhenConfigNull) MarkdownDescription(ctx context.Context) string {
	return m.Description(ctx)
}

func (m useStateWhenConfigNull) PlanModifyString(_ context.Context, req planmodifier.StringRequest, resp *planmodifier.StringResponse) {
	if req.ConfigValue.IsNull() && !req.StateValue.IsNull() && !req.StateValue.IsUnknown() {
		resp.PlanValue = req.StateValue
	}
}

// useStateForIPAllowlistWhenConfigNull keeps prior state when config omits
// ip_allowlist. Empty list config (`[]`) is left alone so users can clear the
// allowlist — Framework rejects rewriting a non-null config value to null.
type useStateForIPAllowlistWhenConfigNull struct{}

func (m useStateForIPAllowlistWhenConfigNull) Description(_ context.Context) string {
	return "If ip_allowlist is omitted, keep the prior state value. An empty list (`[]`) stays empty so the allowlist can be cleared."
}

func (m useStateForIPAllowlistWhenConfigNull) MarkdownDescription(ctx context.Context) string {
	return m.Description(ctx)
}

func (m useStateForIPAllowlistWhenConfigNull) PlanModifyList(_ context.Context, req planmodifier.ListRequest, resp *planmodifier.ListResponse) {
	if req.ConfigValue.IsNull() {
		if !req.StateValue.IsNull() && !req.StateValue.IsUnknown() {
			resp.PlanValue = req.StateValue
		}
		return
	}
	// Configured values — including empty [] — must remain as planned.
}
