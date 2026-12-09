package endpoint_deployment

import (
	"context"
	"errors"
	"net/http"
	"strings"

	"github.com/hashicorp/terraform-plugin-framework/diag"
	"github.com/hashicorp/terraform-plugin-framework/path"
	"github.com/hashicorp/terraform-plugin-framework/resource"
	"github.com/hashicorp/terraform-plugin-framework/types"
	"github.com/togethercomputer/terraform-provider-together/internal/importpath"
	"github.com/togethercomputer/terraform-provider-together/internal/logging"
	"github.com/togethercomputer/terraform-provider-together/internal/providerutil"
	"github.com/togethercomputer/together-go"
	"github.com/togethercomputer/together-go/option"
)

var (
	_ resource.Resource                = (*Resource)(nil)
	_ resource.ResourceWithConfigure   = (*Resource)(nil)
	_ resource.ResourceWithImportState = (*Resource)(nil)
)

func NewResource() resource.Resource {
	return &Resource{}
}

type Resource struct {
	client *together.Client
}

func (r *Resource) Metadata(_ context.Context, req resource.MetadataRequest, resp *resource.MetadataResponse) {
	resp.TypeName = req.ProviderTypeName + "_endpoint_deployment"
}

func (r *Resource) Configure(_ context.Context, req resource.ConfigureRequest, resp *resource.ConfigureResponse) {
	client, diags := providerutil.ClientFromProviderData(req.ProviderData)
	resp.Diagnostics.Append(diags...)
	if resp.Diagnostics.HasError() || client == nil {
		return
	}
	r.client = client
}

func (r *Resource) Create(ctx context.Context, req resource.CreateRequest, resp *resource.CreateResponse) {
	var data Model
	resp.Diagnostics.Append(req.Plan.Get(ctx, &data)...)
	if resp.Diagnostics.HasError() {
		return
	}
	if data.Autoscaling == nil {
		resp.Diagnostics.AddError("missing autoscaling", "autoscaling is required")
		return
	}

	createTimeout, timeoutDiags := data.Timeouts.Create(ctx, defaultReadyTimeout)
	resp.Diagnostics.Append(timeoutDiags...)
	if resp.Diagnostics.HasError() {
		return
	}
	ctx, cancel := context.WithTimeout(ctx, createTimeout)
	defer cancel()

	var configNameAttr types.String
	resp.Diagnostics.Append(req.Config.GetAttribute(ctx, path.Root("name"), &configNameAttr)...)
	if resp.Diagnostics.HasError() {
		return
	}
	configName := ""
	if stringAttrConfigured(configNameAttr) {
		configName = configNameAttr.ValueString()
	}

	// Allocate managed API name: config base → name-<suffix>; omitted → td-<suffix>.
	// Plan PreferConfigured `name` stays the config base; composed name is for API only.
	if configName != "" || data.Name.IsUnknown() || data.Name.IsNull() || data.Name.ValueString() == "" {
		suffix, err := allocateManagedName(configName, "", "", &data)
		if err != nil {
			resp.Diagnostics.AddError("failed to allocate deployment name", err.Error())
			return
		}
		resp.Diagnostics.Append(setNameSuffix(ctx, resp.Private, suffix)...)
	} else {
		// Planned final name already set (tests / unnamed planned path) — derive suffix.
		bare := providerutil.BareName(data.Name.ValueString())
		if idx := strings.LastIndex(bare, "-"); idx > 0 && idx < len(bare)-1 {
			resp.Diagnostics.Append(setNameSuffix(ctx, resp.Private, bare[idx+1:])...)
		}
	}
	resp.Diagnostics.Append(setImportedVerbatim(ctx, resp.Private, false)...)
	resp.Diagnostics.Append(setSwapNewID(ctx, resp.Private, "")...)
	resp.Diagnostics.Append(setSwapOldID(ctx, resp.Private, "")...)
	if resp.Diagnostics.HasError() {
		return
	}

	params, diags := r.createDeploymentParams(ctx, data)
	resp.Diagnostics.Append(diags...)
	if resp.Diagnostics.HasError() {
		return
	}

	dep, err := r.client.Endpoints.Deployments.New(
		ctx,
		data.EndpointID.ValueString(),
		params,
		option.WithMiddleware(logging.Middleware(ctx)),
	)
	if err != nil {
		resp.Diagnostics.AddError("failed to create deployment", err.Error())
		return
	}
	// PreferConfigured: state/plan keep config base; API name had the managed suffix.
	if configName != "" {
		data.Name = types.StringValue(configName)
	}
	etag := flattenDeploymentPinPlan(dep, &data)
	weight := plannedTrafficWeight(data)
	setTrafficWeightState(&data, weight)

	resp.Diagnostics.Append(providerutil.SetPrivateEtag(ctx, resp.Private, etag)...)
	resp.Diagnostics.Append(resp.State.Set(ctx, &data)...)
	if resp.Diagnostics.HasError() {
		return
	}

	if err := r.upsertTrafficWeight(ctx, data, weight); err != nil {
		resp.Diagnostics.AddError("failed to set traffic weight", err.Error())
		return
	}

	etag, err = r.refreshDeploymentState(ctx, &data, weight)
	if err != nil {
		resp.Diagnostics.AddError("failed to refresh deployment after create", err.Error())
		return
	}

	if waitForReadyEnabled(data) {
		etag, err = r.waitUntilReady(ctx, &data, weight)
		if err != nil {
			resp.Diagnostics.Append(providerutil.SetPrivateEtag(ctx, resp.Private, etag)...)
			_ = resp.State.Set(ctx, &data)
			resp.Diagnostics.AddError("deployment did not become ready", err.Error())
			return
		}
	}

	resp.Diagnostics.Append(providerutil.SetPrivateEtag(ctx, resp.Private, etag)...)
	if resp.Diagnostics.HasError() {
		return
	}
	resp.Diagnostics.Append(resp.State.Set(ctx, &data)...)
}

