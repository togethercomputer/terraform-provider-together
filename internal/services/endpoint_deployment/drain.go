package endpoint_deployment

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"strings"
	"sync"
	"time"

	"github.com/togethercomputer/terraform-provider-together/internal/logging"
	"github.com/togethercomputer/terraform-provider-together/internal/providerutil"
	"github.com/togethercomputer/together-go"
	"github.com/togethercomputer/together-go/option"
)

const (
	// defaultDeleteTimeout bounds Destroy (scale → parallel drain → DELETE)
	// when timeouts.delete is unset. Covers one drain window plus delete retries.
	defaultDeleteTimeout = 45 * time.Minute
	// defaultDrainTimeout caps a single waitUntilDrained when ctx has no
	// earlier deadline (e.g. swap cleanup without an outer delete timeout).
	defaultDrainTimeout  = 30 * time.Minute
	defaultDrainInterval = 10 * time.Second
	drainSettlePeriod    = 5 * time.Second
	deleteMaxAttempts    = 10
	deleteRetryBase      = 2 * time.Second
)

// deploymentDrained reports whether a deployment has no capacity left and is
// safe to delete. STOPPED is preferred; DEGRADED/FAILED/SCALING with zero
// ready/desired/(scheduled when present) also count — crash-looping
// deployments may never flip to STOPPED after scale-to-zero. STOPPING does not
// count: the live API answers DELETE with 409 "deployment must be stopped or
// failed before deletion (current state: stopping)" (2026-12-10), and a
// deployment stopped mid-boot stayed STOPPING for minutes, longer than the
// delete retry budget.
func deploymentDrained(dep *together.EndpointDeployment) bool {
	if dep == nil {
		return false
	}
	if dep.Status.State == together.DeploymentStatusStateDeploymentStateStopped {
		return true
	}
	if dep.Status.ReadyReplicas != 0 || dep.DesiredReplicas != 0 {
		return false
	}
	// ScheduledReplicas is informative; when non-zero the platform still has pods.
	if dep.Status.ScheduledReplicas != 0 {
		return false
	}
	switch dep.Status.State {
	case together.DeploymentStatusStateDeploymentStateScaling,
		together.DeploymentStatusStateDeploymentStateDegraded,
		together.DeploymentStatusStateDeploymentStateFailed:
		return true
	default:
		return false
	}
}

func (r *Resource) getDeployment(ctx context.Context, data Model) (*together.EndpointDeployment, error) {
	return r.client.Endpoints.Deployments.Get(
		ctx,
		data.ID.ValueString(),
		together.EndpointDeploymentGetParams{
			ProjectID:  providerutil.ProjectIDOpt(data.ProjectID),
			EndpointID: data.EndpointID.ValueString(),
		},
		option.WithMiddleware(logging.Middleware(ctx)),
	)
}

func (r *Resource) scaleDeploymentToZero(ctx context.Context, data *Model) (*together.EndpointDeployment, error) {
	// Always re-GET for a fresh etag before scaling — state etag may be stale
	// after concurrent updates.
	current, err := r.getDeployment(ctx, *data)
	if err != nil {
		// Already gone (destroy -refresh=false / resume after prior delete).
		if isNotFound(err) {
			return nil, nil
		}
		return nil, fmt.Errorf("failed to read deployment before scale-to-zero: %w", formatAPIError(err))
	}
	if current.Autoscaling.MinReplicas == 0 && current.Autoscaling.MaxReplicas == 0 && deploymentDrained(current) {
		return current, nil
	}

	err = r.patchDeployment(ctx, *data, func(etag string) together.EndpointDeploymentUpdateParams {
		p := together.EndpointDeploymentUpdateParams{
			ProjectID:  providerutil.ProjectIDOpt(data.ProjectID),
			EndpointID: data.EndpointID.ValueString(),
			UpdateMask: together.String("autoscaling"),
			Autoscaling: together.DeploymentAutoscalingParam{
				MinReplicas: together.Int(0),
				MaxReplicas: together.Int(0),
			},
		}
		if etag != "" {
			p.Etag = together.String(etag)
		}
		return p
	})
	if err != nil {
		if isNotFound(err) {
			return nil, nil
		}
		return nil, fmt.Errorf("failed to scale deployment to 0/0 replicas before delete: %w", err)
	}
	dep, err := r.getDeployment(ctx, *data)
	if err != nil {
		if isNotFound(err) {
			return nil, nil
		}
		return nil, fmt.Errorf("failed to read deployment after scale-to-zero: %w", formatAPIError(err))
	}
	return dep, nil
}

