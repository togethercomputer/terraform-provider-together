package model

import (
	"context"
	"testing"

	"github.com/hashicorp/terraform-plugin-framework/resource/schema/planmodifier"
	"github.com/hashicorp/terraform-plugin-framework/tfsdk"
	"github.com/hashicorp/terraform-plugin-framework/types"
	"github.com/hashicorp/terraform-plugin-go/tftypes"
	"github.com/togethercomputer/together-go"
)

func TestFlattenModel_seedsTypeFromWeightsOnImport(t *testing.T) {
	t.Parallel()

	cases := []struct {
		name        string
		weightsType together.ModelWeightsType
		want        string
	}{
		{"default→model", together.ModelWeightsTypeWeightsTypeDefault, "model"},
		{"speculator→model", together.ModelWeightsTypeWeightsTypeSpeculator, "model"},
		{"adapter→adapter", together.ModelWeightsTypeWeightsTypeAdapter, "adapter"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			data := &Model{
				// ImportState only sets id; type is null until Read/flatten.
				ID:   types.StringValue("mdl_1"),
				Type: types.StringNull(),
			}
			m := &together.Model{
				ID:             "mdl_1",
				ProjectID:      "proj",
				Name:           "proj/custom",
				OrganizationID: "org",
				BaseModelID:    "base_1",
				Weights:        together.ModelWeights{Type: tc.weightsType},
			}
			flattenModel(m, data)
			if data.Type.IsNull() || data.Type.ValueString() != tc.want {
				t.Fatalf("type=%v want %q (seeded from weights)", data.Type, tc.want)
			}
			if data.BaseModelID.ValueString() != "base_1" {
				t.Fatalf("base_model_id=%q", data.BaseModelID.ValueString())
			}
		})
	}
}

func TestFlattenModel_preservesKnownCreateOnlyType(t *testing.T) {
	t.Parallel()

	data := &Model{
		Type: types.StringValue("models"), // plural accepted by API
	}
	m := &together.Model{
		ID:        "mdl_1",
		ProjectID: "proj",
		Name:      "proj/custom",
		Weights:   together.ModelWeights{Type: together.ModelWeightsTypeWeightsTypeAdapter},
	}
	flattenModel(m, data)
	if data.Type.ValueString() != "models" {
		t.Fatalf("known type overwritten: got %q want models", data.Type.ValueString())
	}
}

func TestModelTypeSemanticallyEqual(t *testing.T) {
	t.Parallel()
	if !modelTypeSemanticallyEqual("model", "models") {
		t.Fatal("model ≅ models")
	}
	if !modelTypeSemanticallyEqual("adapter", "adapters") {
		t.Fatal("adapter ≅ adapters")
	}
	if modelTypeSemanticallyEqual("model", "adapter") {
		t.Fatal("model ≇ adapter")
	}
	if modelTypeSemanticallyEqual("", "model") {
		t.Fatal("empty must not equal model")
	}
}

func TestRequiresReplaceIfModelTypeChanged(t *testing.T) {
	t.Parallel()

	obj := tftypes.Object{AttributeTypes: map[string]tftypes.Type{"type": tftypes.String}}
	mod := requiresReplaceIfModelTypeChanged()

	cases := []struct {
		name   string
		config string
		state  *string // nil = null attr (import)
		wantRR bool
	}{
		{"import_null_state", "model", nil, false},
		{"identical", "model", strPtr("model"), false},
		{"plural_equivalent", "models", strPtr("model"), false},
		{"real_change", "adapter", strPtr("model"), true},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			stateAttr := tftypes.NewValue(tftypes.String, nil)
			stateVal := types.StringNull()
			if tc.state != nil {
				stateAttr = tftypes.NewValue(tftypes.String, *tc.state)
				stateVal = types.StringValue(*tc.state)
			}
			req := planmodifier.StringRequest{
				ConfigValue: types.StringValue(tc.config),
				PlanValue:   types.StringValue(tc.config),
				StateValue:  stateVal,
				State: tfsdk.State{Raw: tftypes.NewValue(obj, map[string]tftypes.Value{
					"type": stateAttr,
				})},
				Plan: tfsdk.Plan{Raw: tftypes.NewValue(obj, map[string]tftypes.Value{
					"type": tftypes.NewValue(tftypes.String, tc.config),
				})},
			}
			resp := &planmodifier.StringResponse{PlanValue: req.PlanValue}
			mod.PlanModifyString(context.Background(), req, resp)
			if resp.RequiresReplace != tc.wantRR {
				t.Fatalf("RequiresReplace=%v want %v", resp.RequiresReplace, tc.wantRR)
			}
		})
	}
}

func strPtr(s string) *string { return &s }