func (r *Resource) Read(ctx context.Context, req resource.ReadRequest, resp *resource.ReadResponse) {
	var data Model
	resp.Diagnostics.Append(req.State.Get(ctx, &data)...)
	if resp.Diagnostics.HasError() {
		return
	}

	// Read must never mutate remote resources (no orphan deletes, traffic
	// patches, scale, or swap cleanup). Plan/refresh/import only GET + refresh
	// state. In-flight swap cleanup belongs in Update/Destroy.
	resp.Diagnostics.Append(copyPrivateState(ctx, req.Private, resp.Private)...)

	dep, err := r.client.Endpoints.Deployments.Get(
		ctx,
		data.ID.ValueString(),
		together.EndpointDeploymentGetParams{
			ProjectID:  providerutil.ProjectIDOpt(data.ProjectID),
			EndpointID: data.EndpointID.ValueString(),
		},
		option.WithMiddleware(logging.Middleware(ctx)),
	)
	if err != nil {
		var apierr *together.Error
		if errors.As(err, &apierr) && apierr.StatusCode == http.StatusNotFound {
			// If a swap already deleted OLD but state still points at it, adopt
			// NEW from private swap_new_id without deleting anything.
			if adopted := r.adoptSwapNewOnRead(ctx, &data, req.Private, resp); adopted {
				return
			}
			resp.Diagnostics.AddWarning("Resource not found", "The deployment was not found on the server and will be removed from state.")
			resp.State.RemoveResource(ctx)
			return
		}
		resp.Diagnostics.AddError("failed to read deployment", err.Error())
		return
	}
	etag := flattenDeployment(dep, &data)

	weight, err := r.readTrafficWeight(ctx, data)
	if err != nil {
		resp.Diagnostics.AddError("failed to read traffic weight", err.Error())
		return
	}
	// API-first: surface console / out-of-band traffic drift on refresh.
	setTrafficWeightState(&data, weight)

	resp.Diagnostics.Append(providerutil.SetPrivateEtag(ctx, resp.Private, etag)...)
	if resp.Diagnostics.HasError() {
		return
	}
	resp.Diagnostics.Append(resp.State.Set(ctx, &data)...)
}

