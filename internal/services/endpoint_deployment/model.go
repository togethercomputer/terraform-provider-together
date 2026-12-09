package endpoint_deployment

import (
	"context"

	"github.com/hashicorp/terraform-plugin-framework-timeouts/resource/timeouts"
	"github.com/hashicorp/terraform-plugin-framework/attr"
	"github.com/hashicorp/terraform-plugin-framework/diag"
	"github.com/hashicorp/terraform-plugin-framework/types"
	"github.com/hashicorp/terraform-plugin-framework/types/basetypes"
	"github.com/togethercomputer/terraform-provider-together/internal/providerutil"
	"github.com/togethercomputer/together-go"
)

// Leaf nested-object element types (used with types.List ElementsAs).
type ScalingPolicyModel struct {
	PeriodSeconds types.Int64  `tfsdk:"period_seconds"`
	Type          types.String `tfsdk:"type"`
	Value         types.Int64  `tfsdk:"value"`
}

type ScalingRulesModel struct {
	SelectPolicy types.String `tfsdk:"select_policy"`
	Policies     types.List   `tfsdk:"policies"` // ListNestedObject of ScalingPolicyModel
}

type ScalingMetricModel struct {
	Name       types.String  `tfsdk:"name"`
	Type       types.String  `tfsdk:"type"`
	Target     types.Float64 `tfsdk:"target"`
	Percentile types.String  `tfsdk:"percentile"`
}

type AutoscalingModel struct {
	MinReplicas       types.Int64  `tfsdk:"min_replicas"`
	MaxReplicas       types.Int64  `tfsdk:"max_replicas"`
	ScaleUpWindow     types.String `tfsdk:"scale_up_window"`
	ScaleDownWindow   types.String `tfsdk:"scale_down_window"`
	ScaleToZeroWindow types.String `tfsdk:"scale_to_zero_window"`
	// Optional+Computed nested attrs must be Framework valuables so Unknown is legal at plan.
	ScalingMetrics types.List   `tfsdk:"scaling_metrics"` // ListNestedObject of ScalingMetricModel
	ScaleUp        types.Object `tfsdk:"scale_up"`
	ScaleDown      types.Object `tfsdk:"scale_down"`
}

type PlacementInlineModel struct {
	Regions         types.List   `tfsdk:"regions"` // List of String
	Constraint      types.String `tfsdk:"constraint"`
	ComplianceHIPAA types.Bool   `tfsdk:"hipaa"`
}

type PlacementModel struct {
	Profile types.String `tfsdk:"profile"`
	Inline  types.Object `tfsdk:"inline"`
}

type Model struct {
	ID                              types.String      `tfsdk:"id"`
	EndpointID                      types.String      `tfsdk:"endpoint_id"`
	ProjectID                       types.String      `tfsdk:"project_id"`
	Name                            types.String      `tfsdk:"name"`
	Model                           types.String      `tfsdk:"model"`
	Config                          types.String      `tfsdk:"config"`
	InactiveTimeout                 types.Int64       `tfsdk:"inactive_timeout"`
	MaxConcurrentRequestsPerReplica types.String      `tfsdk:"max_concurrent_requests_per_replica"`
	Placement                       *PlacementModel   `tfsdk:"placement"`
	Autoscaling                     *AutoscalingModel `tfsdk:"autoscaling"`
	TrafficWeight                   types.Float64     `tfsdk:"traffic_weight"`
	WaitForReady                    types.Bool        `tfsdk:"wait_for_ready"`
	Hardware                        types.String      `tfsdk:"hardware"`
	TrafficMode                     types.String      `tfsdk:"traffic_mode"`
	StatusState                     types.String      `tfsdk:"status_state"`
	StatusMessage                   types.String      `tfsdk:"status_message"`
	ReadyReplicas                   types.Int64       `tfsdk:"ready_replicas"`
	DesiredReplicas                 types.Int64       `tfsdk:"desired_replicas"`
	CreatedAt                       types.String      `tfsdk:"created_at"`
	UpdatedAt                       types.String      `tfsdk:"updated_at"`
	Timeouts                        timeouts.Value    `tfsdk:"timeouts"`
}

