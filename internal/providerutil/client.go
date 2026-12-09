package providerutil

import (
	"fmt"

	"github.com/hashicorp/terraform-plugin-framework/diag"
	"github.com/hashicorp/terraform-plugin-framework/types"
	"github.com/togethercomputer/together-go"
	"github.com/togethercomputer/together-go/packages/param"
)

func ClientFromProviderData(providerData any) (*together.Client, diag.Diagnostics) {
	var diags diag.Diagnostics
	if providerData == nil {
		return nil, diags
	}
	client, ok := providerData.(*together.Client)
	if !ok {
		diags.AddError(
			"unexpected configure type",
			fmt.Sprintf("Expected *together.Client, got: %T. Please report this issue to the provider developers.", providerData),
		)
		return nil, diags
	}
	return client, diags
}

// ProjectIDOpt returns a path project ID opt from an optional resource attribute.
// Empty/null values leave the opt omitted so the client default (provider/env) is used.
func ProjectIDOpt(v types.String) param.Opt[string] {
	if v.IsNull() || v.IsUnknown() || v.ValueString() == "" {
		return param.Opt[string]{}
	}
	return together.String(v.ValueString())
}