// adoptSwapNewOnRead refreshes state onto a recorded swap_new_id when the
// primary deployment is already gone. Never issues DELETE/scale/traffic writes.
func (r *Resource) adoptSwapNewOnRead(
	ctx context.Context,
	data *Model,
	srcPrivate providerutil.PrivateData,
	resp *resource.ReadResponse,
) bool {
	swapID, diags := getSwapNewID(ctx, srcPrivate)
	resp.Diagnostics.Append(diags...)
	if resp.Diagnostics.HasError() || swapID == "" || swapID == data.ID.ValueString() {
		return false
	}

	newData := *data
	newData.ID = types.StringValue(swapID)
	dep, err := r.getDeployment(ctx, newData)
	if err != nil {
		return false
	}
	etag := flattenDeployment(dep, &newData)
	weight, wErr := r.readTrafficWeight(ctx, newData)
	if wErr != nil {
		resp.Diagnostics.AddError("failed to read traffic weight", wErr.Error())
		return true
	}
	// API-first Read path (adopt after OLD 404).
	setTrafficWeightState(&newData, weight)

	// OLD already 404'd — clear both swap markers. Never destroy here.
	resp.Diagnostics.Append(setSwapNewID(ctx, resp.Private, "")...)
	resp.Diagnostics.Append(setSwapOldID(ctx, resp.Private, "")...)
	if bare := providerutil.BareName(newData.Name.ValueString()); bare != "" {
		if idx := strings.LastIndex(bare, "-"); idx > 0 && idx < len(bare)-1 {
			resp.Diagnostics.Append(setNameSuffix(ctx, resp.Private, bare[idx+1:])...)
		}
	}
	resp.Diagnostics.Append(setImportedVerbatim(ctx, resp.Private, false)...)
	resp.Diagnostics.Append(providerutil.SetPrivateEtag(ctx, resp.Private, etag)...)
	if resp.Diagnostics.HasError() {
		return true
	}
	resp.Diagnostics.Append(resp.State.Set(ctx, &newData)...)
	return true
}

