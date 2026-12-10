package endpoint_deployment

import (
	"context"
	"fmt"
	"strings"

	"github.com/hashicorp/terraform-plugin-framework/diag"
	"github.com/hashicorp/terraform-plugin-framework/types"
	"github.com/togethercomputer/terraform-provider-together/internal/logging"
	"github.com/togethercomputer/terraform-provider-together/internal/providerutil"
	"github.com/togethercomputer/together-go"
	"github.com/togethercomputer/together-go/option"
)

// cleanupAfterSwapTimeout bounds destroy of a failed/orphan replacement after
// timeouts.create has already expired. Must outlive scale-to-zero + drain + DELETE.
const cleanupAfterSwapTimeout = defaultDeleteTimeout

// createDeploymentParams builds POST params from a Model that already has the
// final API `name` (managed with suffix).
func (r *Resource) createDeploymentParams(ctx context.Context, data Model) (together.EndpointDeploymentNewParams, diag.Diagnostics) {
	var diags diag.Diagnostics
	if data.Autoscaling == nil {
		diags.AddError("missing autoscaling", "autoscaling is required")
		return together.EndpointDeploymentNewParams{}, diags
	}
	autoscaling, asDiags := buildAutoscalingParam(ctx, data.Autoscaling)
	diags.Append(asDiags...)
	placement, pDiags := buildPlacementParam(ctx, data.Placement)
	diags.Append(pDiags...)
	if diags.HasError() {
		return together.EndpointDeploymentNewParams{}, diags
	}

	params := together.EndpointDeploymentNewParams{
		ProjectID:   providerutil.ProjectIDOpt(data.ProjectID),
		Name:        data.Name.ValueString(),
		Autoscaling: autoscaling,
		Placement:   placement,
	}
	if stringAttrSet(data.Model) {
		params.Model = together.String(data.Model.ValueString())
	}
	if stringAttrSet(data.Config) {
		params.Config = together.String(data.Config.ValueString())
	}
	if !data.InactiveTimeout.IsNull() && !data.InactiveTimeout.IsUnknown() {
		params.InactiveTimeout = together.Int(data.InactiveTimeout.ValueInt64())
	}
	if stringAttrSet(data.MaxConcurrentRequestsPerReplica) {
		params.MaxConcurrentRequestsPerReplica = together.String(data.MaxConcurrentRequestsPerReplica.ValueString())
	}
	return params, diags
}

// allocateManagedName sets data.Name to the API bare name base-<suffix> (or
// td-<suffix> when base is empty) and returns the suffix for private state.
// stateSuffix is the prior private name_suffix used to peel a managed name
// via managedNameBase when config `name` is omitted (avoids stacking suffixes
// on each swap). Callers that PreferConfigured a config `name` must restore
// that base into data.Name after POST/flatten so Terraform state never holds
// the rewritten API string.
func allocateManagedName(configName, stateName, stateSuffix string, data *Model) (suffix string, err error) {
	suffix, err = generateNameSuffix()
	if err != nil {
		return "", err
	}
	base := configBaseFromState(configName, stateName, stateSuffix)
	data.Name = types.StringValue(composeManagedName(base, suffix))
	return suffix, nil
}

// destroyDeploymentFully scales to 0/0, drains, and deletes one deployment.
// The backend removes it from the endpoint traffic split on DELETE. Used for
// old deployments after a successful swap and for cleaning failed/orphan news.
func (r *Resource) destroyDeploymentFully(ctx context.Context, data Model) error {
	return r.destroyDeploymentsFully(ctx, []Model{data})
}

// pendingSwapOldID returns the prior-deployment id that still needs DELETE.
// When swap_old_id equals the managed state identity it is a sticky leftover
// (e.g. create failed after recording OLD but before NEW existed) — treat as
// no cleanup pending so ModifyPlan/Update do not spuriously re-enter swap.
func pendingSwapOldID(oldID, stateID string) string {
	if oldID == "" || oldID == stateID {
		return ""
	}
	return oldID
}

