package endpoint_deployment

import (
	"time"

	"github.com/hashicorp/terraform-plugin-framework/types"
)

// DurationSemanticallyEqual reports whether two Go duration strings refer to the
// same length (e.g. "5m" vs "300s"). Unparseable or empty mismatches are not equal.
func DurationSemanticallyEqual(a, b string) bool {
	if a == b {
		return true
	}
	if a == "" || b == "" {
		return false
	}
	da, errA := time.ParseDuration(a)
	db, errB := time.ParseDuration(b)
	if errA != nil || errB != nil {
		return false
	}
	return da == db
}

// preferSemanticDuration keeps prior's string form when it means the same
// duration as api (avoids plan thrash on equivalent forms). Otherwise takes api.
func preferSemanticDuration(prior, api types.String) types.String {
	if prior.IsNull() || prior.IsUnknown() {
		return api
	}
	if api.IsNull() || api.IsUnknown() {
		return prior
	}
	if DurationSemanticallyEqual(prior.ValueString(), api.ValueString()) {
		return prior
	}
	return api
}
