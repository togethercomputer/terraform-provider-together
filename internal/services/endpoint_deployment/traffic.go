package endpoint_deployment

import (
	"context"
	"fmt"
	"time"

	"github.com/hashicorp/terraform-plugin-framework/types"
	"github.com/togethercomputer/terraform-provider-together/internal/logging"
	"github.com/togethercomputer/terraform-provider-together/internal/providerutil"
	"github.com/togethercomputer/together-go"
	"github.com/togethercomputer/together-go/option"
)

const (
	trafficSplitMaxAttempts = 10
	trafficSplitRetryBase   = 200 * time.Millisecond
)

// readTrafficWeight returns this deployment's relative weight from the endpoint
// traffic split, or 0 if absent.
func (r *Resource) readTrafficWeight(ctx context.Context, data Model) (float64, error) {
	ep, err := r.client.Endpoints.Get(
		ctx,
		data.EndpointID.ValueString(),
		together.EndpointGetParams{ProjectID: providerutil.ProjectIDOpt(data.ProjectID)},
		option.WithMiddleware(logging.Middleware(ctx)),
	)
	if err != nil {
		return 0, fmt.Errorf("failed to read endpoint traffic split: %w", formatAPIError(err))
	}
	id := data.ID.ValueString()
	for _, e := range ep.TrafficSplit {
		if e.DeploymentID == id {
			return e.Weight, nil
		}
	}
	return 0, nil
}

// upsertTrafficWeight sets this deployment's relative weight on the endpoint
// traffic split. Weight 0 removes the entry (not in live routing). Sibling
// weights are left alone; they need not sum to 1 — the API normalizes.
//
// Concurrent for_each creates race on the endpoint etag; on 409/412 we re-GET
// (to pick up sibling edits), rebuild the split, and retry with the fresh etag.
func (r *Resource) upsertTrafficWeight(ctx context.Context, data Model, weight float64) error {
	id := data.ID.ValueString()
	endpointID := data.EndpointID.ValueString()

	var lastErr error
	for attempt := 1; attempt <= trafficSplitMaxAttempts; attempt++ {
		ep, err := r.client.Endpoints.Get(
			ctx,
			endpointID,
			together.EndpointGetParams{ProjectID: providerutil.ProjectIDOpt(data.ProjectID)},
			option.WithMiddleware(logging.Middleware(ctx)),
		)
		if err != nil {
			return fmt.Errorf("failed to read endpoint traffic split: %w", formatAPIError(err))
		}

		kept := buildTrafficSplitWithWeight(ep.TrafficSplit, id, weight)

		// No change (already absent at weight 0, or same weight).
		if trafficEntriesEqual(ep.TrafficSplit, kept) {
			return nil
		}

		_, err = r.client.Endpoints.Update(
			ctx,
			endpointID,
			together.EndpointUpdateParams{
				ProjectID:    providerutil.ProjectIDOpt(data.ProjectID),
				Etag:         together.String(ep.Etag),
				UpdateMask:   together.String("trafficSplit"),
				TrafficSplit: kept,
			},
			option.WithMiddleware(logging.Middleware(ctx)),
		)
		if err == nil {
			return nil
		}
		lastErr = formatAPIError(err)
		if !isConflictStatus(err) {
			return fmt.Errorf("failed to upsert traffic weight for deployment %q: %w", id, lastErr)
		}
		if attempt == trafficSplitMaxAttempts {
			break
		}
		if err := sleepCtx(ctx, trafficSplitRetryBackoff(attempt)); err != nil {
			return fmt.Errorf("cancelled while retrying traffic weight upsert for deployment %q: %w", id, err)
		}
	}
	return fmt.Errorf(
		"failed to upsert traffic weight for deployment %q after %d attempts (concurrent endpoint updates): %w",
		id, trafficSplitMaxAttempts, lastErr,
	)
}

// buildTrafficSplitWithWeight copies current split entries, upserting this
// deployment's weight (or omitting it when weight is 0).
func buildTrafficSplitWithWeight(current []together.EndpointTrafficSplitEntry, deploymentID string, weight float64) []together.EndpointTrafficSplitEntryParam {
	kept := make([]together.EndpointTrafficSplitEntryParam, 0, len(current)+1)
	found := false
	for _, e := range current {
		if e.DeploymentID == deploymentID {
			found = true
			if weight > 0 {
				kept = append(kept, together.EndpointTrafficSplitEntryParam{
					DeploymentID: deploymentID,
					Weight:       weight,
				})
			}
			continue
		}
		kept = append(kept, together.EndpointTrafficSplitEntryParam{
			DeploymentID: e.DeploymentID,
			Weight:       e.Weight,
		})
	}
	if !found && weight > 0 {
		kept = append(kept, together.EndpointTrafficSplitEntryParam{
			DeploymentID: deploymentID,
			Weight:       weight,
		})
	}
	return kept
}

func trafficEntriesEqual(current []together.EndpointTrafficSplitEntry, desired []together.EndpointTrafficSplitEntryParam) bool {
	if len(current) != len(desired) {
		return false
	}
	type key struct {
		id     string
		weight float64
	}
	counts := map[key]int{}
	for _, e := range current {
		counts[key{e.DeploymentID, e.Weight}]++
	}
	for _, e := range desired {
		k := key{e.DeploymentID, e.Weight}
		if counts[k] == 0 {
			return false
		}
		counts[k]--
	}
	return true
}

func trafficSplitRetryBackoff(attempt int) time.Duration {
	// Small jitter-friendly linear backoff; parallel for_each races clear fast.
	d := trafficSplitRetryBase * time.Duration(attempt*attempt)
	if d > 2*time.Second {
		d = 2 * time.Second
	}
	return d
}

func plannedTrafficWeight(data Model) float64 {
	if data.TrafficWeight.IsNull() || data.TrafficWeight.IsUnknown() {
		return 0
	}
	return data.TrafficWeight.ValueFloat64()
}

func setTrafficWeightState(data *Model, weight float64) {
	data.TrafficWeight = types.Float64Value(weight)
}