func (r *Resource) waitUntilDrained(ctx context.Context, data Model) (*together.EndpointDeployment, error) {
	started := time.Now()
	deadline := started.Add(defaultDrainTimeout)
	if dl, ok := ctx.Deadline(); ok && dl.Before(deadline) {
		deadline = dl
	}

	ticker := time.NewTicker(defaultDrainInterval)
	defer ticker.Stop()

	var last *together.EndpointDeployment
	for {
		dep, err := r.getDeployment(ctx, data)
		if err != nil {
			// Already deleted — success for destroy/resume.
			if isNotFound(err) {
				return nil, nil
			}
			return nil, fmt.Errorf("failed to poll deployment while draining: %w", formatAPIError(err))
		}
		last = dep
		if deploymentDrained(dep) {
			// Brief settle so the control plane finishes bookkeeping before DELETE.
			select {
			case <-ctx.Done():
				return nil, fmt.Errorf("cancelled while settling drained deployment %q: %w", data.ID.ValueString(), ctx.Err())
			case <-time.After(drainSettlePeriod):
			}
			fresh, err := r.getDeployment(ctx, data)
			if err != nil {
				if isNotFound(err) {
					return nil, nil
				}
				return nil, fmt.Errorf("failed to re-read deployment after drain settle: %w", formatAPIError(err))
			}
			if !deploymentDrained(fresh) {
				// Flapped; keep waiting.
				last = fresh
			} else {
				return fresh, nil
			}
		}

		if time.Now().After(deadline) {
			state := "<unknown>"
			var ready, desired, scheduled int64
			if last != nil {
				state = string(last.Status.State)
				ready = last.Status.ReadyReplicas
				desired = last.DesiredReplicas
				scheduled = last.Status.ScheduledReplicas
			}
			waited := time.Since(started).Round(time.Second)
			return nil, fmt.Errorf(
				"timed out after %s waiting for deployment %q to scale to zero (last state=%s ready_replicas=%d desired_replicas=%d scheduled_replicas=%d); raise timeouts.delete or scale down manually, then retry destroy",
				waited, data.ID.ValueString(), state, ready, desired, scheduled,
			)
		}

		select {
		case <-ctx.Done():
			return nil, fmt.Errorf("cancelled while waiting for deployment %q to drain: %w", data.ID.ValueString(), ctx.Err())
		case <-ticker.C:
		}
	}
}

// waitUntilAllDrained polls every target concurrently so Destroy pays ~one
// drain window even when swap sides + primary are all present.
func (r *Resource) waitUntilAllDrained(ctx context.Context, targets []Model) error {
	if len(targets) == 0 {
		return nil
	}
	if len(targets) == 1 {
		_, err := r.waitUntilDrained(ctx, targets[0])
		return err
	}

	var (
		mu   sync.Mutex
		errs []error
		wg   sync.WaitGroup
	)
	for _, t := range targets {
		wg.Add(1)
		go func(data Model) {
			defer wg.Done()
			if _, err := r.waitUntilDrained(ctx, data); err != nil {
				mu.Lock()
				errs = append(errs, fmt.Errorf("drain deployment %q: %w", data.ID.ValueString(), err))
				mu.Unlock()
			}
		}(t)
	}
	wg.Wait()
	return errors.Join(errs...)
}

// destroyDeploymentsFully scales every target to 0/0, waits drains in parallel,
// then DELETEs in order. Callers must put swap sides before the managed primary
// so a mid-destroy failure keeps Terraform state + private markers.
func (r *Resource) destroyDeploymentsFully(ctx context.Context, targets []Model) error {
	if len(targets) == 0 {
		return nil
	}
	for i := range targets {
		if _, err := r.scaleDeploymentToZero(ctx, &targets[i]); err != nil {
			return fmt.Errorf("scale deployment %q to zero: %w", targets[i].ID.ValueString(), err)
		}
	}
	if err := r.waitUntilAllDrained(ctx, targets); err != nil {
		return err
	}
	for _, t := range targets {
		if err := r.deleteDeployment(ctx, t); err != nil {
			return fmt.Errorf("delete deployment %q: %w", t.ID.ValueString(), err)
		}
	}
	return nil
}

// isNotFound reports whether err is an API 404 (deployment already gone).
func isNotFound(err error) bool {
	var apierr *together.Error
	return errors.As(err, &apierr) && apierr.StatusCode == http.StatusNotFound
}

