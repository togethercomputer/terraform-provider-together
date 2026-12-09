package endpoint_deployment

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"time"

	"github.com/togethercomputer/together-go"
)

const (
	// defaultReadyTimeout bounds wait_for_ready Create polling when
	// timeouts.create is unset. Cold image pulls on large GPUs (B300) can
	// take 45–50m; 90m leaves headroom.
	defaultReadyTimeout  = 90 * time.Minute
	defaultReadyInterval = 10 * time.Second
)

func waitForReadyEnabled(data Model) bool {
	if data.WaitForReady.IsNull() || data.WaitForReady.IsUnknown() {
		return false
	}
	return data.WaitForReady.ValueBool()
}

// waitUntilReady polls until READY. FAILED aborts immediately. Returns the
// latest etag (and mutates data via refresh) even on failure so callers can
// keep partial state. Deadline comes from ctx (Create sets timeouts.create).
func (r *Resource) waitUntilReady(ctx context.Context, data *Model, trafficWeight float64) (string, error) {
	deadline, ok := ctx.Deadline()
	if !ok {
		deadline = time.Now().Add(defaultReadyTimeout)
	}
	timeoutForMsg := time.Until(deadline)
	if timeoutForMsg < 0 {
		timeoutForMsg = 0
	}
	ticker := time.NewTicker(defaultReadyInterval)
	defer ticker.Stop()

	var (
		etag string
		last *together.EndpointDeployment
	)
	for {
		dep, err := r.getDeployment(ctx, *data)
		if err != nil {
			var apierr *together.Error
			if errors.As(err, &apierr) && apierr.StatusCode == http.StatusNotFound {
				return etag, fmt.Errorf("deployment %q disappeared while waiting for READY", data.ID.ValueString())
			}
			return etag, fmt.Errorf("failed to poll deployment while waiting for READY: %w", formatAPIError(err))
		}
		last = dep
		etag = flattenDeploymentPinPlan(dep, data)
		setTrafficWeightState(data, trafficWeight)

		switch dep.Status.State {
		case together.DeploymentStatusStateDeploymentStateReady:
			return etag, nil
		case together.DeploymentStatusStateDeploymentStateFailed:
			msg := dep.Status.Message
			if msg == "" {
				msg = "(no status message)"
			}
			return etag, fmt.Errorf(
				"deployment %q reached FAILED while waiting for READY: %s",
				data.ID.ValueString(), msg,
			)
		}

		if time.Now().After(deadline) {
			state := "<unknown>"
			if last != nil {
				state = string(last.Status.State)
			}
			return etag, fmt.Errorf(
				"timed out after %s waiting for deployment %q to become READY (last state=%s); "+
					"raise timeouts.create (default 90m), set wait_for_ready=false, or inspect the deployment in the Together console",
				timeoutForMsg.Round(time.Second), data.ID.ValueString(), state,
			)
		}

		select {
		case <-ctx.Done():
			return etag, fmt.Errorf("cancelled while waiting for deployment %q to become READY: %w", data.ID.ValueString(), ctx.Err())
		case <-ticker.C:
		}
	}
}