// flattenMode controls whether rewrite-prone attrs take the API (Read /
// refresh drift) or keep known plan values (Create/Update/swap apply pin).
type flattenMode int

const (
	// flattenRead takes API for traffic/autoscaling/inactive/max_concurrent/
	// placement so console drift is visible. Semantic-equality keep for
	// model/name/duration equivalents only. Config takes API when it
	// round-trips (exact match) or on Read; pin keeps prior when echo differs.
	flattenRead flattenMode = iota
	// flattenPinPlan keeps known prior/plan for rewrite-prone attrs after
	// Create/Update/swap so apply state matches the plan (no inconsistent-result).
	flattenPinPlan
)

// flattenDeployment maps API fields into state for Read/Import. Returns the
// opaque etag for private-state storage (not exposed in the schema).
//
// API-first for rewrite-prone attrs; PreferConfigured only via semantic
// equality (model revision, name base, duration equivalents). Live computed
// (status/replicas/…) always take API.
func flattenDeployment(dep *together.EndpointDeployment, data *Model) string {
	return flattenDeploymentMode(dep, data, flattenRead)
}

// flattenDeploymentPinPlan maps API fields then pins known plan values for
// rewrite-prone attrs. Used after Create/Update/swap refresh so apply results
// match the plan without silencing later Read drift.
func flattenDeploymentPinPlan(dep *together.EndpointDeployment, data *Model) string {
	return flattenDeploymentMode(dep, data, flattenPinPlan)
}

func flattenDeploymentMode(dep *together.EndpointDeployment, data *Model, mode flattenMode) string {
	configuredName := ""
	if !data.Name.IsNull() && !data.Name.IsUnknown() {
		configuredName = data.Name.ValueString()
	}
	configuredModel := ""
	if !data.Model.IsNull() && !data.Model.IsUnknown() {
		configuredModel = data.Model.ValueString()
	}
	configuredConfig := data.Config
	configuredInactive := data.InactiveTimeout
	configuredMaxConc := data.MaxConcurrentRequestsPerReplica
	configuredAutoscaling := data.Autoscaling
	configuredPlacement := data.Placement

	data.ID = types.StringValue(dep.ID)
	data.EndpointID = types.StringValue(dep.EndpointID)
	data.ProjectID = types.StringValue(dep.ProjectID)
	// name / model: semantic PreferConfigured (bare vs qualified / revision).
	data.Name = types.StringValue(preferDeploymentConfiguredName(configuredName, dep.Name))
	data.Model = types.StringValue(providerutil.PreferConfiguredModel(configuredModel, dep.Model))
	data.Config = resolveConfigAttr(configuredConfig, dep.Config, mode)
	data.Hardware = types.StringValue(dep.Hardware)
	// Live computed fields must always become Known in state (never leave plan Unknown).
	data.TrafficMode = types.StringValue(string(dep.TrafficMode))
	data.StatusState = types.StringValue(string(dep.Status.State))
	data.StatusMessage = types.StringValue(dep.Status.Message)
	data.ReadyReplicas = types.Int64Value(dep.Status.ReadyReplicas)
	data.DesiredReplicas = types.Int64Value(dep.DesiredReplicas)

	apiAutoscaling := flattenAutoscaling(dep.Autoscaling.DeploymentAutoscaling)
	apiPlacement := flattenPlacement(dep.Placement)

	if mode == flattenPinPlan {
		// Apply-time pin: keep known plan over API rewrite for rewrite-prone attrs.
		if !configuredInactive.IsNull() && !configuredInactive.IsUnknown() {
			data.InactiveTimeout = configuredInactive
		} else {
			data.InactiveTimeout = types.Int64Value(dep.InactiveTimeout)
		}
		data.MaxConcurrentRequestsPerReplica = resolveMaxConcurrentPin(configuredMaxConc, dep.MaxConcurrentRequestsPerReplica)
		data.Autoscaling = preferConfiguredAutoscaling(configuredAutoscaling, apiAutoscaling)
		data.Placement = preferConfiguredPlacement(configuredPlacement, apiPlacement)
	} else {
		// Read: take API so console drift is visible.
		data.InactiveTimeout = types.Int64Value(dep.InactiveTimeout)
		if dep.MaxConcurrentRequestsPerReplica != "" {
			data.MaxConcurrentRequestsPerReplica = types.StringValue(dep.MaxConcurrentRequestsPerReplica)
		} else if configuredMaxConc.IsUnknown() {
			data.MaxConcurrentRequestsPerReplica = types.StringNull()
		} else if stringAttrSet(configuredMaxConc) {
			// API omitted — keep prior rather than inventing null over a known value.
			data.MaxConcurrentRequestsPerReplica = configuredMaxConc
		} else {
			data.MaxConcurrentRequestsPerReplica = types.StringNull()
		}
		data.Autoscaling = mergeAutoscalingRead(configuredAutoscaling, apiAutoscaling)
		// placement unset (Import/Read): seed from API so a matching placement
		// block does not trigger a swap on the first apply.
		data.Placement = apiPlacement
	}
	if !dep.CreatedAt.IsZero() {
		data.CreatedAt = types.StringValue(dep.CreatedAt.UTC().Format("2006-01-02T15:04:05Z07:00"))
	} else if data.CreatedAt.IsUnknown() {
		data.CreatedAt = types.StringNull()
	}
	if !dep.UpdatedAt.IsZero() {
		data.UpdatedAt = types.StringValue(dep.UpdatedAt.UTC().Format("2006-01-02T15:04:05Z07:00"))
	} else {
		// Prefer null over leaving plan Unknown in the apply result object.
		data.UpdatedAt = types.StringNull()
	}
	return dep.Etag
}