// deleteDeployment retries DELETE with a fresh etag on 409/412 conflicts.
// Later attempts omit etag (API allows unconditional delete when etag unset).
// Retries stop on ctx deadline (timeouts.delete), not only attempt count.
func (r *Resource) deleteDeployment(ctx context.Context, data Model) error {
	var lastErr error
	started := time.Now()
	for attempt := 1; attempt <= deleteMaxAttempts; attempt++ {
		if err := ctx.Err(); err != nil {
			if lastErr != nil {
				return fmt.Errorf("delete cancelled after %s (%d attempts): %w (last error: %v)",
					time.Since(started).Round(time.Second), attempt-1, err, lastErr)
			}
			return fmt.Errorf("delete cancelled: %w", err)
		}

		dep, err := r.getDeployment(ctx, data)
		if err != nil {
			if isNotFound(err) {
				return nil
			}
			return fmt.Errorf("failed to read deployment before delete (attempt %d/%d): %w", attempt, deleteMaxAttempts, formatAPIError(err))
		}

		// Re-assert drained; if replicas came back, scale again.
		if !deploymentDrained(dep) {
			// Clear so a prior attempt's error cannot trip the early return or
			// become the final error after a successful re-scale/drain.
			lastErr = nil
			if _, scaleErr := r.scaleDeploymentToZero(ctx, &data); scaleErr != nil {
				lastErr = scaleErr
			} else if _, waitErr := r.waitUntilDrained(ctx, data); waitErr != nil {
				lastErr = waitErr
			}
			if lastErr != nil {
				if attempt == deleteMaxAttempts || ctx.Err() != nil {
					return lastErr
				}
			}
			if err := sleepCtx(ctx, deleteRetryBackoff(attempt)); err != nil {
				return err
			}
			continue
		}

		params := together.EndpointDeploymentDeleteParams{
			ProjectID:  providerutil.ProjectIDOpt(data.ProjectID),
			EndpointID: data.EndpointID.ValueString(),
		}
		// First half of attempts: conditional delete with fresh etag.
		// Later attempts: omit etag so a flapping etag cannot block destroy.
		if attempt <= deleteMaxAttempts/2 && dep.Etag != "" {
			params.Etag = together.String(dep.Etag)
		}

		_, err = r.client.Endpoints.Deployments.Delete(
			ctx,
			data.ID.ValueString(),
			params,
			option.WithMiddleware(logging.Middleware(ctx)),
		)
		if err == nil {
			return nil
		}
		lastErr = formatAPIError(err)

		if isNotFound(err) {
			return nil
		}
		if deleteBlockedByTraffic(err) {
			return fmt.Errorf("%w\nBackend should remove this deployment from the traffic split on delete; retry destroy after confirming the split no longer references it", lastErr)
		}
		if !isConflictStatus(err) && !isConflictStatus(lastErr) {
			// Non-retryable (unless last attempt continues for safety on 409-shaped bodies).
			if attempt >= 3 {
				return fmt.Errorf("failed to delete deployment after %d attempts: %w", attempt, lastErr)
			}
		}

		if err := sleepCtx(ctx, deleteRetryBackoff(attempt)); err != nil {
			return err
		}
	}
	if lastErr == nil {
		lastErr = fmt.Errorf("unknown delete failure")
	}
	return fmt.Errorf("failed to delete deployment after %d attempts: %w", deleteMaxAttempts, lastErr)
}

func deleteRetryBackoff(attempt int) time.Duration {
	d := deleteRetryBase * time.Duration(attempt)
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
		return fmt.Errorf("cancelled during delete retry: %w", ctx.Err())
	case <-t.C:
		return nil
	}
}

func isConflictStatus(err error) bool {
	var apierr *together.Error
	if errors.As(err, &apierr) {
		return apierr.StatusCode == http.StatusConflict || apierr.StatusCode == http.StatusPreconditionFailed
	}
	msg := strings.ToLower(err.Error())
	return strings.Contains(msg, " 409 ") ||
		strings.Contains(msg, "conflict") ||
		strings.Contains(msg, " 412 ") ||
		strings.Contains(msg, "precondition")
}

func deleteBlockedByTraffic(err error) bool {
	if err == nil {
		return false
	}
	msg := strings.ToLower(err.Error())
	return strings.Contains(msg, "traffic") ||
		strings.Contains(msg, "trafficsplit") ||
		strings.Contains(msg, "traffic_split") ||
		strings.Contains(msg, "still in use") ||
		strings.Contains(msg, "in use by")
}

// formatAPIError unwraps together.Error to include the raw JSON body (code /
// message / details) when available.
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
