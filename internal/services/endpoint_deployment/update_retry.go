package endpoint_deployment

import (
	"context"
	"fmt"
	"strings"
	"time"

	"github.com/togethercomputer/terraform-provider-together/internal/logging"
	"github.com/togethercomputer/together-go"
	"github.com/togethercomputer/together-go/option"
)

const (
	deploymentPatchMaxAttempts = 10
	deploymentPatchRetryBase   = 500 * time.Millisecond
	scaleSettleTimeout         = 10 * time.Minute
	scaleSettleInterval        = 5 * time.Second
)

// patchDeployment applies an Update with a fresh etag each attempt. On 409/412
// it re-GETs and retries. When the patch includes a non-zero autoscaling change
// and the deployment is still STOPPING/PROVISIONING (typical right after
// replicas→0), it waits for a settled state so scale-up is not rejected
// mid-teardown. Scale-to-zero (destroy/cleanup) skips that settle wait —
// PROVISIONING must not block draining a deployment we are tearing down.
func (r *Resource) patchDeployment(ctx context.Context, data Model, build func(etag string) together.EndpointDeploymentUpdateParams) error {
	var lastErr error
	for attempt := 1; attempt <= deploymentPatchMaxAttempts; attempt++ {
		current, err := r.getDeployment(ctx, data)
		if err != nil {
			return fmt.Errorf("failed to read deployment before update: %w", formatAPIError(err))
		}

		params := build(current.Etag)
		if paramsHasAutoscaling(params) && !paramsIsScaleToZero(params) {
			if err := r.waitUntilAutoscalingPatchable(ctx, data, current); err != nil {
				return err
			}
			// Etag may have moved during the wait.
			current, err = r.getDeployment(ctx, data)
			if err != nil {
				return fmt.Errorf("failed to re-read deployment after settle wait: %w", formatAPIError(err))
			}
			params = build(current.Etag)
		}

		_, err = r.client.Endpoints.Deployments.Update(
			ctx,
			data.ID.ValueString(),
			params,
			option.WithMiddleware(logging.Middleware(ctx)),
		)
		if err == nil {
			return nil
		}
		lastErr = formatAPIError(err)
		if !isConflictStatus(err) && !scaleInProgressError(err) {
			return fmt.Errorf("failed to update deployment: %w", lastErr)
		}
		if attempt == deploymentPatchMaxAttempts {
			break
		}
		if err := sleepCtx(ctx, deploymentPatchBackoff(attempt)); err != nil {
			return err
		}
	}
	return fmt.Errorf("failed to update deployment after %d attempts: %w", deploymentPatchMaxAttempts, lastErr)
}

func paramsHasAutoscaling(p together.EndpointDeploymentUpdateParams) bool {
	if !p.UpdateMask.Valid() {
		return false
	}
	return strings.Contains(p.UpdateMask.Value, "autoscaling")
}

// paramsIsScaleToZero reports whether the patch stops the deployment (min=max=0).
// Both bounds must be explicitly set — omitting maxReplicas on update preserves
// the current max, which is not a scale-to-zero.
func paramsIsScaleToZero(p together.EndpointDeploymentUpdateParams) bool {
	return p.Autoscaling.MinReplicas.Valid() && p.Autoscaling.MinReplicas.Value == 0 &&
		p.Autoscaling.MaxReplicas.Valid() && p.Autoscaling.MaxReplicas.Value == 0
}

// waitUntilAutoscalingPatchable blocks while the deployment is mid stop/teardown
// so a follow-up replicas→N apply does not 409 against STOPPING.
func (r *Resource) waitUntilAutoscalingPatchable(ctx context.Context, data Model, current *together.EndpointDeployment) error {
	if current != nil && !deploymentTransientForScale(current) {
		return nil
	}

	deadline := time.Now().Add(scaleSettleTimeout)
	if dl, ok := ctx.Deadline(); ok && dl.Before(deadline) {
		deadline = dl
	}
	ticker := time.NewTicker(scaleSettleInterval)
	defer ticker.Stop()

	last := current
	for {
		if last != nil && !deploymentTransientForScale(last) {
			return nil
		}
		if time.Now().After(deadline) {
			state := "<unknown>"
			if last != nil {
				state = string(last.Status.State)
			}
			return fmt.Errorf(
				"timed out after %s waiting for deployment %q to finish stopping before autoscaling update (last state=%s); retry apply once the deployment is STOPPED or READY",
				scaleSettleTimeout, data.ID.ValueString(), state,
			)
		}
		select {
		case <-ctx.Done():
			return fmt.Errorf("cancelled while waiting for deployment %q to settle: %w", data.ID.ValueString(), ctx.Err())
		case <-ticker.C:
		}
		dep, err := r.getDeployment(ctx, data)
		if err != nil {
			return fmt.Errorf("failed to poll deployment while waiting to scale: %w", formatAPIError(err))
		}
		last = dep
	}
}

func deploymentTransientForScale(dep *together.EndpointDeployment) bool {
	if dep == nil {
		return false
	}
	switch dep.Status.State {
	case together.DeploymentStatusStateDeploymentStateStopping,
		together.DeploymentStatusStateDeploymentStateProvisioning:
		return true
	default:
		return false
	}
}

func scaleInProgressError(err error) bool {
	if err == nil {
		return false
	}
	msg := strings.ToLower(err.Error())
	return strings.Contains(msg, "stopping") ||
		strings.Contains(msg, "teardown") ||
		strings.Contains(msg, "userstopped") ||
		strings.Contains(msg, "in progress") ||
		strings.Contains(msg, "not ready for update")
}

func deploymentPatchBackoff(attempt int) time.Duration {
	d := deploymentPatchRetryBase * time.Duration(attempt*attempt)
	if d > 5*time.Second {
		d = 5 * time.Second
	}
	return d
}
