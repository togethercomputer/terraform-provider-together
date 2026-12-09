package providerutil

import (
	"context"

	"github.com/hashicorp/terraform-plugin-framework/resource/schema/planmodifier"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/stringplanmodifier"
)

// RequiresReplaceIfLogicalNameChanged forces replacement only when the logical
// Together name changes. Bare and project-qualified forms of the same name
// (e.g. "primary" vs "proj/ep/primary") do not PreferRequiresReplace.
func RequiresReplaceIfLogicalNameChanged() planmodifier.String {
	return stringplanmodifier.RequiresReplaceIf(
		func(_ context.Context, req planmodifier.StringRequest, resp *stringplanmodifier.RequiresReplaceIfFuncResponse) {
			if req.ConfigValue.IsNull() || req.ConfigValue.IsUnknown() ||
				req.StateValue.IsNull() || req.StateValue.IsUnknown() {
				resp.RequiresReplace = true
				return
			}
			resp.RequiresReplace = !NameSemanticallyEqual(
				req.ConfigValue.ValueString(),
				req.StateValue.ValueString(),
			)
		},
		"Replace only when the logical name changes (bare vs project-qualified forms are treated as equal).",
		"Replace only when the logical name changes (bare vs project-qualified forms are treated as equal).",
	)
}
