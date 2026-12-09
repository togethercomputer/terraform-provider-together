package endpoint_deployment

import (
	"crypto/rand"
	"encoding/hex"
	"fmt"
	"strings"

	"github.com/togethercomputer/terraform-provider-together/internal/providerutil"
)

const (
	// generatedNamePrefix is used when optional `name` is omitted (managed path)
	// via composeManagedName("", suffix) → td-<suffix>.
	// Each resource still gets a unique random suffix so names never collide.
	generatedNamePrefix = "td"
	nameSuffixBytes     = 5 // 10 hex chars
)

// generateNameSuffix returns a fresh random hex suffix. Never recycle — stopped
// deployments still own names on the API.
func generateNameSuffix() (string, error) {
	var b [nameSuffixBytes]byte
	if _, err := rand.Read(b[:]); err != nil {
		return "", fmt.Errorf("failed to generate deployment name suffix: %w", err)
	}
	return hex.EncodeToString(b[:]), nil
}

// composeManagedName builds the API bare name. When base is empty the provider
// generates `td-<suffix>` as the full name.
func composeManagedName(base, suffix string) string {
	base = strings.TrimSpace(base)
	suffix = strings.TrimSpace(suffix)
	if suffix == "" {
		return base
	}
	if base == "" {
		return generatedNamePrefix + "-" + suffix
	}
	return base + "-" + suffix
}

// configNameBase returns a bare name base used when composing managed names.
// Empty means the provider generates `td-<suffix>` via composeManagedName.
func configNameBase(name string) string {
	return strings.TrimSpace(providerutil.BareName(name))
}

// managedNameBase extracts the configured base from a managed API/state name
// given the stored suffix. Empty suffix → not managed.
func managedNameBase(fullName, suffix string) (base string, ok bool) {
	bare := providerutil.BareName(fullName)
	suffix = strings.TrimSpace(suffix)
	if suffix == "" || bare == "" {
		return "", false
	}
	sep := "-" + suffix
	if !strings.HasSuffix(bare, sep) {
		return "", false
	}
	base = strings.TrimSuffix(bare, sep)
	// base may be empty only for the td-<suffix> form when we stored suffix alone
	// with an implicit generatedNamePrefix — handled by callers via composeManagedName.
	if base == generatedNamePrefix {
		// Could be either config base "td" or omitted-name generation. Treat as
		// generated (empty config base) only when compose would match; config
		// base "td" is indistinguishable and OK (same compose result).
		return generatedNamePrefix, true
	}
	return base, true
}

// preferDeploymentConfiguredName keeps Terraform `name` aligned with config when
// the API value is only a project-qualified rewrite of that name, or a managed
// `{base}-{suffix}` for the configured base. Unnamed/final managed names
// (config omitted) pass through as the API value.
//
// This lets plan/state hold PreferConfigured config `name` while the API owns
// `name-<suffix>` in private `name_suffix` — Terraform never plans Unknown or a
// rewritten string when the user set `name`.
func preferDeploymentConfiguredName(configured, apiName string) string {
	if configured == "" {
		return apiName
	}
	if providerutil.NameSemanticallyEqual(configured, apiName) {
		return configured
	}
	cfgBase := configNameBase(configured)
	if cfgBase == "" {
		return apiName
	}
	bareAPI := providerutil.BareName(apiName)
	prefix := cfgBase + "-"
	if !strings.HasPrefix(bareAPI, prefix) {
		return apiName
	}
	rest := strings.TrimPrefix(bareAPI, prefix)
	if rest == "" || strings.Contains(rest, "/") {
		return apiName
	}
	return configured
}
