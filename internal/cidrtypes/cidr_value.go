package cidrtypes

import (
	"context"
	"fmt"
	"net/netip"

	"github.com/hashicorp/terraform-plugin-framework/attr"
	"github.com/hashicorp/terraform-plugin-framework/attr/xattr"
	"github.com/hashicorp/terraform-plugin-framework/diag"
	"github.com/hashicorp/terraform-plugin-framework/types/basetypes"
)

var (
	_ basetypes.StringValuable                   = (*CIDR)(nil)
	_ basetypes.StringValuableWithSemanticEquals = (*CIDR)(nil)
	_ xattr.ValidateableAttribute                = (*CIDR)(nil)
)

// CIDR is an IPv4/IPv6 address or CIDR prefix string value.
//
// StringSemanticEquals treats equivalent network spellings as equal so Terraform
// keeps the prior (configured) form when the API echoes a canonical CIDR:
//
//   - "203.0.113.7" ≡ "203.0.113.7/32"
//   - "2001:db8::1" ≡ "2001:db8::1/128"
//   - compressed ≡ expanded IPv6 forms of the same prefix
type CIDR struct {
	basetypes.StringValue
}

// Type returns CIDRType.
func (v CIDR) Type(context.Context) attr.Type {
	return CIDRType{}
}

// Equal returns true if the given value is byte-for-byte equivalent.
func (v CIDR) Equal(o attr.Value) bool {
	other, ok := o.(CIDR)
	if !ok {
		return false
	}
	return v.StringValue.Equal(other.StringValue)
}

// StringSemanticEquals reports whether two CIDR/IP strings name the same prefix.
func (v CIDR) StringSemanticEquals(_ context.Context, newValuable basetypes.StringValuable) (bool, diag.Diagnostics) {
	var diags diag.Diagnostics

	newValue, ok := newValuable.(CIDR)
	if !ok {
		diags.AddError(
			"Semantic Equality Check Error",
			"An unexpected value type was received while performing semantic equality checks. "+
				"Please report this to the provider developers.\n\n"+
				"Expected Value Type: "+fmt.Sprintf("%T", v)+"\n"+
				"Got Value Type: "+fmt.Sprintf("%T", newValuable),
		)
		return false, diags
	}

	return CIDRSemanticallyEqual(v.ValueString(), newValue.ValueString()), diags
}

// ValidateAttribute requires a parseable IPv4/IPv6 address or CIDR prefix.
func (v CIDR) ValidateAttribute(_ context.Context, req xattr.ValidateAttributeRequest, resp *xattr.ValidateAttributeResponse) {
	if v.IsNull() || v.IsUnknown() {
		return
	}

	if _, err := ParseIPOrPrefix(v.ValueString()); err != nil {
		resp.Diagnostics.AddAttributeError(
			req.Path,
			"Invalid IP / CIDR String Value",
			"A string value was provided that is not a valid IPv4/IPv6 address or CIDR prefix.\n\n"+
				"Given Value: "+v.ValueString()+"\n"+
				"Error: "+err.Error(),
		)
	}
}

// NewCIDRNull creates a null CIDR.
func NewCIDRNull() CIDR {
	return CIDR{StringValue: basetypes.NewStringNull()}
}

// NewCIDRUnknown creates an unknown CIDR.
func NewCIDRUnknown() CIDR {
	return CIDR{StringValue: basetypes.NewStringUnknown()}
}

// NewCIDRValue creates a known CIDR from s.
func NewCIDRValue(s string) CIDR {
	return CIDR{StringValue: basetypes.NewStringValue(s)}
}

// ParseIPOrPrefix parses a bare IP (as a host /32 or /128) or a CIDR prefix.
func ParseIPOrPrefix(s string) (netip.Prefix, error) {
	if p, err := netip.ParsePrefix(s); err == nil {
		return p, nil
	}
	addr, err := netip.ParseAddr(s)
	if err != nil {
		return netip.Prefix{}, fmt.Errorf("not an IP address or CIDR prefix: %w", err)
	}
	bits := 32
	if addr.Is6() {
		bits = 128
	}
	return netip.PrefixFrom(addr, bits), nil
}

// CIDRSemanticallyEqual reports whether a and b name the same network prefix.
// Bare hosts are treated as /32 (IPv4) or /128 (IPv6). Unparseable values are
// equal only when the raw strings match.
func CIDRSemanticallyEqual(a, b string) bool {
	if a == b {
		return true
	}
	pa, errA := ParseIPOrPrefix(a)
	pb, errB := ParseIPOrPrefix(b)
	if errA != nil || errB != nil {
		return false
	}
	return pa.Addr() == pb.Addr() && pa.Bits() == pb.Bits()
}
