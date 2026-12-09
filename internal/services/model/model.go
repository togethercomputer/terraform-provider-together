package model

import (
	"fmt"
	"strings"

	"github.com/hashicorp/terraform-plugin-framework/types"
	"github.com/togethercomputer/terraform-provider-together/internal/providerutil"
	"github.com/togethercomputer/together-go"
)

type Model struct {
	ID             types.String `tfsdk:"id"`
	ProjectID      types.String `tfsdk:"project_id"`
	Name           types.String `tfsdk:"name"`
	BaseModelID    types.String `tfsdk:"base_model_id"`
	Type           types.String `tfsdk:"type"`
	Description    types.String `tfsdk:"description"`
	ResourceName   types.String `tfsdk:"resource_name"`
	OrganizationID types.String `tfsdk:"organization_id"`
}

func flattenModel(m *together.Model, data *Model) {
	configured := ""
	if !data.Name.IsNull() && !data.Name.IsUnknown() {
		configured = data.Name.ValueString()
	}
	// Create-only volume type is not echoed on Model GET. Keep a known prior
	// value; on Import/Read when unset, derive from weights.type so the next
	// apply does not RequiresReplace-delete the model.
	priorType := data.Type

	data.ID = types.StringValue(m.ID)
	data.ProjectID = types.StringValue(m.ProjectID)
	data.Name = types.StringValue(providerutil.PreferConfiguredName(configured, m.Name))
	data.OrganizationID = types.StringValue(m.OrganizationID)
	data.ResourceName = types.StringValue(fmt.Sprintf("projects/%s/models/%s", m.ProjectID, m.ID))
	if m.BaseModelID != "" {
		data.BaseModelID = types.StringValue(m.BaseModelID)
	}
	if m.Description != "" {
		data.Description = types.StringValue(m.Description)
	} else if data.Description.IsUnknown() {
		data.Description = types.StringNull()
	}
	data.Type = preferModelType(priorType, m.Weights.Type)
}

// preferModelType keeps a known create-only type. When unset (import), map API
// weights.type → volume type (`adapter` vs `model`).
func preferModelType(prior types.String, weightsType together.ModelWeightsType) types.String {
	if !prior.IsNull() && !prior.IsUnknown() && prior.ValueString() != "" {
		return prior
	}
	switch weightsType {
	case together.ModelWeightsTypeWeightsTypeAdapter:
		return types.StringValue("adapter")
	case together.ModelWeightsTypeWeightsTypeDefault,
		together.ModelWeightsTypeWeightsTypeSpeculator:
		return types.StringValue("model")
	default:
		return prior
	}
}

// modelTypeSemanticallyEqual treats API-accepted plurals as equal to singulars
// (`model`/`models`, `adapter`/`adapters`).
func modelTypeSemanticallyEqual(a, b string) bool {
	return normalizeModelType(a) == normalizeModelType(b) && normalizeModelType(a) != ""
}

func normalizeModelType(s string) string {
	switch strings.ToLower(strings.TrimSpace(s)) {
	case "model", "models":
		return "model"
	case "adapter", "adapters":
		return "adapter"
	default:
		return ""
	}
}
