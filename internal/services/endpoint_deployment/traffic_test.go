package endpoint_deployment

import (
	"testing"
	"time"

	"github.com/togethercomputer/together-go"
)

func TestBuildTrafficSplitWithWeight(t *testing.T) {
	t.Parallel()

	current := []together.EndpointTrafficSplitEntry{
		{DeploymentID: "dep_a", Weight: 1},
		{DeploymentID: "dep_b", Weight: 2},
	}

	t.Run("upsert existing", func(t *testing.T) {
		t.Parallel()
		got := buildTrafficSplitWithWeight(current, "dep_a", 5)
		if len(got) != 2 {
			t.Fatalf("len=%d want 2", len(got))
		}
		byID := map[string]float64{}
		for _, e := range got {
			byID[e.DeploymentID] = e.Weight
		}
		if byID["dep_a"] != 5 || byID["dep_b"] != 2 {
			t.Fatalf("got %#v", byID)
		}
	})

	t.Run("add new", func(t *testing.T) {
		t.Parallel()
		got := buildTrafficSplitWithWeight(current, "dep_c", 1)
		if len(got) != 3 {
			t.Fatalf("len=%d want 3", len(got))
		}
	})

	t.Run("remove by zero weight", func(t *testing.T) {
		t.Parallel()
		got := buildTrafficSplitWithWeight(current, "dep_a", 0)
		if len(got) != 1 || got[0].DeploymentID != "dep_b" {
			t.Fatalf("got %#v", got)
		}
		if !trafficEntriesEqual(
			[]together.EndpointTrafficSplitEntry{{DeploymentID: "dep_b", Weight: 2}},
			got,
		) {
			t.Fatal("expected equal to single remaining entry")
		}
	})

	t.Run("zero weight already absent is no-op equal", func(t *testing.T) {
		t.Parallel()
		got := buildTrafficSplitWithWeight(current, "dep_missing", 0)
		if !trafficEntriesEqual(current, got) {
			t.Fatalf("expected unchanged split, got %#v", got)
		}
	})
}

func TestTrafficSplitRetryBackoff(t *testing.T) {
	t.Parallel()
	if d := trafficSplitRetryBackoff(1); d <= 0 {
		t.Fatalf("backoff(1)=%s", d)
	}
	if d := trafficSplitRetryBackoff(100); d != 2*time.Second {
		t.Fatalf("backoff(100)=%s want 2s", d)
	}
}
