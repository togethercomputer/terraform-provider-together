package providerutil

import (
	"strings"
)

// PreferConfiguredName returns the name to store in Terraform state.
//
// Together APIs often rewrite a bare configured name (e.g. "tf-demo-endpoint")
// into a project-qualified form (e.g. "red-lobster-7636/tf-demo-endpoint").
// When the API value is that qualified form of configured, we keep configured
// in state so plan matches config. Otherwise we keep the API value (true rename).
func PreferConfiguredName(configured, apiName string) string {
	if configured == "" {
		return apiName
	}
	if NameSemanticallyEqual(configured, apiName) {
		return configured
	}
	return apiName
}

// NameSemanticallyEqual reports whether two names refer to the same Together
// resource, allowing bare vs project-qualified forms in either order
// (e.g. "foo" vs "proj/foo", "primary" vs "proj/ep/primary", or
// "ep/dep" vs "proj/ep/dep").
func NameSemanticallyEqual(a, b string) bool {
	if a == b {
		return true
	}
	if a == "" || b == "" {
		return false
	}
	return strings.HasSuffix(b, "/"+a) || strings.HasSuffix(a, "/"+b)
}

// BareName returns the last path segment of a Together name
// (e.g. "proj/ep/primary" → "primary").
func BareName(name string) string {
	if i := strings.LastIndex(name, "/"); i >= 0 {
		return name[i+1:]
	}
	return name
}

const modelRevisionsSegment = "/revisions/"

// PreferConfiguredModel returns the model resource name to store in state.
//
// Create/Get always echo a revision-qualified model
// (`.../models/{id}/revisions/rv_...`). When config omitted the revision
// segment (pin latest at create), keep that configured form so plan matches
// and apply does not "inconsistent result" / taint.
func PreferConfiguredModel(configured, apiModel string) string {
	if configured == "" {
		return apiModel
	}
	if ModelSemanticallyEqual(configured, apiModel) {
		return configured
	}
	return apiModel
}

// ModelSemanticallyEqual reports whether two model resource names refer to the
// same model, allowing a bare `projects/.../models/{id}` to match the API's
// `projects/.../models/{id}/revisions/rv_...` form (either order). Distinct
// revision IDs are not equal.
func ModelSemanticallyEqual(a, b string) bool {
	if a == b {
		return true
	}
	if a == "" || b == "" {
		return false
	}
	aBase, aRev := splitModelRevision(a)
	bBase, bRev := splitModelRevision(b)
	if aBase != bBase {
		return false
	}
	// Same base: equal when at least one side omitted the revision (latest pin)
	// or both name the same revision.
	if aRev == "" || bRev == "" {
		return true
	}
	return aRev == bRev
}

func splitModelRevision(model string) (base, revision string) {
	if i := strings.Index(model, modelRevisionsSegment); i >= 0 {
		return model[:i], model[i+len(modelRevisionsSegment):]
	}
	return model, ""
}
