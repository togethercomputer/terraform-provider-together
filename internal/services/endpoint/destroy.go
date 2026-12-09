package endpoint

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"strings"
	"time"

	"github.com/togethercomputer/terraform-provider-together/internal/logging"
	"github.com/togethercomputer/terraform-provider-together/internal/providerutil"
	"github.com/togethercomputer/together-go"
	"github.com/togethercomputer/together-go/option"
)

const (
	endpointDrainTimeout     = 30 * time.Minute
	endpointDrainInterval    = 10 * time.Second
	endpointDeleteMaxAttempt = 10
	endpointDeleteRetryBase  = 2 * time.Second
	endpointPatchMaxAttempt  = 10
	endpointPatchRetryBase   = 200 * time.Millisecond
)

// ensureEndpointClearForDelete prepares the endpoint for DELETE without
// scaling foreign deployments. API requires remaining deployments to be
// STOPPED or FAILED. Deployments Terraform owns should already be gone or
// finishing drain via tg_endpoint_deployment Destroy.
//
// Behavior:
//  1. List deployments. Non-terminal ones that do NOT look already-draining
//     (READY / PROVISIONING / etc.) are treated as foreign — fail with a
//     clear listing instead of silently scale-to-zero.
//  2. Clear traffic split.
//  3. Wait-only for deployments already scaled to 0/0 or STOPPING (child
//     destroy race), then allow DELETE.
func (r *Resource) ensureEndpointClearForDelete(ctx context.Context, data Model) error {
	endpointID := data.ID.ValueString()
	deps, err := r.listEndpointDeployments(ctx, data, endpointID)
	if err != nil {
		return err
	}

	var foreign []string
	var pending []string
	for i := range deps {
		dep := &deps[i]
		if deploymentOKForEndpointDelete(dep) {
			continue
		}
		if deploymentAlreadyDraining(dep) {
			pending = append(pending, dep.ID)
			continue
		}
		foreign = append(foreign, formatForeignDeployment(dep))
	}
	if len(foreign) > 0 {
		return fmt.Errorf(
			"cannot delete endpoint %q: %d deployment(s) are still active and are not owned by this destroy "+
				"(shared endpoint / foreign deployments). Destroy them with tg_endpoint_deployment or stop them "+
				"manually, then retry:\n  - %s",
			endpointID, len(foreign), strings.Join(foreign, "\n  - "),
		)
	}

	if err := r.clearEndpointTrafficSplit(ctx, data); err != nil {
		return err
	}

	for _, id := range pending {
		if err := r.waitDeploymentTerminal(ctx, data, endpointID, id); err != nil {
			return err
		}
	}
	return nil
}

func (r *Resource) clearEndpointTrafficSplit(ctx context.Context, data Model) error {
	endpointID := data.ID.ValueString()
	var lastErr error
	for attempt := 1; attempt <= endpointPatchMaxAttempt; attempt++ {
		ep, err := r.getEndpoint(ctx, data)
		if err != nil {
			var apierr *together.Error
			if errors.As(err, &apierr) && apierr.StatusCode == http.StatusNotFound {
				return nil
			}
			return fmt.Errorf("failed to read endpoint before clearing traffic: %w", formatAPIError(err))
		}
		if len(ep.TrafficSplit) == 0 {
			return nil
		}

		_, err = r.client.Endpoints.Update(
			ctx,
			endpointID,
			together.EndpointUpdateParams{
				ProjectID:    providerutil.ProjectIDOpt(data.ProjectID),
				Etag:         together.String(ep.Etag),
				UpdateMask:   together.String("trafficSplit"),
				TrafficSplit: []together.EndpointTrafficSplitEntryParam{},
			},
			option.WithMiddleware(logging.Middleware(ctx)),
		)
		if err == nil {
			return nil
		}
		lastErr = formatAPIError(err)
		if !isConflict(err) {
			return fmt.Errorf("failed to clear traffic split on endpoint %q: %w", endpointID, lastErr)
		}
		if attempt == endpointPatchMaxAttempt {
			break
		}
		if err := sleepCtx(ctx, endpointPatchBackoff(attempt)); err != nil {
			return err
		}
	}
	return fmt.Errorf("failed to clear traffic split on endpoint %q after %d attempts: %w", endpointID, endpointPatchMaxAttempt, lastErr)
}

