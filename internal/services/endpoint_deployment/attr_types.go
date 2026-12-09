package endpoint_deployment

import (
	"github.com/hashicorp/terraform-plugin-framework/attr"
	"github.com/hashicorp/terraform-plugin-framework/types"
)

func scalingMetricAttrTypes() map[string]attr.Type {
	return map[string]attr.Type{
		"name":       types.StringType,
		"type":       types.StringType,
		"target":     types.Float64Type,
		"percentile": types.StringType,
	}
}

func scalingMetricObjectType() types.ObjectType {
	return types.ObjectType{AttrTypes: scalingMetricAttrTypes()}
}

func scalingPolicyAttrTypes() map[string]attr.Type {
	return map[string]attr.Type{
		"period_seconds": types.Int64Type,
		"type":           types.StringType,
		"value":          types.Int64Type,
	}
}

func scalingPolicyObjectType() types.ObjectType {
	return types.ObjectType{AttrTypes: scalingPolicyAttrTypes()}
}

func scalingRulesAttrTypes() map[string]attr.Type {
	return map[string]attr.Type{
		"select_policy": types.StringType,
		"policies":      types.ListType{ElemType: scalingPolicyObjectType()},
	}
}

func placementInlineAttrTypes() map[string]attr.Type {
	return map[string]attr.Type{
		"regions":    types.ListType{ElemType: types.StringType},
		"constraint": types.StringType,
		"hipaa":      types.BoolType,
	}
}
