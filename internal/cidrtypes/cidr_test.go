package cidrtypes_test

import (
	"context"
	"testing"

	"github.com/hashicorp/terraform-plugin-framework/attr"
	"github.com/hashicorp/terraform-plugin-framework/attr/xattr"
	"github.com/hashicorp/terraform-plugin-framework/path"
	"github.com/hashicorp/terraform-plugin-framework/types"
	"github.com/hashicorp/terraform-plugin-framework/types/basetypes"
	"github.com/togethercomputer/terraform-provider-together/internal/cidrtypes"
)

func TestCIDRSemanticallyEqual(t *testing.T) {
	t.Parallel()
	cases := []struct {
		a, b string
		want bool
	}{
		{"203.0.113.7", "203.0.113.7", true},
		{"203.0.113.7", "203.0.113.7/32", true},
		{"203.0.113.7/32", "203.0.113.7", true},
		{"203.0.113.0/24", "203.0.113.0/24", true},
		{"203.0.113.7", "203.0.113.8/32", false},
		{"203.0.113.0/24", "203.0.113.0/25", false},
		{"2001:db8::1", "2001:db8::1/128", true},
		{"2001:db8::1/128", "2001:db8::1", true},
		{"2001:db8::1", "2001:0db8:0:0:0:0:0:1/128", true},
		{"2001:db8::/64", "2001:db8:0:0::/64", true},
		{"2001:db8::1", "2001:db8::2/128", false},
		{"not-an-ip", "203.0.113.7", false},
		{"not-an-ip", "not-an-ip", true},
		{"", "203.0.113.7", false},
	}
	for _, tc := range cases {
		if got := cidrtypes.CIDRSemanticallyEqual(tc.a, tc.b); got != tc.want {
			t.Errorf("CIDRSemanticallyEqual(%q, %q)=%v want %v", tc.a, tc.b, got, tc.want)
		}
	}
}

func TestCIDRStringSemanticEquals(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	prior := cidrtypes.NewCIDRValue("203.0.113.7")
	api := cidrtypes.NewCIDRValue("203.0.113.7/32")
	eq, diags := prior.StringSemanticEquals(ctx, api)
	if diags.HasError() {
		t.Fatalf("unexpected diags: %v", diags)
	}
	if !eq {
		t.Fatal("bare IP should semantically equal /32")
	}

	diff := cidrtypes.NewCIDRValue("203.0.113.8/32")
	eq, diags = prior.StringSemanticEquals(ctx, diff)
	if diags.HasError() {
		t.Fatalf("unexpected diags: %v", diags)
	}
	if eq {
		t.Fatal("different hosts must not be semantically equal")
	}

	v6prior := cidrtypes.NewCIDRValue("2001:db8::1")
	v6api := cidrtypes.NewCIDRValue("2001:db8::1/128")
	eq, diags = v6prior.StringSemanticEquals(ctx, v6api)
	if diags.HasError() {
		t.Fatalf("unexpected diags: %v", diags)
	}
	if !eq {
		t.Fatal("IPv6 host should semantically equal /128")
	}
}

func TestCIDRValidateAttribute(t *testing.T) {
	t.Parallel()
	ctx := context.Background()

	ok := cidrtypes.NewCIDRValue("203.0.113.7")
	var resp xattr.ValidateAttributeResponse
	ok.ValidateAttribute(ctx, xattr.ValidateAttributeRequest{Path: path.Root("ip_allowlist")}, &resp)
	if resp.Diagnostics.HasError() {
		t.Fatalf("bare IP should validate: %v", resp.Diagnostics)
	}

	okCIDR := cidrtypes.NewCIDRValue("203.0.113.0/24")
	resp = xattr.ValidateAttributeResponse{}
	okCIDR.ValidateAttribute(ctx, xattr.ValidateAttributeRequest{Path: path.Root("ip_allowlist")}, &resp)
	if resp.Diagnostics.HasError() {
		t.Fatalf("CIDR should validate: %v", resp.Diagnostics)
	}

	bad := cidrtypes.NewCIDRValue("not-a-cidr")
	resp = xattr.ValidateAttributeResponse{}
	bad.ValidateAttribute(ctx, xattr.ValidateAttributeRequest{Path: path.Root("ip_allowlist")}, &resp)
	if !resp.Diagnostics.HasError() {
		t.Fatal("invalid CIDR should error")
	}
}

func TestPreferConfiguredList(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	elemType := cidrtypes.CIDRType{}

	priorElems := []attr.Value{
		cidrtypes.NewCIDRValue("203.0.113.7"),
		cidrtypes.NewCIDRValue("2001:db8::1"),
	}
	prior, diags := types.ListValue(elemType, priorElems)
	if diags.HasError() {
		t.Fatalf("prior: %v", diags)
	}

	apiElems := []attr.Value{
		cidrtypes.NewCIDRValue("203.0.113.7/32"),
		cidrtypes.NewCIDRValue("2001:db8::1/128"),
	}
	api, diags := types.ListValue(elemType, apiElems)
	if diags.HasError() {
		t.Fatalf("api: %v", diags)
	}

	got := cidrtypes.PreferConfiguredList(ctx, prior, api)
	var strs []string
	if diags := got.ElementsAs(ctx, &strs, false); diags.HasError() {
		t.Fatalf("elements: %v", diags)
	}
	if len(strs) != 2 || strs[0] != "203.0.113.7" || strs[1] != "2001:db8::1" {
		t.Fatalf("PreferConfigured should keep prior forms, got %#v", strs)
	}

	// Real membership drift: API adds a different prefix → take API spelling.
	apiDriftElems := []attr.Value{
		cidrtypes.NewCIDRValue("203.0.113.8/32"),
	}
	apiDrift, diags := types.ListValue(elemType, apiDriftElems)
	if diags.HasError() {
		t.Fatalf("apiDrift: %v", diags)
	}
	got = cidrtypes.PreferConfiguredList(ctx, prior, apiDrift)
	if diags := got.ElementsAs(ctx, &strs, false); diags.HasError() {
		t.Fatalf("elements: %v", diags)
	}
	if len(strs) != 1 || strs[0] != "203.0.113.8/32" {
		t.Fatalf("different membership must take API, got %#v", strs)
	}
}

func TestCIDRTypeValueFromString(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	typ := cidrtypes.CIDRType{}
	v, diags := typ.ValueFromString(ctx, basetypes.NewStringValue("203.0.113.7/32"))
	if diags.HasError() {
		t.Fatalf("ValueFromString: %v", diags)
	}
	cidr, ok := v.(cidrtypes.CIDR)
	if !ok {
		t.Fatalf("got %T", v)
	}
	if cidr.ValueString() != "203.0.113.7/32" {
		t.Fatalf("value=%q", cidr.ValueString())
	}
}