func (r *Resource) listEndpointDeployments(ctx context.Context, data Model, endpointID string) ([]together.EndpointDeployment, error) {
	pager := r.client.Endpoints.Deployments.ListAutoPaging(
		ctx,
		endpointID,
		together.EndpointDeploymentListParams{
			ProjectID: providerutil.ProjectIDOpt(data.ProjectID),
		},
		option.WithMiddleware(logging.Middleware(ctx)),
	)
	var out []together.EndpointDeployment
	for pager.Next() {
		out = append(out, pager.Current())
	}
	if err := pager.Err(); err != nil {
		// Fail closed: endpoint GET summaries omit/zero autoscaling when mapped
		// incompletely, which makes READY foreign deps look already-draining
		// (0/0) and would clear their traffic then wait 30m. Refuse instead.
		return nil, fmt.Errorf("failed to list deployments for endpoint %q: %w", endpointID, formatAPIError(err))
	}
	return out, nil
}

func (r *Resource) getEndpoint(ctx context.Context, data Model) (*together.Endpoint, error) {
	return r.client.Endpoints.Get(
		ctx,
		data.ID.ValueString(),
		together.EndpointGetParams{ProjectID: providerutil.ProjectIDOpt(data.ProjectID)},
		option.WithMiddleware(logging.Middleware(ctx)),
	)
}

func (r *Resource) getDeployment(ctx context.Context, data Model, endpointID, deploymentID string) (*together.EndpointDeployment, error) {
	return r.client.Endpoints.Deployments.Get(
		ctx,
		deploymentID,
		together.EndpointDeploymentGetParams{
			ProjectID:  providerutil.ProjectIDOpt(data.ProjectID),
			EndpointID: endpointID,
		},
		option.WithMiddleware(logging.Middleware(ctx)),
	)
}

func (r *Resource) waitDeploymentTerminal(ctx context.Context, data Model, endpointID, deploymentID string) error {
	deadline := time.Now().Add(endpointDrainTimeout)
	if dl, ok := ctx.Deadline(); ok && dl.Before(deadline) {
		deadline = dl
	}
	ticker := time.NewTicker(endpointDrainInterval)
	defer ticker.Stop()

	var last *together.EndpointDeployment
	for {
		dep, err := r.getDeployment(ctx, data, endpointID, deploymentID)
		if err != nil {
			var apierr *together.Error
			if errors.As(err, &apierr) && apierr.StatusCode == http.StatusNotFound {
				return nil
			}
			return fmt.Errorf("failed to poll deployment %q while draining: %w", deploymentID, formatAPIError(err))
		}
		last = dep
		if deploymentOKForEndpointDelete(dep) {
			return nil
		}
		if time.Now().After(deadline) {
			state := "<unknown>"
			if last != nil {
				state = string(last.Status.State)
			}
			return fmt.Errorf(
				"timed out after %s waiting for deployment %q to reach STOPPED or FAILED before deleting endpoint (last state=%s); increase the apply timeout or stop the deployment manually, then retry destroy",
				endpointDrainTimeout, deploymentID, state,
			)
		}
		select {
		case <-ctx.Done():
			return fmt.Errorf("cancelled while waiting for deployment %q to drain: %w", deploymentID, ctx.Err())
		case <-ticker.C:
		}
	}
}

// deploymentOKForEndpointDelete matches the API rule: endpoint DELETE requires
// every remaining deployment to be STOPPED or FAILED (or already gone).
func deploymentOKForEndpointDelete(dep *together.EndpointDeployment) bool {
	if dep == nil {
		return true
	}
	switch dep.Status.State {
	case together.DeploymentStatusStateDeploymentStateStopped,
		together.DeploymentStatusStateDeploymentStateFailed:
		return true
	default:
		return false
	}
}

// deploymentAlreadyDraining is true when a deployment looks like tg_endpoint_deployment
// Destroy (or an equivalent manual scale-to-zero) already started teardown —
// wait-only from endpoint Destroy; never initiate scale-to-zero here.
func deploymentAlreadyDraining(dep *together.EndpointDeployment) bool {
	if dep == nil {
		return false
	}
	if dep.Autoscaling.MinReplicas == 0 && dep.Autoscaling.MaxReplicas == 0 {
		return true
	}
	return dep.Status.State == together.DeploymentStatusStateDeploymentStateStopping
}

