package endpoint_deployment

import (
	"context"
	"testing"

	"github.com/hashicorp/terraform-plugin-framework/attr"
	"github.com/hashicorp/terraform-plugin-framework/path"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema"
	"github.com/hashicorp/terraform-plugin-framework/schema/validator"
	"github.com/hashicorp/terraform-plugin-framework/types"
)

func TestPlacementOneOf_OmittedOK(t *testing.T) {
	t.Parallel()
	v := placementOneOfValidator()
	var resp validator.ObjectResponse
	v.ValidateObject(context.Background(), validator.ObjectRequest{
		Path:        path.Root("placement"),
		ConfigValue: types.ObjectNull(placementAttrTypes()),
	}, &resp)
	if resp.Diagnostics.HasError() {
		t.Fatalf("omitted placement must be valid, got: %v", resp.Diagnostics)
	}
}

// Schema-level: ResourceSchema's placement validators must accept null (omit = API default).
func TestResourceSchema_OmittedPlacementValid(t *testing.T) {
	t.Parallel()
	s := ResourceSchema(context.Background())
	attr, ok := s.Attributes["placement"].(schema.SingleNestedAttribute)
	if !ok {
		t.Fatal("placement must be SingleNestedAttribute")
	}
	if attr.Required || !attr.Optional || attr.Computed {
		t.Fatalf("placement: want Optional-only, got required=%v optional=%v computed=%v",
			attr.Required, attr.Optional, attr.Computed)
	}
	nullObj := types.ObjectNull(placementAttrTypes())
	for _, v := range attr.Validators {
		var resp validator.ObjectResponse
		v.ValidateObject(context.Background(), validator.ObjectRequest{
			Path:        path.Root("placement"),
			ConfigValue: nullObj,
		}, &resp)
		if resp.Diagnostics.HasError() {
			t.Fatalf("schema placement validators must accept omitted placement, got: %v", resp.Diagnostics)
		}
	}
}

func TestPlacementOneOf_ProfileOnlyOK(t *testing.T) {
	t.Parallel()
	v := placementOneOfValidator()
	obj, diags := types.ObjectValue(placementAttrTypes(), map[string]attr.Value{
		"profile": types.StringValue("pp_abc"),
		"inline":  types.ObjectNull(inlineAttrTypes()),
	})
	if diags.HasError() {
		t.Fatalf("ObjectValue: %v", diags)
	}
	var resp validator.ObjectResponse
	v.ValidateObject(context.Background(), validator.ObjectRequest{
		Path:        path.Root("placement"),
		ConfigValue: obj,
	}, &resp)
	if resp.Diagnostics.HasError() {
		t.Fatalf("profile-only placement must be valid, got: %v", resp.Diagnostics)
	}
}

func TestPlacementOneOf_EmptyObjectError(t *testing.T) {
	t.Parallel()
	v := placementOneOfValidator()
	obj, diags := types.ObjectValue(placementAttrTypes(), map[string]attr.Value{
		"profile": types.StringNull(),
		"inline":  types.ObjectNull(inlineAttrTypes()),
	})
	if diags.HasError() {
		t.Fatalf("ObjectValue: %v", diags)
	}
	var resp validator.ObjectResponse
	v.ValidateObject(context.Background(), validator.ObjectRequest{
		Path:        path.Root("placement"),
		ConfigValue: obj,
	}, &resp)
	if !resp.Diagnostics.HasError() {
		t.Fatal("empty placement object must error")
	}
}

func TestPlacementOneOf_BothError(t *testing.T) {
	t.Parallel()
	v := placementOneOfValidator()
	inline, diags := types.ObjectValue(inlineAttrTypes(), map[string]attr.Value{
		"regions":    types.ListNull(types.StringType),
		"constraint": types.StringValue("ENFORCEMENT_PREFERRED"),
		"hipaa":      types.BoolNull(),
	})
	if diags.HasError() {
		t.Fatalf("inline ObjectValue: %v", diags)
	}
	obj, diags := types.ObjectValue(placementAttrTypes(), map[string]attr.Value{
		"profile": types.StringValue("pp_abc"),
		"inline":  inline,
	})
	if diags.HasError() {
		t.Fatalf("ObjectValue: %v", diags)
	}
	var resp validator.ObjectResponse
	v.ValidateObject(context.Background(), validator.ObjectRequest{
		Path:        path.Root("placement"),
		ConfigValue: obj,
	}, &resp)
	if !resp.Diagnostics.HasError() {
		t.Fatal("profile+inline must error")
	}
}

func placementAttrTypes() map[string]attr.Type {
	return map[string]attr.Type{
		"profile": types.StringType,
		"inline":  types.ObjectType{AttrTypes: inlineAttrTypes()},
	}
}

func inlineAttrTypes() map[string]attr.Type {
	return map[string]attr.Type{
		"regions":    types.ListType{ElemType: types.StringType},
		"constraint": types.StringType,
		"hipaa":      types.BoolType,
	}
}