// resolveConfigAttr: config revision IDs are opaque strings. When API echoes the
// prior value (round-trip), take API. When echo differs: Read takes API (drift);
// Pin keeps prior (non-round-trip after write → avoid inconsistent-result).
func resolveConfigAttr(prior types.String, api string, mode flattenMode) types.String {
	if !stringAttrSet(prior) {
		if api != "" {
			return types.StringValue(api)
		}
		if prior.IsUnknown() {
			return types.StringNull()
		}
		return prior
	}
	if api == "" {
		return prior
	}
	if prior.ValueString() == api {
		return types.StringValue(api)
	}
	if mode == flattenPinPlan {
		return prior
	}
	return types.StringValue(api)
}

func resolveMaxConcurrentPin(prior types.String, api string) types.String {
	if stringAttrSet(prior) {
		return prior
	}
	if api != "" {
		return types.StringValue(api)
	}
	if prior.IsUnknown() {
		return types.StringNull()
	}
	return prior
}

// preferConfiguredAutoscaling keeps known plan/config autoscaling fields over
// API echo (defaults / rewritten windows/metrics) so apply matches plan.
func preferConfiguredAutoscaling(configured, api *AutoscalingModel) *AutoscalingModel {
	if configured == nil {
		return api
	}
	if api == nil {
		return configured
	}
	out := &AutoscalingModel{
		MinReplicas:       preferConfiguredInt64(configured.MinReplicas, api.MinReplicas),
		MaxReplicas:       preferConfiguredInt64(configured.MaxReplicas, api.MaxReplicas),
		ScaleUpWindow:     preferConfiguredString(configured.ScaleUpWindow, api.ScaleUpWindow),
		ScaleDownWindow:   preferConfiguredString(configured.ScaleDownWindow, api.ScaleDownWindow),
		ScaleToZeroWindow: preferConfiguredString(configured.ScaleToZeroWindow, api.ScaleToZeroWindow),
		ScalingMetrics:    preferConfiguredList(configured.ScalingMetrics, api.ScalingMetrics),
		ScaleUp:           preferConfiguredObject(configured.ScaleUp, api.ScaleUp),
		ScaleDown:         preferConfiguredObject(configured.ScaleDown, api.ScaleDown),
	}
	return out
}