func formatForeignDeployment(dep *together.EndpointDeployment) string {
	if dep == nil {
		return "<unknown>"
	}
	name := dep.Name
	if name == "" {
		name = "(unnamed)"
	}
	return fmt.Sprintf("%s (%s) state=%s", dep.ID, name, dep.Status.State)
}

func (r *Resource) deleteEndpoint(ctx context.Context, data Model, initialEtag string) error {
	endpointID := data.ID.ValueString()
	var lastErr error

	for attempt := 1; attempt <= endpointDeleteMaxAttempt; attempt++ {
		// Re-check: wait for already-draining children; refuse foreign READY deps.
		if err := r.ensureEndpointClearForDelete(ctx, data); err != nil {
			lastErr = err
			// Foreign active deployments are not retryable by waiting — fail fast.
			if strings.Contains(err.Error(), "foreign deployments") {
				return lastErr
			}
			if attempt == endpointDeleteMaxAttempt {
				return lastErr
			}
			if err := sleepCtx(ctx, endpointDeleteBackoff(attempt)); err != nil {
				return err
			}
			continue
		}

		etag := initialEtag
		if attempt > 1 || etag == "" {
			ep, getErr := r.getEndpoint(ctx, data)
			if getErr != nil {
				var apierr *together.Error
				if errors.As(getErr, &apierr) && apierr.StatusCode == http.StatusNotFound {
					return nil
				}
				lastErr = formatAPIError(getErr)
				if attempt == endpointDeleteMaxAttempt {
					return fmt.Errorf("failed to read endpoint before delete: %w", lastErr)
				}
				if err := sleepCtx(ctx, endpointDeleteBackoff(attempt)); err != nil {
					return err
				}
				continue
			}
			etag = ep.Etag
		}

		params := together.EndpointDeleteParams{
			ProjectID: providerutil.ProjectIDOpt(data.ProjectID),
		}
		// Later attempts omit etag so a flapping value cannot block destroy.
		if attempt <= endpointDeleteMaxAttempt/2 && etag != "" {
			params.Etag = together.String(etag)
		}

		_, err := r.client.Endpoints.Delete(
			ctx,
			endpointID,
			params,
			option.WithMiddleware(logging.Middleware(ctx)),
		)
		if err == nil {
			return nil
		}
		var apierr *together.Error
		if errors.As(err, &apierr) && apierr.StatusCode == http.StatusNotFound {
			return nil
		}
		lastErr = formatAPIError(err)

		// 409 from still-stopping children or stale etag — re-check and retry.
		// Foreign READY deps surface via ensureEndpointClearForDelete on the next loop.
		if isConflict(err) || deploymentNotStoppedError(err) {
			if err := sleepCtx(ctx, endpointDeleteBackoff(attempt)); err != nil {
				return err
			}
			continue
		}
		return fmt.Errorf("failed to delete endpoint: %w", lastErr)
	}
	return fmt.Errorf("failed to delete endpoint after %d attempts: %w", endpointDeleteMaxAttempt, lastErr)
}

func deploymentNotStoppedError(err error) bool {
	if err == nil {
		return false
	}
	msg := strings.ToLower(err.Error())
	return strings.Contains(msg, "must be stopped") ||
		strings.Contains(msg, "must be stopped or failed") ||
		strings.Contains(msg, "current state: ready") ||
		(strings.Contains(msg, "deployment") && strings.Contains(msg, "before deletion"))
}

func formatAPIError(err error) error {
	if err == nil {
		return nil
	}
	var apierr *together.Error
	if errors.As(err, &apierr) {
		raw := strings.TrimSpace(apierr.RawJSON())
		if raw != "" && raw != "{}" {
			return fmt.Errorf("%w; api_body=%s", err, raw)
		}
	}
	return err
}

func endpointPatchBackoff(attempt int) time.Duration {
	d := endpointPatchRetryBase * time.Duration(attempt*attempt)
	if d > 2*time.Second {
		d = 2 * time.Second
	}
	return d
}

func endpointDeleteBackoff(attempt int) time.Duration {
	d := endpointDeleteRetryBase * time.Duration(attempt)
	if d > 15*time.Second {
		d = 15 * time.Second
	}
	return d
}

func sleepCtx(ctx context.Context, d time.Duration) error {
	t := time.NewTimer(d)
	defer t.Stop()
	select {
	case <-ctx.Done():
		return fmt.Errorf("cancelled during endpoint destroy retry: %w", ctx.Err())
	case <-t.C:
		return nil
	}
}