func (r *Resource) Update(ctx context.Context, req resource.UpdateRequest, resp *resource.UpdateResponse) {
	var plan Model
	resp.Diagnostics.Append(req.Plan.Get(ctx, &plan)...)
	if resp.Diagnostics.HasError() {
		return
	}
	var state Model
	resp.Diagnostics.Append(req.State.Get(ctx, &state)...)
	if resp.Diagnostics.HasError() {
		return
	}

	_, diags := providerutil.GetPrivateEtag(ctx, req.Private)
	resp.Diagnostics.Append(diags...)
	if resp.Diagnostics.HasError() {
		return
	}

	// Copy private → response so swap/suffix keys survive even if we return early.
	resp.Diagnostics.Append(copyPrivateState(ctx, req.Private, resp.Private)...)

	createTimeout, timeoutDiags := plan.Timeouts.Create(ctx, defaultReadyTimeout)
	resp.Diagnostics.Append(timeoutDiags...)
	if resp.Diagnostics.HasError() {
		return
	}

	var configNameAttr types.String
	resp.Diagnostics.Append(req.Config.GetAttribute(ctx, path.Root("name"), &configNameAttr)...)
	if resp.Diagnostics.HasError() {
		return
	}
	configName := ""
	if stringAttrConfigured(configNameAttr) {
		configName = configNameAttr.ValueString()
	}

	swapID, swapDiags := getSwapNewID(ctx, req.Private)
	resp.Diagnostics.Append(swapDiags...)
	rawOldID, oldDiags := getSwapOldID(ctx, req.Private)
	resp.Diagnostics.Append(oldDiags...)
	if resp.Diagnostics.HasError() {
		return
	}

	stateID := state.ID.ValueString()
	swapOldID := pendingSwapOldID(rawOldID, stateID)
	// Sticky swap_old_id == state.id (create failed before NEW) — clear so it
	// cannot force a later spurious swap that deletes the healthy primary.
	if rawOldID != "" && swapOldID == "" && (swapID == "" || swapID == stateID) {
		resp.Diagnostics.Append(setSwapOldID(ctx, resp.Private, "")...)
	}

	// Finish-cleanup when NEW is already adopted but a distinct OLD remains.
	// Do this before swap/in-place so other planned changes in the same apply
	// (e.g. max_replicas) still hit the API after markers clear.
	needsFinishCleanup := swapOldID != "" && (swapID == "" || swapID == stateID)
	needsSwap := replaceForcingAttrsChanged(plan, state) || (swapID != "" && swapID != stateID)

	if needsFinishCleanup {
		cleanupCtx, cleanupCancel := context.WithTimeout(ctx, createTimeout)
		preserveLiveComputedFromState(&plan, &state)
		liveSnap := snapshotLiveComputed(plan)
		_, cleanupDiags := r.finishSwapOldCleanup(cleanupCtx, &plan, state, resp.Private, swapOldID)
		cleanupCancel()
		resp.Diagnostics.Append(cleanupDiags...)
		liveSnap.restore(&plan)
		if resp.Diagnostics.HasError() {
			return
		}
		// Markers cleared; continue with real plan (swap and/or in-place).
		swapID = ""
	}

	if needsSwap {
		ctx, cancel := context.WithTimeout(ctx, createTimeout)
		defer cancel()

		// Live computed stay pinned to plan (prior state); never Unknown on swap.
		preserveLiveComputedFromState(&plan, &state)
		liveSnap := snapshotLiveComputed(plan)

		// Swap path alone owns create/delete of replacements. Do not scan or
		// delete sibling deployments by name prefix (that ran on Read/plan and
		// destroyed unrelated live deployments).
		etag, swapDiags := r.swapDeployments(ctx, &plan, state, configName, resp.Private)
		resp.Diagnostics.Append(swapDiags...)
		liveSnap.restore(&plan)
		if resp.Diagnostics.HasError() {
			// Leave prior state (old still serving) unless swap partially adopted.
			if plan.ID.ValueString() != "" && plan.ID.ValueString() != state.ID.ValueString() {
				_ = resp.State.Set(ctx, &plan)
			}
			return
		}
		_ = etag
		resp.Diagnostics.Append(resp.State.Set(ctx, &plan)...)
		return
	}

	// In-place update: autoscaling / inactive_timeout / max_concurrent / traffic.
	preserveComputedFromState(&plan, &state)
	preserveLiveComputedFromState(&plan, &state)
	if plan.Name.IsUnknown() || plan.Name.IsNull() {
		plan.Name = state.Name
	}
	if plan.ID.IsUnknown() || plan.ID.IsNull() {
		plan.ID = state.ID
	}

	// Config unchanged — no PATCH/traffic/refresh. Live computed already match plan.
	if !inplaceConfigChanged(plan, state) {
		resp.Diagnostics.Append(resp.State.Set(ctx, &plan)...)
		return
	}

	// Pin planned live computed: UseStateForUnknown keeps them in the plan, so
	// apply must write the same values (fresh server status lands on next Read).
	liveSnap := snapshotLiveComputed(plan)

	var masks []string
	var (
		autoscaling    together.DeploymentAutoscalingParam
		hasAutoscaling bool
		inactiveVal    int64
		setInactive    bool
		maxConc        string
		setMaxConc     bool
	)
	if plan.Autoscaling != nil && autoscalingChanged(plan.Autoscaling, state.Autoscaling) {
		as, asDiags := buildAutoscalingParam(ctx, plan.Autoscaling)
		resp.Diagnostics.Append(asDiags...)
		if resp.Diagnostics.HasError() {
			return
		}
		autoscaling = as
		hasAutoscaling = true
		masks = append(masks, "autoscaling")
	}
	if !plan.InactiveTimeout.Equal(state.InactiveTimeout) &&
		!plan.InactiveTimeout.IsNull() && !plan.InactiveTimeout.IsUnknown() {
		inactiveVal = plan.InactiveTimeout.ValueInt64()
		setInactive = true
		masks = append(masks, "inactiveTimeout")
	}
	if !plan.MaxConcurrentRequestsPerReplica.Equal(state.MaxConcurrentRequestsPerReplica) &&
		stringAttrSet(plan.MaxConcurrentRequestsPerReplica) {
		maxConc = plan.MaxConcurrentRequestsPerReplica.ValueString()
		setMaxConc = true
		masks = append(masks, "maxConcurrentRequestsPerReplica")
	}

	if len(masks) > 0 {
		maskJoin := strings.Join(masks, ",")
		err := r.patchDeployment(ctx, plan, func(etag string) together.EndpointDeploymentUpdateParams {
			p := together.EndpointDeploymentUpdateParams{
				ProjectID:  providerutil.ProjectIDOpt(plan.ProjectID),
				EndpointID: plan.EndpointID.ValueString(),
				UpdateMask: together.String(maskJoin),
			}
			if etag != "" {
				p.Etag = together.String(etag)
			}
			if hasAutoscaling {
				p.Autoscaling = autoscaling
			}
			if setInactive {
				p.InactiveTimeout = together.Int(inactiveVal)
			}
			if setMaxConc {
				p.MaxConcurrentRequestsPerReplica = together.String(maxConc)
			}
			return p
		})
		if err != nil {
			resp.Diagnostics.AddError("failed to update deployment", err.Error())
			return
		}
	}

	weight := plannedTrafficWeight(plan)
	stateWeight := plannedTrafficWeight(state)
	if weight != stateWeight {
		if err := r.upsertTrafficWeight(ctx, plan, weight); err != nil {
			resp.Diagnostics.AddError("failed to set traffic weight", err.Error())
			return
		}
	}

	// Refresh config/etag from API, then restore planned live computed so apply
	// matches UseStateForUnknown (no inconsistent-result on status/replicas).
	etag, err := r.refreshDeploymentState(ctx, &plan, weight)
	if err != nil {
		resp.Diagnostics.AddError("failed to refresh deployment after update", err.Error())
		return
	}
	liveSnap.restore(&plan)

	resp.Diagnostics.Append(providerutil.SetPrivateEtag(ctx, resp.Private, etag)...)
	if resp.Diagnostics.HasError() {
		return
	}
	resp.Diagnostics.Append(resp.State.Set(ctx, &plan)...)
}

