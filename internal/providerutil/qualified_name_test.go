package providerutil

import "testing"

func TestPreferConfiguredName(t *testing.T) {
	t.Parallel()
	cases := []struct {
		configured, api, want string
	}{
		{"tf-demo-endpoint", "tf-demo-endpoint", "tf-demo-endpoint"},
		{"tf-demo-endpoint", "red-lobster-7636/tf-demo-endpoint", "tf-demo-endpoint"},
		{"primary", "red-lobster-7636/tf-demo-endpoint/primary", "primary"},
		{"tf-demo-endpoint/primary", "red-lobster-7636/tf-demo-endpoint/primary", "tf-demo-endpoint/primary"},
		{"red-lobster-7636/tf-demo-endpoint", "red-lobster-7636/tf-demo-endpoint", "red-lobster-7636/tf-demo-endpoint"},
		// True rename: keep API value.
		{"old-name", "red-lobster-7636/new-name", "red-lobster-7636/new-name"},
		{"", "red-lobster-7636/tf-demo-endpoint", "red-lobster-7636/tf-demo-endpoint"},
	}
	for _, tc := range cases {
		if got := PreferConfiguredName(tc.configured, tc.api); got != tc.want {
			t.Errorf("PreferConfiguredName(%q, %q) = %q, want %q", tc.configured, tc.api, got, tc.want)
		}
	}
}

func TestNameSemanticallyEqual(t *testing.T) {
	t.Parallel()
	cases := []struct {
		a, b string
		want bool
	}{
		{"tf-demo-endpoint", "tf-demo-endpoint", true},
		{"tf-demo-endpoint", "red-lobster-7636/tf-demo-endpoint", true},
		{"red-lobster-7636/tf-demo-endpoint", "tf-demo-endpoint", true},
		{"primary", "red-lobster-7636/tf-demo-endpoint/primary", true},
		{"tf-demo-endpoint/primary", "red-lobster-7636/tf-demo-endpoint/primary", true},
		{"other", "red-lobster-7636/tf-demo-endpoint", false},
		{"proj/a/dep", "proj/b/dep", false},
		{"", "x", false},
	}
	for _, tc := range cases {
		if got := NameSemanticallyEqual(tc.a, tc.b); got != tc.want {
			t.Errorf("NameSemanticallyEqual(%q, %q) = %v, want %v", tc.a, tc.b, got, tc.want)
		}
	}
}

func TestBareName(t *testing.T) {
	t.Parallel()
	cases := []struct {
		in, want string
	}{
		{"primary", "primary"},
		{"proj/endpoint", "endpoint"},
		{"proj/endpoint/primary", "primary"},
		{"", ""},
	}
	for _, tc := range cases {
		if got := BareName(tc.in); got != tc.want {
			t.Errorf("BareName(%q) = %q, want %q", tc.in, got, tc.want)
		}
	}
}

func TestPreferConfiguredModel(t *testing.T) {
	t.Parallel()
	const (
		bare = "projects/p/models/m"
		rev  = "projects/p/models/m/revisions/rv_abc"
		other = "projects/p/models/m/revisions/rv_other"
	)
	cases := []struct {
		configured, api, want string
	}{
		{bare, rev, bare},
		{bare, other, bare}, // bare pin-latest matches any revision of same model
		{rev, rev, rev},
		{bare, bare, bare},
		{"", rev, rev},
		{"projects/p/models/other", rev, rev}, // different model → keep API
	}
	for _, tc := range cases {
		if got := PreferConfiguredModel(tc.configured, tc.api); got != tc.want {
			t.Errorf("PreferConfiguredModel(%q, %q) = %q, want %q", tc.configured, tc.api, got, tc.want)
		}
	}
}

func TestModelSemanticallyEqual(t *testing.T) {
	t.Parallel()
	const (
		bare = "projects/p/models/m"
		rev  = "projects/p/models/m/revisions/rv_abc"
		rev2 = "projects/p/models/m/revisions/rv_other"
	)
	cases := []struct {
		a, b string
		want bool
	}{
		{bare, bare, true},
		{bare, rev, true},
		{rev, bare, true},
		{rev, rev, true},
		{rev, rev2, false},
		{bare, "projects/p/models/other/revisions/rv_abc", false},
		{"", rev, false},
	}
	for _, tc := range cases {
		if got := ModelSemanticallyEqual(tc.a, tc.b); got != tc.want {
			t.Errorf("ModelSemanticallyEqual(%q, %q) = %v, want %v", tc.a, tc.b, got, tc.want)
		}
	}
}
