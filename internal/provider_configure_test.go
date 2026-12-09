package internal_test

import (
	"context"
	"net/http"
	"net/http/httptest"
	"os"
	"strings"
	"sync/atomic"
	"testing"

	"github.com/hashicorp/terraform-plugin-framework/types"
	"github.com/togethercomputer/terraform-provider-together/internal"
	"github.com/togethercomputer/together-go"
)

func unsetTogetherEnv(t *testing.T) {
	t.Helper()
	for _, key := range []string{"TOGETHER_PROJECT_ID", "TOGETHER_API_KEY", "TOGETHER_BASE_URL"} {
		key, orig, had := key, "", false
		orig, had = os.LookupEnv(key)
		_ = os.Unsetenv(key)
		t.Cleanup(func() {
			if had {
				_ = os.Setenv(key, orig)
			} else {
				_ = os.Unsetenv(key)
			}
		})
	}
}

func TestConfigureClient_infersProjectIDFromWhoami(t *testing.T) {
	unsetTogetherEnv(t)

	var whoamiHits atomic.Int32
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/v3/whoami" {
			t.Errorf("unexpected path %s", r.URL.Path)
			http.NotFound(w, r)
			return
		}
		whoamiHits.Add(1)
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write([]byte(`{
			"type": "project_api_key",
			"api_key": {"id": "key_1"},
			"organization": {"id": "org_1", "name": "Org", "slug": "org"},
			"project": {"id": "proj_inferred", "name": "Demo", "slug": "demo"}
		}`))
	}))
	t.Cleanup(srv.Close)

	_, diags := internal.ConfigureClient(context.Background(), internal.TogetherProviderModel{
		BaseURL: types.StringValue(srv.URL),
		APIKey:  types.StringValue("test-key"),
	})
	if diags.HasError() {
		t.Fatalf("ConfigureClient diagnostics: %v", diags)
	}
	if whoamiHits.Load() != 1 {
		t.Fatalf("whoami hits=%d want 1", whoamiHits.Load())
	}
}

func TestConfigureClient_skipsWhoamiWhenProjectConfigured(t *testing.T) {
	unsetTogetherEnv(t)

	var whoamiHits atomic.Int32
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/v3/whoami" {
			whoamiHits.Add(1)
		}
		http.NotFound(w, r)
	}))
	t.Cleanup(srv.Close)

	_, diags := internal.ConfigureClient(context.Background(), internal.TogetherProviderModel{
		BaseURL:   types.StringValue(srv.URL),
		APIKey:    types.StringValue("test-key"),
		ProjectID: types.StringValue("proj_explicit"),
	})
	if diags.HasError() {
		t.Fatalf("ConfigureClient diagnostics: %v", diags)
	}
	if whoamiHits.Load() != 0 {
		t.Fatalf("whoami hits=%d want 0 when project_id is set", whoamiHits.Load())
	}
}

func TestConfigureClient_endpointCreateUsesInferredProjectID(t *testing.T) {
	unsetTogetherEnv(t)

	var createPath string
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch {
		case r.Method == http.MethodGet && r.URL.Path == "/v3/whoami":
			w.Header().Set("Content-Type", "application/json")
			_, _ = w.Write([]byte(`{
				"type": "project_api_key",
				"api_key": {"id": "key_1"},
				"organization": {"id": "org_1", "name": "Org", "slug": "org"},
				"project": {"id": "proj_inferred", "name": "Demo", "slug": "demo"}
			}`))
		case r.Method == http.MethodPost && strings.HasSuffix(r.URL.Path, "/endpoints"):
			createPath = r.URL.Path
			w.Header().Set("Content-Type", "application/json")
			w.Header().Set("ETag", `"etag-1"`)
			_, _ = w.Write([]byte(`{
				"id": "ep_1",
				"name": "demo",
				"projectId": "proj_inferred",
				"visibility": "VISIBILITY_PRIVATE",
				"createdAt": "2024-01-01T00:00:00Z",
				"updatedAt": "2024-01-01T00:00:00Z"
			}`))
		default:
			t.Errorf("unexpected %s %s", r.Method, r.URL.Path)
			http.NotFound(w, r)
		}
	}))
	t.Cleanup(srv.Close)

	client, diags := internal.ConfigureClient(context.Background(), internal.TogetherProviderModel{
		BaseURL: types.StringValue(srv.URL),
		APIKey:  types.StringValue("test-key"),
	})
	if diags.HasError() {
		t.Fatalf("ConfigureClient diagnostics: %v", diags)
	}

	// Empty ProjectID on the params exercises the client default set during configure
	// (same path tg_endpoint Create takes when project_id is omitted from config).
	ep, err := client.Endpoints.New(context.Background(), together.EndpointNewParams{
		Name: "demo",
	})
	if err != nil {
		t.Fatalf("Endpoints.New: %v", err)
	}
	if ep.ID != "ep_1" {
		t.Fatalf("endpoint id=%q want ep_1", ep.ID)
	}
	if createPath != "/v2/projects/proj_inferred/endpoints" {
		t.Fatalf("create path %q want /v2/projects/proj_inferred/endpoints", createPath)
	}
}
