package providerutil_test

import (
	"encoding/json"
	"testing"

	"github.com/togethercomputer/terraform-provider-together/internal/providerutil"
	"github.com/togethercomputer/together-go"
)

func TestProjectIDFromWhoami_projectAPIKey(t *testing.T) {
	t.Parallel()

	raw := []byte(`{
		"type": "project_api_key",
		"api_key": {"id": "key_1"},
		"organization": {"id": "org_1", "name": "Org", "slug": "org"},
		"project": {"id": "proj_from_whoami", "name": "Demo", "slug": "demo"}
	}`)
	var res together.WhoamiResponseUnion
	if err := json.Unmarshal(raw, &res); err != nil {
		t.Fatalf("unmarshal: %v", err)
	}

	got, err := providerutil.ProjectIDFromWhoami(&res)
	if err != nil {
		t.Fatalf("ProjectIDFromWhoami: %v", err)
	}
	if got != "proj_from_whoami" {
		t.Fatalf("got %q want proj_from_whoami", got)
	}
}

func TestProjectIDFromWhoami_userOrgProjectJwt(t *testing.T) {
	t.Parallel()

	raw := []byte(`{
		"type": "user_org_project_jwt",
		"user": {"id": "user_1"},
		"organization": {"id": "org_1", "name": "Org", "slug": "org"},
		"project": {"id": "proj_jwt", "name": "Demo", "slug": "demo"}
	}`)
	var res together.WhoamiResponseUnion
	if err := json.Unmarshal(raw, &res); err != nil {
		t.Fatalf("unmarshal: %v", err)
	}

	got, err := providerutil.ProjectIDFromWhoami(&res)
	if err != nil {
		t.Fatalf("ProjectIDFromWhoami: %v", err)
	}
	if got != "proj_jwt" {
		t.Fatalf("got %q want proj_jwt", got)
	}
}

func TestProjectIDFromWhoami_orgAPIKeyRequiresOverride(t *testing.T) {
	t.Parallel()

	raw := []byte(`{
		"type": "org_api_key",
		"api_key": {"id": "key_1"},
		"organization": {"id": "org_1", "name": "Org", "slug": "org"}
	}`)
	var res together.WhoamiResponseUnion
	if err := json.Unmarshal(raw, &res); err != nil {
		t.Fatalf("unmarshal: %v", err)
	}

	_, err := providerutil.ProjectIDFromWhoami(&res)
	if err == nil {
		t.Fatal("expected error for org_api_key without project")
	}
}

func TestProjectIDFromWhoami_nil(t *testing.T) {
	t.Parallel()

	_, err := providerutil.ProjectIDFromWhoami(nil)
	if err == nil {
		t.Fatal("expected error for nil whoami")
	}
}
