package endpoint_deployment

import (
	"context"

	"github.com/hashicorp/terraform-plugin-framework/attr"
	"github.com/hashicorp/terraform-plugin-framework/schema/validator"
)

// placementExactlyOneOf skips when placement is null/unknown (omit = API default).
// When placement is configured, exactly one of profile or inline must be set.
type placementExactlyOneOf struct{}

func placementOneOfValidator() validator.Object {
	return placementExactlyOneOf{}
}

func (v placementExactlyOneOf) Description(_ context.Context) string {
	return "when placement is set, exactly one of profile or inline must be configured"
}

func (v placementExactlyOneOf) MarkdownDescription(ctx context.Context) string {
	return v.Description(ctx)
}

func (v placementExactlyOneOf) ValidateObject(ctx context.Context, req validator.ObjectRequest, resp *validator.ObjectResponse) {
	// Omitted / unknown placement: API default — do not require profile/inline.
	if req.ConfigValue.IsNull() || req.ConfigValue.IsUnknown() {
		return
	}

	attrs := req.ConfigValue.Attributes()
	profileSet := attrConfigured(attrs["profile"])
	inlineSet := attrConfigured(attrs["inline"])

	switch {
	case profileSet && inlineSet:
		resp.Diagnostics.AddAttributeError(
			req.Path,
			"Invalid placement",
			"Exactly one of placement.profile or placement.inline must be set, not both.",
		)
	case !profileSet && !inlineSet:
		resp.Diagnostics.AddAttributeError(
			req.Path,
			"Invalid placement",
			"When placement is set, exactly one of placement.profile or placement.inline must be configured.",
		)
	}
}

func attrConfigured(v attr.Value) bool {
	if v == nil || v.IsNull() || v.IsUnknown() {
		return false
	}
	return true
}
