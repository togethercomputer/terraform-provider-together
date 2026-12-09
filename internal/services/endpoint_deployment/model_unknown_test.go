package endpoint_deployment

import (
	"context"
	"testing"

	"github.com/hashicorp/terraform-plugin-framework/tfsdk"
	"github.com/hashicorp/terraform-plugin-framework/types"
	"github.com/hashicorp/terraform-plugin-go/tftypes"
)

// Optional+Computed nested lists/objects must round-trip Unknown through Plan.Get
// into Model (types.List / types.Object), not []T / *Struct.
func TestAutoscalingModel_AcceptsUnknownNested(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	schema := ResourceSchema(ctx)

	configTypes := map[string]tftypes.Type{
		"id":                                  tftypes.String,
		"endpoint_id":                         tftypes.String,
		"project_id":                          tftypes.String,
		"name":                                tftypes.String,
		"model":                               tftypes.String,
		"config":                              tftypes.String,
		"inactive_timeout":                    tftypes.Number,
		"max_concurrent_requests_per_replica": tftypes.String,
		"placement":                           tftypes.Object{AttributeTypes: map[string]tftypes.Type{}},
		"autoscaling": tftypes.Object{
			AttributeTypes: map[string]tftypes.Type{
				"min_replicas":         tftypes.Number,
				"max_replicas":         tftypes.Number,
				"scale_up_window":      tftypes.String,
				"scale_down_window":    tftypes.String,
				"scale_to_zero_window": tftypes.String,
				"scaling_metrics": tftypes.List{
					ElementType: tftypes.Object{
						AttributeTypes: map[string]tftypes.Type{
							"name":       tftypes.String,
							"type":       tftypes.String,
							"target":     tftypes.Number,
							"percentile": tftypes.String,
						},
					},
				},
				"scale_up": tftypes.Object{
					AttributeTypes: map[string]tftypes.Type{
						"select_policy": tftypes.String,
						"policies": tftypes.List{
							ElementType: tftypes.Object{
								AttributeTypes: map[string]tftypes.Type{
									"period_seconds": tftypes.Number,
									"type":           tftypes.String,
									"value":          tftypes.Number,
								},
							},
						},
					},
				},
				"scale_down": tftypes.Object{
					AttributeTypes: map[string]tftypes.Type{
						"select_policy": tftypes.String,
						"policies": tftypes.List{
							ElementType: tftypes.Object{
								AttributeTypes: map[string]tftypes.Type{
									"period_seconds": tftypes.Number,
									"type":           tftypes.String,
									"value":          tftypes.Number,
								},
							},
						},
					},
				},
			},
		},
		"traffic_weight":   tftypes.Number,
		"wait_for_ready":   tftypes.Bool,
		"hardware":         tftypes.String,
		"traffic_mode":     tftypes.String,
		"status_state":     tftypes.String,
		"status_message":   tftypes.String,
		"ready_replicas":   tftypes.Number,
		"desired_replicas": tftypes.Number,
		"created_at":       tftypes.String,
		"updated_at":       tftypes.String,
		"timeouts": tftypes.Object{
			AttributeTypes: map[string]tftypes.Type{
				"create": tftypes.String,
				"delete": tftypes.String,
			},
		},
	}

	raw := map[string]tftypes.Value{
		"id":                                  tftypes.NewValue(tftypes.String, "dep_1"),
		"endpoint_id":                         tftypes.NewValue(tftypes.String, "ep_1"),
		"project_id":                          tftypes.NewValue(tftypes.String, nil),
		"name":                                tftypes.NewValue(tftypes.String, "primary"),
		"model":                               tftypes.NewValue(tftypes.String, "projects/p/models/m"),
		"config":                              tftypes.NewValue(tftypes.String, "projects/p/configs/c"),
		"inactive_timeout":                    tftypes.NewValue(tftypes.Number, nil),
		"max_concurrent_requests_per_replica": tftypes.NewValue(tftypes.String, nil),
		"placement":                           tftypes.NewValue(configTypes["placement"], nil),
		"autoscaling": tftypes.NewValue(configTypes["autoscaling"], map[string]tftypes.Value{
			"min_replicas":         tftypes.NewValue(tftypes.Number, 1),
			"max_replicas":         tftypes.NewValue(tftypes.Number, tftypes.UnknownValue),
			"scale_up_window":      tftypes.NewValue(tftypes.String, tftypes.UnknownValue),
			"scale_down_window":    tftypes.NewValue(tftypes.String, tftypes.UnknownValue),
			"scale_to_zero_window": tftypes.NewValue(tftypes.String, tftypes.UnknownValue),
			"scaling_metrics":      tftypes.NewValue(configTypes["autoscaling"].(tftypes.Object).AttributeTypes["scaling_metrics"], tftypes.UnknownValue),
			"scale_up":             tftypes.NewValue(configTypes["autoscaling"].(tftypes.Object).AttributeTypes["scale_up"], tftypes.UnknownValue),
			"scale_down":           tftypes.NewValue(configTypes["autoscaling"].(tftypes.Object).AttributeTypes["scale_down"], tftypes.UnknownValue),
		}),
		"traffic_weight":   tftypes.NewValue(tftypes.Number, 1),
		"wait_for_ready":   tftypes.NewValue(tftypes.Bool, false),
		"hardware":         tftypes.NewValue(tftypes.String, tftypes.UnknownValue),
		"traffic_mode":     tftypes.NewValue(tftypes.String, tftypes.UnknownValue),
		"status_state":     tftypes.NewValue(tftypes.String, tftypes.UnknownValue),
		"status_message":   tftypes.NewValue(tftypes.String, tftypes.UnknownValue),
		"ready_replicas":   tftypes.NewValue(tftypes.Number, tftypes.UnknownValue),
		"desired_replicas": tftypes.NewValue(tftypes.Number, tftypes.UnknownValue),
		"created_at":       tftypes.NewValue(tftypes.String, tftypes.UnknownValue),
		"updated_at":       tftypes.NewValue(tftypes.String, tftypes.UnknownValue),
		"timeouts":         tftypes.NewValue(configTypes["timeouts"], nil),
	}

	state := tfsdk.State{
		Schema: schema,
		Raw:    tftypes.NewValue(tftypes.Object{AttributeTypes: configTypes}, raw),
	}

	var data Model
	diags := state.Get(ctx, &data)
	if diags.HasError() {
		t.Fatalf("State.Get with unknown nested autoscaling attrs failed: %v", diags)
	}
	if data.Autoscaling == nil {
		t.Fatal("autoscaling must be present")
	}
	if !data.Autoscaling.ScalingMetrics.IsUnknown() {
		t.Fatalf("scaling_metrics: want Unknown, got %#v", data.Autoscaling.ScalingMetrics)
	}
	if !data.Autoscaling.ScaleUp.IsUnknown() {
		t.Fatalf("scale_up: want Unknown, got %#v", data.Autoscaling.ScaleUp)
	}
	if !data.Autoscaling.ScaleDown.IsUnknown() {
		t.Fatalf("scale_down: want Unknown, got %#v", data.Autoscaling.ScaleDown)
	}
}

func TestBuildAutoscalingParam_SkipsUnknownNested(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	a := &AutoscalingModel{
		MinReplicas:       types.Int64Value(1),
		MaxReplicas:       types.Int64Unknown(),
		ScaleUpWindow:     types.StringUnknown(),
		ScaleDownWindow:   types.StringUnknown(),
		ScaleToZeroWindow: types.StringUnknown(),
		ScalingMetrics:    types.ListUnknown(scalingMetricObjectType()),
		ScaleUp:           types.ObjectUnknown(scalingRulesAttrTypes()),
		ScaleDown:         types.ObjectUnknown(scalingRulesAttrTypes()),
	}
	param, diags := buildAutoscalingParam(ctx, a)
	if diags.HasError() {
		t.Fatalf("buildAutoscalingParam: %v", diags)
	}
	if len(param.ScalingMetrics) != 0 {
		t.Fatalf("unknown scaling_metrics must be omitted from API params, got %d", len(param.ScalingMetrics))
	}
}
