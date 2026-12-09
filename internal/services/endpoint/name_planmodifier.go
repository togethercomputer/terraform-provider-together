package endpoint

import (
	"context"
	"fmt"

	"github.com/hashicorp/terraform-plugin-framework/resource/schema/planmodifier"
	"github.com/togethercomputer/terraform-provider-together/internal/providerutil"
)

// rejectEndpointNameChange fails plan when an existing endpoint's logical name
// would change. Endpoint rename is not supported (no RequiresReplace / recreate).
// Create (null state) and Destroy (null plan) skip the check.
type rejectEndpointNameChange struct{}

func rejectEndpointNameChangeModifier() planmodifier.String {
	return rejectEndpointNameChange{}
}

func (m rejectEndpointNameChange) Description(_ context.Context) string {
	return "Rejects plans that would rename an existing endpoint; create and destroy are allowed."
}

func (m rejectEndpointNameChange) MarkdownDescription(ctx context.Context) string {
	return m.Description(ctx)
}

func (m rejectEndpointNameChange) PlanModifyString(_ context.Context, req planmodifier.StringRequest, resp *planmodifier.StringResponse) {
	// Create: no prior state.
	if req.StateValue.IsNull() || req.StateValue.IsUnknown() {
		return
	}
	// Destroy: no planned value.
	if req.PlanValue.IsNull() {
		return
	}
	if req.ConfigValue.IsNull() || req.ConfigValue.IsUnknown() {
		return
	}

	cfg := req.ConfigValue.ValueString()
	st := req.StateValue.ValueString()
	if providerutil.NameSemanticallyEqual(cfg, st) {
		// Prefer configured bare/qualified form in plan when they match logically.
		resp.PlanValue = req.ConfigValue
		return
	}

	resp.Diagnostics.AddAttributeError(
		req.Path,
		"Endpoint name cannot be changed",
		fmt.Sprintf(
			"tg_endpoint name is immutable after create (configured %q, state %q). "+
				"Changing the name is not supported — create a new endpoint resource instead of renaming. "+
				"Bare and project-qualified forms of the same name are treated as equal.",
			cfg, st,
		),
	)
}
