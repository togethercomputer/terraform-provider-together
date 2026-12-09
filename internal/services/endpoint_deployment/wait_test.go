package endpoint_deployment

import (
	"testing"

	"github.com/hashicorp/terraform-plugin-framework/types"
)

func TestWaitForReadyEnabled(t *testing.T) {
	t.Parallel()
	cases := []struct {
		name string
		val  types.Bool
		want bool
	}{
		{"null", types.BoolNull(), false},
		{"unknown", types.BoolUnknown(), false},
		{"false", types.BoolValue(false), false},
		{"true", types.BoolValue(true), true},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			got := waitForReadyEnabled(Model{WaitForReady: tc.val})
			if got != tc.want {
				t.Fatalf("got %v want %v", got, tc.want)
			}
		})
	}
}
