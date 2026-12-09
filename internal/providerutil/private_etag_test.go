package providerutil_test

import (
	"context"
	"testing"

	"github.com/hashicorp/terraform-plugin-framework/diag"
	"github.com/togethercomputer/terraform-provider-together/internal/providerutil"
)

type memPrivate struct {
	data map[string][]byte
}

func (m *memPrivate) GetKey(_ context.Context, key string) ([]byte, diag.Diagnostics) {
	if m == nil || m.data == nil {
		return nil, nil
	}
	return m.data[key], nil
}

func (m *memPrivate) SetKey(_ context.Context, key string, value []byte) diag.Diagnostics {
	if m.data == nil {
		m.data = map[string][]byte{}
	}
	if len(value) == 0 {
		delete(m.data, key)
		return nil
	}
	m.data[key] = value
	return nil
}

func TestPrivateEtagRoundTrip(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	p := &memPrivate{}

	diags := providerutil.SetPrivateEtag(ctx, p, `W/"abc123"`)
	if diags.HasError() {
		t.Fatalf("SetPrivateEtag: %v", diags)
	}
	got, diags := providerutil.GetPrivateEtag(ctx, p)
	if diags.HasError() {
		t.Fatalf("GetPrivateEtag: %v", diags)
	}
	if got != `W/"abc123"` {
		t.Fatalf("got %q, want W/\"abc123\"", got)
	}
}

func TestPrivateEtagAbsent(t *testing.T) {
	t.Parallel()
	got, diags := providerutil.GetPrivateEtag(context.Background(), &memPrivate{})
	if diags.HasError() {
		t.Fatalf("GetPrivateEtag: %v", diags)
	}
	if got != "" {
		t.Fatalf("got %q, want empty", got)
	}
}
