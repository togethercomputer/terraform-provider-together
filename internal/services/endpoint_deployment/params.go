package endpoint_deployment

import (
	"context"

	"github.com/hashicorp/terraform-plugin-framework/diag"
	"github.com/hashicorp/terraform-plugin-framework/types"
	"github.com/togethercomputer/together-go"
)

func buildAutoscalingParam(ctx context.Context, a *AutoscalingModel) (together.DeploymentAutoscalingParam, diag.Diagnostics) {
	var diags diag.Diagnostics
	if a == nil {
		return together.DeploymentAutoscalingParam{}, diags
	}
	out := together.DeploymentAutoscalingParam{
		MinReplicas: together.Int(a.MinReplicas.ValueInt64()),
	}
	if !a.MaxReplicas.IsNull() && !a.MaxReplicas.IsUnknown() {
		out.MaxReplicas = together.Int(a.MaxReplicas.ValueInt64())
	}
	if !a.ScaleUpWindow.IsNull() && !a.ScaleUpWindow.IsUnknown() && a.ScaleUpWindow.ValueString() != "" {
		out.ScaleUpWindow = together.String(a.ScaleUpWindow.ValueString())
	}
	if !a.ScaleDownWindow.IsNull() && !a.ScaleDownWindow.IsUnknown() && a.ScaleDownWindow.ValueString() != "" {
		out.ScaleDownWindow = together.String(a.ScaleDownWindow.ValueString())
	}
	if !a.ScaleToZeroWindow.IsNull() && !a.ScaleToZeroWindow.IsUnknown() && a.ScaleToZeroWindow.ValueString() != "" {
		out.ScaleToZeroWindow = together.String(a.ScaleToZeroWindow.ValueString())
	}

	if !a.ScalingMetrics.IsNull() && !a.ScalingMetrics.IsUnknown() {
		var metrics []ScalingMetricModel
		diags.Append(a.ScalingMetrics.ElementsAs(ctx, &metrics, false)...)
		if diags.HasError() {
			return out, diags
		}
		if len(metrics) > 0 {
			out.ScalingMetrics = make([]together.ScalingMetricParam, 0, len(metrics))
			for _, m := range metrics {
				sm := together.ScalingMetricParam{
					Name:   together.ScalingMetricName(m.Name.ValueString()),
					Type:   together.ScalingMetricType(m.Type.ValueString()),
					Target: m.Target.ValueFloat64(),
				}
				if !m.Percentile.IsNull() && !m.Percentile.IsUnknown() && m.Percentile.ValueString() != "" {
					sm.Percentile = together.String(m.Percentile.ValueString())
				}
				out.ScalingMetrics = append(out.ScalingMetrics, sm)
			}
		}
	}

	if rules, d := decodeScalingRules(ctx, a.ScaleUp); d.HasError() {
		diags.Append(d...)
		return out, diags
	} else if rules != nil {
		built, d := buildScalingRulesParam(ctx, rules)
		diags.Append(d...)
		if diags.HasError() {
			return out, diags
		}
		out.ScaleUp = built
	}

	if rules, d := decodeScalingRules(ctx, a.ScaleDown); d.HasError() {
		diags.Append(d...)
		return out, diags
	} else if rules != nil {
		built, d := buildScalingRulesParam(ctx, rules)
		diags.Append(d...)
		if diags.HasError() {
			return out, diags
		}
		out.ScaleDown = built
	}

	return out, diags
}

func buildScalingRulesParam(ctx context.Context, r *ScalingRulesModel) (together.ScalingRulesParam, diag.Diagnostics) {
	var diags diag.Diagnostics
	out := together.ScalingRulesParam{}
	if r == nil {
		return out, diags
	}
	if !r.SelectPolicy.IsNull() && !r.SelectPolicy.IsUnknown() && r.SelectPolicy.ValueString() != "" {
		out.SelectPolicy = together.ScalingRulesSelectPolicy(r.SelectPolicy.ValueString())
	}
	if !r.Policies.IsNull() && !r.Policies.IsUnknown() {
		var policies []ScalingPolicyModel
		diags.Append(r.Policies.ElementsAs(ctx, &policies, false)...)
		if diags.HasError() {
			return out, diags
		}
		if len(policies) > 0 {
			out.Policies = make([]together.ScalingPolicyParam, 0, len(policies))
			for _, p := range policies {
				out.Policies = append(out.Policies, together.ScalingPolicyParam{
					PeriodSeconds: p.PeriodSeconds.ValueInt64(),
					Type:          together.ScalingPolicyType(p.Type.ValueString()),
					Value:         p.Value.ValueInt64(),
				})
			}
		}
	}
	return out, diags
}

func buildPlacementParam(ctx context.Context, p *PlacementModel) (together.EndpointDeploymentNewParamsPlacementUnion, diag.Diagnostics) {
	var diags diag.Diagnostics
	if p == nil {
		return together.EndpointDeploymentNewParamsPlacementUnion{}, diags
	}
	if !p.Profile.IsNull() && !p.Profile.IsUnknown() && p.Profile.ValueString() != "" {
		return together.EndpointDeploymentNewParamsPlacementUnion{
			OfProfile: &together.EndpointDeploymentNewParamsPlacementProfile{
				Profile: p.Profile.ValueString(),
			},
		}, diags
	}
	inline, d := decodePlacementInline(ctx, p.Inline)
	diags.Append(d...)
	if diags.HasError() || inline == nil {
		return together.EndpointDeploymentNewParamsPlacementUnion{}, diags
	}
	cfg := together.DeploymentPlacementConfigParam{}
	if !inline.Constraint.IsNull() && !inline.Constraint.IsUnknown() && inline.Constraint.ValueString() != "" {
		cfg.Constraint = together.DeploymentPlacementConfigConstraint(inline.Constraint.ValueString())
	}
	if !inline.Regions.IsNull() && !inline.Regions.IsUnknown() {
		var regions []types.String
		diags.Append(inline.Regions.ElementsAs(ctx, &regions, false)...)
		if diags.HasError() {
			return together.EndpointDeploymentNewParamsPlacementUnion{}, diags
		}
		cfg.Regions = make([]string, 0, len(regions))
		for _, r := range regions {
			if !r.IsNull() && !r.IsUnknown() {
				cfg.Regions = append(cfg.Regions, r.ValueString())
			}
		}
	}
	if !inline.ComplianceHIPAA.IsNull() && !inline.ComplianceHIPAA.IsUnknown() {
		cfg.CompliancePolicy = together.DeploymentPlacementConfigCompliancePolicyParam{
			Hipaa: together.Bool(inline.ComplianceHIPAA.ValueBool()),
		}
	}
	return together.EndpointDeploymentNewParamsPlacementUnion{
		OfInline: &together.EndpointDeploymentNewParamsPlacementInline{
			Inline: cfg,
		},
	}, diags
}

func stringAttrSet(v types.String) bool {
	return !v.IsNull() && !v.IsUnknown() && v.ValueString() != ""
}