// clearSwapOldIDBestEffort drops a sticky/pre-create swap_old_id after a
// create-time failure so the next plan does not force a fake cleanup/swap.
func clearSwapOldIDBestEffort(ctx context.Context, private providerutil.PrivateData) {
	_ = setSwapOldID(ctx, private, "")
}

// replacementAbandoned reports whether an in-flight replacement can no longer
// become READY: it is stopping, stopped or failed, or a failed cleanup already
// scaled it to 0/0. Resuming a wait on it would block until timeouts.create
// (seen live 2026-12-10: a replacement stopped after a create timeout stayed
// STOPPING with 0/0 while the retry would have waited for READY).
func replacementAbandoned(dep *together.EndpointDeployment) bool {
	if dep == nil {
		return false
	}
	switch dep.Status.State {
	case together.DeploymentStatusStateDeploymentStateStopping,
		together.DeploymentStatusStateDeploymentStateStopped,
		together.DeploymentStatusStateDeploymentStateFailed:
		return true
	}
	return dep.Autoscaling.MaxReplicas == 0
}

// replacementMatchesPlan reports whether an in-flight swap_new_id still matches
// the planned replace-forcing attrs (model/config/placement). Mismatch means
// config changed after NEW was created — discard and start a fresh swap.
func replacementMatchesPlan(plan Model, dep *together.EndpointDeployment) bool {
	if dep == nil {
		return false
	}
	apiModel := types.StringValue(dep.Model)
	apiConfig := types.StringValue(dep.Config)
	if modelAttrKnownDiff(plan.Model, apiModel) {
		return false
	}
	if stringAttrKnownDiff(plan.Config, apiConfig) {
		return false
	}
	return !placementChanged(plan.Placement, flattenPlacement(dep.Placement))
}

