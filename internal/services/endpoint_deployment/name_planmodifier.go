package endpoint_deployment

import (
	"context"
	"fmt"
	"strings"

	"github.com/hashicorp/terraform-plugin-framework/resource/schema/planmodifier"
	"github.com/hashicorp/terraform-plugin-framework/types"
	"github.com/togethercomputer/terraform-provider-together/internal/providerutil"
)

// managedNamePlanModifier plans optional+computed `name`:
//
//   - Config `name` set: PreferConfigured base. Plan always equals the configured
//     string (never Unknown / never rewritten to `name-<suffix>`). Create/swap
//     append a managed suffix for the API; private `name_suffix` holds it.
//   - Config `name` omitted: provider-managed `td-<suffix>`; Unknown until
//     create/swap allocates. State then holds the final API name.
type managedNamePlanModifier struct{}

func managedDeploymentName() planmodifier.String {
	return managedNamePlanModifier{}
}

func (m managedNamePlanModifier) Description(_ context.Context) string {
	return "When name is set, keeps PreferConfigured config name in plan/state while the API uses name-<suffix>; when omitted, plans the provider-managed td-<suffix> final API name."
}

func (m managedNamePlanModifier) MarkdownDescription(ctx context.Context) string {
	return m.Description(ctx)
}

func (m managedNamePlanModifier) PlanModifyString(_ context.Context, req planmodifier.StringRequest, resp *planmodifier.StringResponse) {
	// Configured `name`: never Unknown, never rewrite to a different string.
	if stringAttrConfigured(req.ConfigValue) {
		cfg := req.ConfigValue.ValueString()

		// Create: plan the PreferConfigured configured name (API gets suffix at apply).
		if req.StateValue.IsNull() || req.StateValue.IsUnknown() {
			resp.PlanValue = req.ConfigValue
			return
		}

		st := req.StateValue.ValueString()
		if configMatchesStateName(cfg, st) {
			// Prefer configured bare/qualified form (PreferConfigured).
			resp.PlanValue = req.ConfigValue
			return
		}

		resp.Diagnostics.AddAttributeError(
			req.Path,
			"Deployment name cannot be changed",
			fmt.Sprintf(
				"tg_endpoint_deployment `name` is an immutable PreferConfigured base (configured %q, state %q). "+
					"Renaming is not supported — create a new resource instead. "+
					"Bare and project-qualified forms of the same name are treated as equal. "+
					"Model/config/placement changes keep this base and allocate a new managed API suffix via zero-downtime swap.",
				cfg, st,
			),
		)
		return
	}

	// Omitted `name`: managed td-<suffix> (or verbatim imported state until next swap).
	if req.StateValue.IsNull() || req.StateValue.IsUnknown() {
		resp.PlanValue = types.StringUnknown()
		return
	}

	stateName := req.StateValue.ValueString()
	if configMatchesStateName("", stateName) {
		resp.PlanValue = req.StateValue
		return
	}

	// Should not happen for omitted+existing state (always matches); keep state.
	resp.PlanValue = req.StateValue
}

// configMatchesStateName reports whether config name is the same logical
// deployment as state: PreferConfigured base, managed base-<suffix>, bare vs
// qualified, or omitted-name / imported verbatim identity.
func configMatchesStateName(configName, stateName string) bool {
	st := strings.TrimSpace(stateName)
	if st == "" {
		return strings.TrimSpace(configName) == ""
	}
	cfg := strings.TrimSpace(configName)
	if cfg == "" {
		// Omitted name: any existing state name is the managed identity until swap.
		return true
	}
	if providerutil.NameSemanticallyEqual(cfg, st) {
		return true
	}
	cfgBase := configNameBase(cfg)
	if cfgBase == "" {
		return false
	}
	bareState := providerutil.BareName(st)
	prefix := cfgBase + "-"
	if !strings.HasPrefix(bareState, prefix) {
		return false
	}
	rest := strings.TrimPrefix(bareState, prefix)
	return rest != "" && !strings.Contains(rest, "/")
}

// configBaseFromState derives the name base when composing a new managed name
// during create/swap. Configured `name` is the PreferConfigured base; omitted
// name strips a prior managed suffix via managedNameBase (using private
// stateSuffix) so swaps do not stack suffixes, then falls back to empty →
// td-<suffix>, or bare imported/legacy state as the next swap prefix.
func configBaseFromState(configName, stateName, stateSuffix string) string {
	cfg := strings.TrimSpace(configName)
	if cfg != "" {
		return configNameBase(cfg)
	}
	// Prior managed API/state name: peel one stored suffix so swap/create-unnamed
	// reuses the original base (primary-aaa → primary-bbb, not primary-aaa-bbb).
	if base, ok := managedNameBase(stateName, stateSuffix); ok {
		if base == generatedNamePrefix {
			return "" // td-<suffix> → keep generating td-<newsuffix>
		}
		return base
	}
	bare := providerutil.BareName(stateName)
	if bare == "" || strings.HasPrefix(bare, generatedNamePrefix+"-") {
		return "" // keep generating td-<suffix>
	}
	// Verbatim import / PreferConfigured base later omitted: use bare state as
	// the prefix base for the next swap.
	return bare
}

func stringAttrConfigured(v types.String) bool {
	if v.IsNull() || v.IsUnknown() {
		return false
	}
	return strings.TrimSpace(v.ValueString()) != ""
}