func (r *Resource) Delete(ctx context.Context, req resource.DeleteRequest, resp *resource.DeleteResponse) {
	var data Model
	resp.Diagnostics.Append(req.State.Get(ctx, &data)...)
	if resp.Diagnostics.HasError() {
		return
	}

	deleteTimeout, timeoutDiags := data.Timeouts.Delete(ctx, defaultDeleteTimeout)
	resp.Diagnostics.Append(timeoutDiags...)
	if resp.Diagnostics.HasError() {
		return
	}
	ctx, cancel := context.WithTimeout(ctx, deleteTimeout)
	defer cancel()

	targets, diags := collectDestroyTargets(ctx, data, req.Private)
	resp.Diagnostics.Append(diags...)
	if resp.Diagnostics.HasError() {
		return
	}

	// Scale all → parallel drain → DELETE sides before primary. A swap-side
	// failure must error out before primary DELETE so state + private markers
	// (swap_new_id / swap_old_id) survive for re-destroy.
	if err := r.destroyDeploymentsFully(ctx, targets); err != nil {
		resp.Diagnostics.AddError("failed to delete deployment", err.Error())
		return
	}
}

// collectDestroyTargets returns deployments to tear down on Destroy: swap
// sides first (when distinct from state.id), then the managed primary last.
func collectDestroyTargets(ctx context.Context, data Model, private providerutil.PrivateData) ([]Model, diag.Diagnostics) {
	var diags diag.Diagnostics
	stateID := data.ID.ValueString()
	seen := map[string]struct{}{}
	var targets []Model

	add := func(id string) {
		if id == "" {
			return
		}
		if _, ok := seen[id]; ok {
			return
		}
		seen[id] = struct{}{}
		m := data
		m.ID = types.StringValue(id)
		targets = append(targets, m)
	}

	oldID, oldDiags := getSwapOldID(ctx, private)
	diags.Append(oldDiags...)
	if oldID != "" && oldID != stateID {
		add(oldID)
	}

	swapID, swapDiags := getSwapNewID(ctx, private)
	diags.Append(swapDiags...)
	if swapID != "" && swapID != stateID {
		add(swapID)
	}

	add(stateID)
	return targets, diags
}

func (r *Resource) ImportState(ctx context.Context, req resource.ImportStateRequest, resp *resource.ImportStateResponse) {
	var endpointID, deploymentID string
	diags := importpath.ParseImportID(req.ID, "<endpoint_id>/<deployment_id>", &endpointID, &deploymentID)
	resp.Diagnostics.Append(diags...)
	if resp.Diagnostics.HasError() {
		return
	}
	resp.Diagnostics.Append(resp.State.SetAttribute(ctx, path.Root("endpoint_id"), types.StringValue(endpointID))...)
	resp.Diagnostics.Append(resp.State.SetAttribute(ctx, path.Root("id"), types.StringValue(deploymentID))...)
	// Schema default is false; seed it on import so the first plan is empty
	// (null → false would otherwise show as an in-place update with no API calls).
	resp.Diagnostics.Append(resp.State.SetAttribute(ctx, path.Root("wait_for_ready"), types.BoolValue(false))...)
	// Keep remote API name verbatim in `name` (no forced suffix rewrite). After
	// import, set PreferConfigured `name` to adopt it, or omit `name` so the next
	// swap allocates a fresh managed suffix from the imported bare base.
	resp.Diagnostics.Append(setImportedVerbatim(ctx, resp.Private, true)...)
	resp.Diagnostics.Append(setNameSuffix(ctx, resp.Private, "")...)
	resp.Diagnostics.Append(setSwapNewID(ctx, resp.Private, "")...)
	resp.Diagnostics.Append(setSwapOldID(ctx, resp.Private, "")...)
}

