package endpoint_deployment

import (
	"testing"

	"github.com/hashicorp/terraform-plugin-framework/types"
)

func TestDurationSemanticallyEqual(t *testing.T) {
	t.Parallel()
	cases := []struct {
		a, b string
		want bool
	}{
		{"5m", "5m", true},
		{"5m", "300s", true},
		{"300s", "5m0s", true},
		{"0s", "0", true}, // Go ParseDuration accepts bare "0"
		{"1m", "60s", true},
		{"5m", "10m", false},
		{"5m", "not-a-duration", false},
		{"", "5m", false},
		{"", "", true},
	}
	for _, tc := range cases {
		if got := DurationSemanticallyEqual(tc.a, tc.b); got != tc.want {
			t.Errorf("DurationSemanticallyEqual(%q, %q)=%v want %v", tc.a, tc.b, got, tc.want)
		}
	}
}

func TestPreferSemanticDuration(t *testing.T) {
	t.Parallel()
	prior := types.StringValue("5m")
	api := types.StringValue("300s")
	got := preferSemanticDuration(prior, api)
	if got.ValueString() != "5m" {
		t.Fatalf("equivalent duration should keep prior form, got %q", got.ValueString())
	}
	apiDiff := types.StringValue("10m")
	got = preferSemanticDuration(prior, apiDiff)
	if got.ValueString() != "10m" {
		t.Fatalf("different duration should take API, got %q", got.ValueString())
	}
	got = preferSemanticDuration(types.StringNull(), api)
	if got.ValueString() != "300s" {
		t.Fatalf("null prior should take API, got %v", got)
	}
}
