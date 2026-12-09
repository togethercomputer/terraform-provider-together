package endpoint

import (
	"context"
	"testing"

	"github.com/hashicorp/terraform-plugin-framework/resource/schema/planmodifier"
	"github.com/hashicorp/terraform-plugin-framework/types"
)

func TestRejectEndpointNameChange(t *testing.T) {
	t.Parallel()
	mod := rejectEndpointNameChangeModifier()

	cases := []struct {
		name       string
		config     types.String
		state      types.String
		plan       types.String
		wantError  bool
		wantPlan   string // empty = unchanged expectation skipped
		checkPlan  bool
	}{
		{
			name:      "create_ok",
			config:    types.StringValue("ep"),
			state:     types.StringNull(),
			plan:      types.StringValue("ep"),
			wantError: false,
		},
		{
			name:      "destroy_ok",
			config:    types.StringNull(),
			state:     types.StringValue("ep"),
			plan:      types.StringNull(),
			wantError: false,
		},
		{
			name:      "identical_ok",
			config:    types.StringValue("ep"),
			state:     types.StringValue("ep"),
			plan:      types.StringValue("ep"),
			wantError: false,
			wantPlan:  "ep",
			checkPlan: true,
		},
		{
			name:      "bare_vs_qualified_ok",
			config:    types.StringValue("ep"),
			state:     types.StringValue("slug/ep"),
			plan:      types.StringValue("ep"),
			wantError: false,
			wantPlan:  "ep",
			checkPlan: true,
		},
		{
			name:      "rename_errors",
			config:    types.StringValue("new-ep"),
			state:     types.StringValue("slug/old-ep"),
			plan:      types.StringValue("new-ep"),
			wantError: true,
		},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			req := planmodifier.StringRequest{
				ConfigValue: tc.config,
				StateValue:  tc.state,
				PlanValue:   tc.plan,
			}
			resp := &planmodifier.StringResponse{PlanValue: tc.plan}
			mod.PlanModifyString(context.Background(), req, resp)
			gotErr := resp.Diagnostics.HasError()
			if gotErr != tc.wantError {
				t.Fatalf("HasError=%v want %v; diags=%v", gotErr, tc.wantError, resp.Diagnostics)
			}
			if tc.checkPlan && !tc.wantError {
				if resp.PlanValue.IsNull() || resp.PlanValue.ValueString() != tc.wantPlan {
					t.Fatalf("PlanValue=%v want %q", resp.PlanValue, tc.wantPlan)
				}
			}
		})
	}
}