// swapDeployments creates a new deployment alongside the old one, waits for
// READY (always — swap safety), then deletes the old. On timeout/FAILED it
// deletes the new and leaves the old serving / in state.
//
// private must be the Update response Private so swap_new_id / swap_old_id /
// suffix persist. configName is the PreferConfigured config base when set
// (empty → td-/import base).
//
// Private etag is written only when NEW is adopted into state (full success or
// cutover with deferred OLD cleanup). Failure/rollback paths leave the prior
// (OLD) etag untouched.
//
// Two resume modes:
//   - finish-cleanup: swap_new_id == state.id → NEW already adopted; only
//     destroy pending swap_old_id. Never destroyDeploymentFully the live primary.
//   - resume-swap: swap_new_id != state.id → old = state; wait on NEW then
//     delete OLD as today. If NEW's model/config/placement no longer match the
//     plan, NEW is discarded and a fresh swap starts.
func (r *Resource) swapDeployments(
	ctx context.Context,
	plan *Model,
	state Model,
	configName string,
	private providerutil.PrivateData,
) (etag string, diags diag.Diagnostics) {
	swapID, idDiags := getSwapNewID(ctx, private)
	diags.Append(idDiags...)
	rawOldID, oldDiags := getSwapOldID(ctx, private)
	diags.Append(oldDiags...)
	if diags.HasError() {
		return "", diags
	}

	stateID := state.ID.ValueString()
	oldID := pendingSwapOldID(rawOldID, stateID)
	// Sticky swap_old_id == state.id with no distinct prior — drop so it cannot
	// poison a later bare apply. Legitimate mid-swap still has swap_new_id ≠ state.
	if rawOldID != "" && oldID == "" && (swapID == "" || swapID == stateID) {
		clearSwapOldIDBestEffort(ctx, private)
		// Pure sticky residue + no replace-forcing diff: do not create a NEW or
		// delete the healthy primary (the create-failed-then-revert bug).
		if swapID == "" && !replaceForcingAttrsChanged(*plan, state) {
			preserveLiveComputedFromState(plan, &state)
			if plan.ID.IsUnknown() || plan.ID.IsNull() {
				plan.ID = state.ID
			}
			if plan.Name.IsUnknown() || plan.Name.IsNull() {
				plan.Name = state.Name
			}
			etag, eDiags := providerutil.GetPrivateEtag(ctx, private)
			diags.Append(eDiags...)
			return etag, diags
		}
	}

	// Finish-cleanup: prior apply cut over to NEW (state.id == swap_new_id) but
	// OLD delete failed / was deferred. Only destroy pending swap_old_id.
	if swapID != "" && swapID == stateID {
		return r.finishSwapOldCleanup(ctx, plan, state, private, oldID)
	}
	// swap_new_id cleared but a distinct swap_old_id remains (e.g. Read adopted NEW).
	if swapID == "" && oldID != "" {
		return r.finishSwapOldCleanup(ctx, plan, state, private, oldID)
	}

	weight := plannedTrafficWeight(*plan)
	old := state

	var (
		newData Model
		suffix  string
	)

	resuming := swapID != ""
	// Skip match probe when create timeout already cancelled ctx — this call is
	// rolling back mid-wait; waitUntilReady + cleanup use a fresh deadline.
	// Fresh applies (new ctx) always compare so a post-create config change
	// discards the stale NEW instead of adopting the wrong model.
	if resuming && ctx.Err() == nil {
		probe := *plan
		probe.ID = types.StringValue(swapID)
		if probe.EndpointID.IsNull() || probe.EndpointID.IsUnknown() {
			probe.EndpointID = state.EndpointID
		}
		if probe.ProjectID.IsNull() || probe.ProjectID.IsUnknown() {
			probe.ProjectID = state.ProjectID
		}
		dep, err := r.getDeployment(ctx, probe)
		switch {
		case err != nil && isNotFound(err):
			// NEW already gone — clear marker and create a fresh replacement.
			diags.Append(setSwapNewID(ctx, private, "")...)
			if diags.HasError() {
				return "", diags
			}
			resuming = false
			swapID = ""
		case err != nil:
			diags.AddError("failed to read in-flight swap replacement", err.Error())
			return "", diags
		case !replacementMatchesPlan(*plan, dep) || replacementAbandoned(dep):
			// Config changed after NEW was created, or a failed cleanup already
			// scaled NEW to zero so it can never reach READY — tear down the
			// stale replacement and fall through to a fresh swap.
			cleanupCtx, cleanupCancel := swapCleanupContext(ctx)
			cleanupErr := r.destroyDeploymentFully(cleanupCtx, probe)
			cleanupCancel()
			if cleanupErr != nil {
				diags.AddError(
					"failed to discard stale swap replacement",
					fmt.Sprintf("in-flight replacement %q no longer matches plan; also failed to delete it: %v; swap_new_id retained for retry",
						swapID, cleanupErr),
				)
				return "", diags
			}
			diags.Append(setSwapNewID(ctx, private, "")...)
			if diags.HasError() {
				return "", diags
			}
			resuming = false
			swapID = ""
		}
	}

	if resuming {
		newData = *plan
		newData.ID = types.StringValue(swapID)
		// Name may still be Unknown in plan; refresh will fill from API.
		if newData.Name.IsUnknown() || newData.Name.IsNull() {
			newData.Name = types.StringNull()
		}
		existingSuffix, sDiags := getNameSuffix(ctx, private)
		diags.Append(sDiags...)
		suffix = existingSuffix
		// Backfill swap_old_id for resumes started before this key existed.
		if rawOldID == "" && stateID != "" && stateID != swapID {
			diags.Append(setSwapOldID(ctx, private, stateID)...)
			oldID = stateID
		}
	} else {
		newData = *plan
		preserveComputedFromState(&newData, &state)
		// Ensure replace attrs come from plan (preserve may have copied old model).
		newData.Model = plan.Model
		newData.Config = plan.Config
		newData.Placement = plan.Placement
		newData.Autoscaling = plan.Autoscaling
		newData.InactiveTimeout = plan.InactiveTimeout
		newData.MaxConcurrentRequestsPerReplica = plan.MaxConcurrentRequestsPerReplica
		newData.TrafficWeight = plan.TrafficWeight
		newData.WaitForReady = plan.WaitForReady
		newData.Timeouts = plan.Timeouts
		newData.EndpointID = plan.EndpointID
		newData.ProjectID = plan.ProjectID
		if newData.ProjectID.IsNull() || newData.ProjectID.IsUnknown() {
			newData.ProjectID = state.ProjectID
		}

		priorSuffix, sDiags := getNameSuffix(ctx, private)
		diags.Append(sDiags...)
		if diags.HasError() {
			return "", diags
		}

		// Record OLD before create so a crash / failed OLD delete never orphans it.
		if stateID != "" {
			diags.Append(setSwapOldID(ctx, private, stateID)...)
			oldID = stateID
		}
		if diags.HasError() {
			return "", diags
		}

		var err error
		suffix, err = allocateManagedName(configName, state.Name.ValueString(), priorSuffix, &newData)
		if err != nil {
			clearSwapOldIDBestEffort(ctx, private)
			diags.AddError("failed to allocate deployment name", err.Error())
			return "", diags
		}

		params, pDiags := r.createDeploymentParams(ctx, newData)
		diags.Append(pDiags...)
		if diags.HasError() {
			clearSwapOldIDBestEffort(ctx, private)
			return "", diags
		}

		dep, err := r.client.Endpoints.Deployments.New(
			ctx,
			newData.EndpointID.ValueString(),
			params,
			option.WithMiddleware(logging.Middleware(ctx)),
		)
		if err != nil {
			clearSwapOldIDBestEffort(ctx, private)
			diags.AddError("failed to create replacement deployment", err.Error())
			return "", diags
		}
		// PreferConfigured: keep config base in state; API used composed name.
		if strings.TrimSpace(configName) != "" {
			newData.Name = types.StringValue(configName)
		}
		etag = flattenDeploymentPinPlan(dep, &newData)
		setTrafficWeightState(&newData, weight)

		// Persist swap_new_id immediately (anti-orphan). Do NOT replace private
		// etag with NEW's yet — state still points at OLD until cutover. A
		// failed/rolled-back swap must leave OLD's etag intact for later Update/Delete.
		diags.Append(setSwapNewID(ctx, private, newData.ID.ValueString())...)
		if diags.HasError() {
			return "", diags
		}

		if err := r.upsertTrafficWeight(ctx, newData, weight); err != nil {
			// Best-effort cleanup; keep swap_new_id if destroy fails so a later
			// apply can finish removing the orphan.
			cleanupCtx, cleanupCancel := swapCleanupContext(ctx)
			cleanupErr := r.destroyDeploymentFully(cleanupCtx, newData)
			cleanupCancel()
			if cleanupErr == nil {
				_ = setSwapNewID(ctx, private, "")
				_ = setSwapOldID(ctx, private, "")
			}
			msg := err.Error()
			if cleanupErr != nil {
				msg = fmt.Sprintf("%s; also failed to delete replacement deployment %q: %v; swap_new_id retained for retry",
					msg, newData.ID.ValueString(), cleanupErr)
			}
			diags.AddError("failed to set traffic weight on replacement deployment", msg)
			return "", diags
		}
	}

	// Always wait for READY during swap (ignore wait_for_ready=false).
	etag, err := r.waitUntilReady(ctx, &newData, weight)
	if err != nil {
		// timeouts.create may already have cancelled ctx; cleanup must use a
		// fresh deadline or every API call fails. Keep swap_new_id if cleanup
		// fails so a later apply can still tear down the replacement GPU.
		cleanupCtx, cleanupCancel := swapCleanupContext(ctx)
		cleanupErr := r.destroyDeploymentFully(cleanupCtx, newData)
		cleanupCancel()
		msg := err.Error()
		if cleanupErr != nil {
			msg = fmt.Sprintf("%s; also failed to delete replacement deployment %q: %v; swap_new_id retained for retry",
				msg, newData.ID.ValueString(), cleanupErr)
		} else {
			_ = setSwapNewID(ctx, private, "")
			_ = setSwapOldID(ctx, private, "")
			msg = fmt.Sprintf("%s; replacement deployment deleted, prior deployment left serving", msg)
		}
		diags.AddError("replacement deployment did not become ready", msg)
		return "", diags
	}

	// NEW is READY — delete OLD (backend drops it from the traffic split).
	if err := r.destroyDeploymentFully(ctx, old); err != nil {
		diags.AddError(
			"failed to delete prior deployment after successful swap",
			fmt.Sprintf("new deployment %q is READY but could not delete old %q: %v; retry apply to finish cleanup",
				newData.ID.ValueString(), old.ID.ValueString(), err),
		)
		// Cut over to NEW in plan/state while retaining swap_old_id (+ swap_new_id
		// == NEW). Next apply takes the finish-cleanup path and never destroys NEW.
		if oldID == "" {
			diags.Append(setSwapOldID(ctx, private, old.ID.ValueString())...)
		}
		diags.Append(setNameSuffix(ctx, private, suffix)...)
		diags.Append(setImportedVerbatim(ctx, private, false)...)
		diags.Append(providerutil.SetPrivateEtag(ctx, private, etag)...)
		*plan = newData
		return etag, diags
	}

	diags.Append(setSwapNewID(ctx, private, "")...)
	diags.Append(setSwapOldID(ctx, private, "")...)
	diags.Append(setNameSuffix(ctx, private, suffix)...)
	diags.Append(setImportedVerbatim(ctx, private, false)...)
	diags.Append(providerutil.SetPrivateEtag(ctx, private, etag)...)
	*plan = newData
	return etag, diags
}