// refreshDeploymentState GETs the deployment (+ traffic weight) and flattens
// into data so apply results never retain plan Unknown for live computed attrs.
func (r *Resource) refreshDeploymentState(ctx context.Context, data *Model, trafficWeight float64) (string, error) {
	dep, err := r.getDeployment(ctx, *data)
	if err != nil {
		return "", err
	}
	etag := flattenDeploymentPinPlan(dep, data)
	setTrafficWeightState(data, trafficWeight)
	return etag, nil
}

// preserveComputedFromState copies prior-state values into plan when plan still
// has Unknown for stable Computed / Optional+Computed attrs. Pure computed
// (status/replicas/hardware/created_at/…) are also pinned via
// preserveLiveComputedFromState / snapshot restore after refresh.
func preserveComputedFromState(plan, state *Model) {
	if plan.ID.IsUnknown() {
		plan.ID = state.ID
	}
	if plan.Name.IsUnknown() {
		plan.Name = state.Name
	}
	if plan.Hardware.IsUnknown() {
		plan.Hardware = state.Hardware
	}
	if plan.CreatedAt.IsUnknown() {
		plan.CreatedAt = state.CreatedAt
	}
	if plan.InactiveTimeout.IsUnknown() {
		plan.InactiveTimeout = state.InactiveTimeout
	}
	if plan.MaxConcurrentRequestsPerReplica.IsUnknown() {
		plan.MaxConcurrentRequestsPerReplica = state.MaxConcurrentRequestsPerReplica
	}
	if plan.Model.IsNull() || plan.Model.IsUnknown() {
		plan.Model = state.Model
	}
	if plan.Config.IsNull() || plan.Config.IsUnknown() {
		plan.Config = state.Config
	}
	if plan.ProjectID.IsNull() || plan.ProjectID.IsUnknown() {
		plan.ProjectID = state.ProjectID
	}
	if plan.Placement == nil && state.Placement != nil {
		plan.Placement = state.Placement
	}
	if plan.Autoscaling == nil {
		plan.Autoscaling = state.Autoscaling
	} else if state.Autoscaling != nil {
		preserveAutoscalingUnknown(plan.Autoscaling, state.Autoscaling)
	}
}

func preserveAutoscalingUnknown(plan, state *AutoscalingModel) {
	if plan.MaxReplicas.IsUnknown() {
		plan.MaxReplicas = state.MaxReplicas
	}
	if plan.ScaleUpWindow.IsUnknown() {
		plan.ScaleUpWindow = state.ScaleUpWindow
	}
	if plan.ScaleDownWindow.IsUnknown() {
		plan.ScaleDownWindow = state.ScaleDownWindow
	}
	if plan.ScaleToZeroWindow.IsUnknown() {
		plan.ScaleToZeroWindow = state.ScaleToZeroWindow
	}
	if plan.ScalingMetrics.IsUnknown() {
		plan.ScalingMetrics = state.ScalingMetrics
	}
	if plan.ScaleUp.IsUnknown() {
		plan.ScaleUp = state.ScaleUp
	}
	if plan.ScaleDown.IsUnknown() {
		plan.ScaleDown = state.ScaleDown
	}
}

func autoscalingChanged(plan, state *AutoscalingModel) bool {
	if plan == nil && state == nil {
		return false
	}
	if plan == nil || state == nil {
		return true
	}
	return !plan.MinReplicas.Equal(state.MinReplicas) ||
		!plan.MaxReplicas.Equal(state.MaxReplicas) ||
		!plan.ScaleUpWindow.Equal(state.ScaleUpWindow) ||
		!plan.ScaleDownWindow.Equal(state.ScaleDownWindow) ||
		!plan.ScaleToZeroWindow.Equal(state.ScaleToZeroWindow) ||
		!plan.ScalingMetrics.Equal(state.ScalingMetrics) ||
		!plan.ScaleUp.Equal(state.ScaleUp) ||
		!plan.ScaleDown.Equal(state.ScaleDown)
}

func copyPrivateState(ctx context.Context, src, dst providerutil.PrivateData) diag.Diagnostics {
	var diags diag.Diagnostics
	if src == nil || dst == nil {
		return diags
	}
	for _, key := range []string{
		providerutil.PrivateEtagKey,
		privateNameSuffixKey,
		privateSwapNewIDKey,
		privateSwapOldIDKey,
		privateImportedVerbatimNameKey,
	} {
		b, d := src.GetKey(ctx, key)
		diags.Append(d...)
		if d.HasError() {
			continue
		}
		diags.Append(dst.SetKey(ctx, key, b)...)
	}
	return diags
}
