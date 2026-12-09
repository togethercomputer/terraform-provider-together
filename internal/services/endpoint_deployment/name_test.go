package endpoint_deployment

import (
	"testing"
)

func TestComposeManagedName(t *testing.T) {
	t.Parallel()
	cases := []struct {
		base, suffix, want string
	}{
		{"primary", "abc12", "primary-abc12"},
		{"", "abc12", "td-abc12"},
		{"  primary  ", " abc12 ", "primary-abc12"},
	}
	for _, tc := range cases {
		if got := composeManagedName(tc.base, tc.suffix); got != tc.want {
			t.Errorf("composeManagedName(%q,%q)=%q want %q", tc.base, tc.suffix, got, tc.want)
		}
	}
}

func TestConfigMatchesStateName(t *testing.T) {
	t.Parallel()
	cases := []struct {
		cfg, state string
		want       bool
	}{
		{"primary", "primary", true},
		{"primary", "proj/ep/primary", true},
		// PreferConfigured base matches managed API/state name-<suffix>.
		{"primary", "primary-a1b2c3d4e5", true},
		{"", "td-a1b2c3d4e5", true},
		{"", "primary", true}, // omitted name keeps any existing state identity
		{"", "", true},
		{"other", "primary", false},
		{"primary", "primaryother", false},
	}
	for _, tc := range cases {
		if got := configMatchesStateName(tc.cfg, tc.state); got != tc.want {
			t.Errorf("configMatchesStateName(%q,%q)=%v want %v", tc.cfg, tc.state, got, tc.want)
		}
	}
}

func TestManagedNameBase(t *testing.T) {
	t.Parallel()
	base, ok := managedNameBase("proj/ep/primary-deadbeef01", "deadbeef01")
	if !ok || base != "primary" {
		t.Fatalf("got base=%q ok=%v", base, ok)
	}
	if _, ok := managedNameBase("primary", "deadbeef01"); ok {
		t.Fatal("verbatim name must not parse as managed")
	}
	// Stacked trailing suffix peels once (heal path for prior bug).
	base, ok = managedNameBase("primary-aaa11bbb22-ccc33ddd44", "ccc33ddd44")
	if !ok || base != "primary-aaa11bbb22" {
		t.Fatalf("stacked peel got base=%q ok=%v", base, ok)
	}
	base, ok = managedNameBase("td-deadbeef01", "deadbeef01")
	if !ok || base != generatedNamePrefix {
		t.Fatalf("td managed base=%q ok=%v", base, ok)
	}
}

func TestGenerateNameSuffix(t *testing.T) {
	t.Parallel()
	a, err := generateNameSuffix()
	if err != nil || len(a) != nameSuffixBytes*2 {
		t.Fatalf("suffix=%q err=%v", a, err)
	}
	b, err := generateNameSuffix()
	if err != nil || a == b {
		t.Fatalf("expected distinct suffixes, got %q %q err=%v", a, b, err)
	}
}