// mergeAutoscalingRead takes API autoscaling, keeping prior duration string
// forms only when they are semantically equal (no plan thrash on 5m vs 300s).
func mergeAutoscalingRead(prior, api *AutoscalingModel) *AutoscalingModel {
	if api == nil {
		return prior
	}
	if prior == nil {
		return api
	}
	out := *api
	out.ScaleUpWindow = preferSemanticDuration(prior.ScaleUpWindow, api.ScaleUpWindow)
	out.ScaleDownWindow = preferSemanticDuration(prior.ScaleDownWindow, api.ScaleDownWindow)
	out.ScaleToZeroWindow = preferSemanticDuration(prior.ScaleToZeroWindow, api.ScaleToZeroWindow)
	return &out
}

func preferConfiguredPlacement(configured, api *PlacementModel) *PlacementModel {
	if configured == nil {
		return api
	}
	if api == nil {
		return configured
	}
	return &PlacementModel{
		Profile: preferConfiguredString(configured.Profile, api.Profile),
		Inline:  preferConfiguredObject(configured.Inline, api.Inline),
	}
}

func preferConfiguredString(configured, api types.String) types.String {
	if !configured.IsNull() && !configured.IsUnknown() {
		return configured
	}
	return api
}

func preferConfiguredInt64(configured, api types.Int64) types.Int64 {
	if !configured.IsNull() && !configured.IsUnknown() {
		return configured
	}
	return api
}

func preferConfiguredList(configured, api types.List) types.List {
	if !configured.IsNull() && !configured.IsUnknown() {
		return configured
	}
	return api
}

func preferConfiguredObject(configured, api types.Object) types.Object {
	if !configured.IsNull() && !configured.IsUnknown() {
		return configured
	}
	return api
}

func flattenAutoscaling(a together.DeploymentAutoscaling) *AutoscalingModel {
	out := &AutoscalingModel{
		MinReplicas:       types.Int64Value(a.MinReplicas),
		MaxReplicas:       types.Int64Value(a.MaxReplicas),
		ScaleUpWindow:     stringOrNull(a.ScaleUpWindow),
		ScaleDownWindow:   stringOrNull(a.ScaleDownWindow),
		ScaleToZeroWindow: stringOrNull(a.ScaleToZeroWindow),
		ScalingMetrics:    types.ListNull(scalingMetricObjectType()),
		ScaleUp:           types.ObjectNull(scalingRulesAttrTypes()),
		ScaleDown:         types.ObjectNull(scalingRulesAttrTypes()),
	}
	if len(a.ScalingMetrics) > 0 {
		elems := make([]attr.Value, 0, len(a.ScalingMetrics))
		for _, m := range a.ScalingMetrics {
			percentile := types.StringNull()
			if m.Percentile != "" {
				percentile = types.StringValue(m.Percentile)
			}
			obj, diags := types.ObjectValue(scalingMetricAttrTypes(), map[string]attr.Value{
				"name":       types.StringValue(string(m.Name)),
				"type":       types.StringValue(string(m.Type)),
				"target":     types.Float64Value(m.Target),
				"percentile": percentile,
			})
			if diags.HasError() {
				continue
			}
			elems = append(elems, obj)
		}
		list, diags := types.ListValue(scalingMetricObjectType(), elems)
		if !diags.HasError() {
			out.ScalingMetrics = list
		}
	}
	if obj, ok := flattenScalingRulesObject(a.ScaleUp); ok {
		out.ScaleUp = obj
	}
	if obj, ok := flattenScalingRulesObject(a.ScaleDown); ok {
		out.ScaleDown = obj
	}
	return out
}