// finishSwapOldCleanup deletes the recorded prior deployment after NEW is
// already the managed state identity. Never destroys state.id.
//
// Does not replace *plan with state — other planned changes in the same apply
// (e.g. max_replicas) must remain so Update can continue with in-place PATCH
// or a fresh swap after markers are cleared.
func (r *Resource) finishSwapOldCleanup(
	ctx context.Context,
	plan *Model,
	state Model,
	private providerutil.PrivateData,
	oldID string,
) (etag string, diags diag.Diagnostics) {
	suffix, sDiags := getNameSuffix(ctx, private)
	diags.Append(sDiags...)

	preserveLiveComputedFromState(plan, &state)
	if plan.ID.IsUnknown() || plan.ID.IsNull() {
		plan.ID = state.ID
	}
	if plan.Name.IsUnknown() || plan.Name.IsNull() {
		plan.Name = state.Name
	}

	oldID = pendingSwapOldID(oldID, state.ID.ValueString())
	if oldID != "" {
		prior := state
		prior.ID = types.StringValue(oldID)
		if err := r.destroyDeploymentFully(ctx, prior); err != nil {
			diags.AddError(
				"failed to delete prior deployment after successful swap",
				fmt.Sprintf("serving deployment %q is intact but could not delete old %q: %v; retry apply to finish cleanup",
					state.ID.ValueString(), oldID, err),
			)
			// Keep markers so another apply can retry; state stays on NEW.
			diags.Append(setNameSuffix(ctx, private, suffix)...)
			return "", diags
		}
	}

	diags.Append(setSwapNewID(ctx, private, "")...)
	diags.Append(setSwapOldID(ctx, private, "")...)
	diags.Append(setNameSuffix(ctx, private, suffix)...)
	diags.Append(setImportedVerbatim(ctx, private, false)...)

	etag, eDiags := providerutil.GetPrivateEtag(ctx, private)
	diags.Append(eDiags...)
	if etag != "" {
		diags.Append(providerutil.SetPrivateEtag(ctx, private, etag)...)
	}
	return etag, diags
}

// swapCleanupContext returns a context that survives an expired timeouts.create
// deadline so post-failure destroy of the replacement can still reach the API.
func swapCleanupContext(parent context.Context) (context.Context, context.CancelFunc) {
	return context.WithTimeout(context.WithoutCancel(parent), cleanupAfterSwapTimeout)
}

// applyPendingSwapCleanupPlan marks id Unknown so a no-config-change plan still
// runs Update to finish deleting swap_old_id.
func applyPendingSwapCleanupPlan(plan *Model) {
	plan.ID = types.StringUnknown()
}
