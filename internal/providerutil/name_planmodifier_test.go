package providerutil

import (
	"context"
	"testing"

	"github.com/hashicorp/terraform-plugin-framework/resource/schema/planmodifier"
	"github.com/hashicorp/terraform-plugin-framework/tfsdk"
	"github.com/hashicorp/terraform-plugin-framework/types"
	"github.com/hashicorp/terraform-plugin-go/tftypes"
)

func TestRequiresReplaceIfLogicalNameChanged(t *testing.T) {
	t.Parallel()

	schema := tftypes.Object{
		AttributeTypes: map[string]tftypes.Type{"name": tftypes.String},
	}
	mod := RequiresReplaceIfLogicalNameChanged()

	cases := []struct {
		name    string
		config  string
		state   string
		wantRR  bool
		create  bool // null state = create
		destroy bool // null plan = destroy
	}{
		{"identical", "primary", "primary", false, false, false},
		{"bare_vs_qualified", "primary", "proj/ep/primary", false, false, false},
		{"qualified_vs_bare", "proj/ep/primary", "primary", false, false, false},
		{"endpoint_suffix", "my-ep", "slug/my-ep", false, false, false},
		{"true_rename", "new-name", "slug/old-name", true, false, false},
		{"create_skips", "primary", "", false, true, false},
		{"destroy_skips", "", "primary", false, false, true},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			var stateRaw, planRaw tftypes.Value
			if tc.create {
				stateRaw = tftypes.NewValue(schema, nil)
			} else {
				stateRaw = tftypes.NewValue(schema, map[string]tftypes.Value{
					"name": tftypes.NewValue(tftypes.String, tc.state),
				})
			}
			if tc.destroy {
				planRaw = tftypes.NewValue(schema, nil)
			} else {
				planRaw = tftypes.NewValue(schema, map[string]tftypes.Value{
					"name": tftypes.NewValue(tftypes.String, tc.config),
				})
			}

			req := planmodifier.StringRequest{
				ConfigValue: types.StringValue(tc.config),
				PlanValue:   types.StringValue(tc.config),
				StateValue:  types.StringValue(tc.state),
				State:       tfsdk.State{Raw: stateRaw},
				Plan:        tfsdk.Plan{Raw: planRaw},
			}
			if tc.create {
				req.StateValue = types.StringNull()
			}
			if tc.destroy {
				req.PlanValue = types.StringNull()
				req.ConfigValue = types.StringNull()
			}

			resp := &planmodifier.StringResponse{PlanValue: req.PlanValue}
			mod.PlanModifyString(context.Background(), req, resp)
			if resp.RequiresReplace != tc.wantRR {
				t.Fatalf("RequiresReplace=%v, want %v", resp.RequiresReplace, tc.wantRR)
			}
		})
	}
}