func flattenScalingRulesObject(r together.ScalingRules) (types.Object, bool) {
	if r.SelectPolicy == "" && len(r.Policies) == 0 {
		return types.ObjectNull(scalingRulesAttrTypes()), false
	}
	selectPolicy := types.StringNull()
	if r.SelectPolicy != "" {
		selectPolicy = types.StringValue(string(r.SelectPolicy))
	}
	policies := types.ListNull(scalingPolicyObjectType())
	if len(r.Policies) > 0 {
		elems := make([]attr.Value, 0, len(r.Policies))
		for _, p := range r.Policies {
			obj, diags := types.ObjectValue(scalingPolicyAttrTypes(), map[string]attr.Value{
				"period_seconds": types.Int64Value(p.PeriodSeconds),
				"type":           types.StringValue(string(p.Type)),
				"value":          types.Int64Value(p.Value),
			})
			if diags.HasError() {
				continue
			}
			elems = append(elems, obj)
		}
		list, diags := types.ListValue(scalingPolicyObjectType(), elems)
		if !diags.HasError() {
			policies = list
		}
	}
	obj, diags := types.ObjectValue(scalingRulesAttrTypes(), map[string]attr.Value{
		"select_policy": selectPolicy,
		"policies":      policies,
	})
	if diags.HasError() {
		return types.ObjectNull(scalingRulesAttrTypes()), false
	}
	return obj, true
}

func flattenPlacement(p together.EndpointDeploymentPlacementUnion) *PlacementModel {
	if p.Profile != "" {
		return &PlacementModel{
			Profile: types.StringValue(p.Profile),
			Inline:  types.ObjectNull(placementInlineAttrTypes()),
		}
	}
	if len(p.Inline.Regions) == 0 && p.Inline.Constraint == "" && !p.Inline.CompliancePolicy.Hipaa {
		return nil
	}
	hipaa := types.BoolNull()
	if p.Inline.CompliancePolicy.Hipaa {
		hipaa = types.BoolValue(true)
	}
	regions := types.ListNull(types.StringType)
	if len(p.Inline.Regions) > 0 {
		elems := make([]attr.Value, 0, len(p.Inline.Regions))
		for _, r := range p.Inline.Regions {
			elems = append(elems, types.StringValue(r))
		}
		list, diags := types.ListValue(types.StringType, elems)
		if !diags.HasError() {
			regions = list
		}
	}
	inline, diags := types.ObjectValue(placementInlineAttrTypes(), map[string]attr.Value{
		"regions":    regions,
		"constraint": stringOrNull(string(p.Inline.Constraint)),
		"hipaa":      hipaa,
	})
	if diags.HasError() {
		return nil
	}
	return &PlacementModel{
		Profile: types.StringNull(),
		Inline:  inline,
	}
}

func stringOrNull(s string) types.String {
	if s == "" {
		return types.StringNull()
	}
	return types.StringValue(s)
}

// decodeScalingRules expands a types.Object into ScalingRulesModel for param building.
func decodeScalingRules(ctx context.Context, obj types.Object) (*ScalingRulesModel, diag.Diagnostics) {
	var diags diag.Diagnostics
	if obj.IsNull() || obj.IsUnknown() {
		return nil, diags
	}
	var out ScalingRulesModel
	diags.Append(obj.As(ctx, &out, basetypes.ObjectAsOptions{})...)
	if diags.HasError() {
		return nil, diags
	}
	return &out, diags
}

func decodePlacementInline(ctx context.Context, obj types.Object) (*PlacementInlineModel, diag.Diagnostics) {
	var diags diag.Diagnostics
	if obj.IsNull() || obj.IsUnknown() {
		return nil, diags
	}
	var out PlacementInlineModel
	diags.Append(obj.As(ctx, &out, basetypes.ObjectAsOptions{})...)
	if diags.HasError() {
		return nil, diags
	}
	return &out, diags
}
