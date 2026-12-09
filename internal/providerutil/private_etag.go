package providerutil

import (
	"context"
	"encoding/json"

	"github.com/hashicorp/terraform-plugin-framework/diag"
)

// PrivateEtagKey is the Framework private-state key for optimistic-concurrency
// etags. Etag is never exposed in the Terraform schema.
const PrivateEtagKey = "etag"

// PrivateData is the GetKey/SetKey surface on resource request/response Private.
type PrivateData interface {
	GetKey(context.Context, string) ([]byte, diag.Diagnostics)
	SetKey(context.Context, string, []byte) diag.Diagnostics
}

// SetPrivateEtag stores etag in private state (JSON-encoded string).
func SetPrivateEtag(ctx context.Context, private PrivateData, etag string) diag.Diagnostics {
	var diags diag.Diagnostics
	if private == nil {
		diags.AddError("uninitialized private state", "cannot store etag in private state")
		return diags
	}
	b, err := json.Marshal(etag)
	if err != nil {
		diags.AddError("failed to encode etag for private state", err.Error())
		return diags
	}
	diags.Append(private.SetKey(ctx, PrivateEtagKey, b)...)
	return diags
}

// GetPrivateEtag reads etag from private state. Empty string if absent.
func GetPrivateEtag(ctx context.Context, private PrivateData) (string, diag.Diagnostics) {
	if private == nil {
		return "", nil
	}
	b, diags := private.GetKey(ctx, PrivateEtagKey)
	if diags.HasError() || len(b) == 0 {
		return "", diags
	}
	var etag string
	if err := json.Unmarshal(b, &etag); err != nil {
		diags.AddError("failed to decode etag from private state", err.Error())
		return "", diags
	}
	return etag, diags
}
