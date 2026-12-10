package endpoint

import (
	"context"
	"testing"

	"github.com/hashicorp/terraform-plugin-framework/resource/schema"
)

// The API returns a new updatedAt on every endpoint PATCH (seen live on
// 2026-12-10: visibility PRIVATE -> INTERNAL moved updated_at from 17:40:36Z to
// 17:43:15Z). A plan that keeps the prior value fails apply with "Provider
// produced inconsistent result after apply", so updated_at must stay unknown
// on in-place updates.
func TestResourceSchema_updatedAtHasNoUseStateForUnknown(t *testing.T) {
	t.Parallel()

	s := ResourceSchema(context.Background())
	attr, ok := s.Attributes["updated_at"].(schema.StringAttribute)
	if !ok {
		t.Fatalf("updated_at is %T, want schema.StringAttribute", s.Attributes["updated_at"])
	}
	if !attr.Computed {
		t.Fatal("updated_at must be computed")
	}
	if len(attr.PlanModifiers) != 0 {
		t.Fatalf("updated_at has %d plan modifiers; it must be unknown after any in-place change", len(attr.PlanModifiers))
	}
}
