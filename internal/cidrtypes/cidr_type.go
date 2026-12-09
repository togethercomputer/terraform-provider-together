package cidrtypes

import (
	"context"
	"fmt"

	"github.com/hashicorp/terraform-plugin-framework/attr"
	"github.com/hashicorp/terraform-plugin-framework/diag"
	"github.com/hashicorp/terraform-plugin-framework/types/basetypes"
	"github.com/hashicorp/terraform-plugin-go/tftypes"
)

var _ basetypes.StringTypable = (*CIDRType)(nil)

// CIDRType is a string attribute type for an IPv4/IPv6 address or CIDR prefix.
// Semantic equality treats bare hosts as their host prefixes (/32, /128) and
// normalizes compressed vs expanded IPv6 spellings.
type CIDRType struct {
	basetypes.StringType
}

// String returns a human-readable type name.
func (t CIDRType) String() string {
	return "cidrtypes.CIDRType"
}

// ValueType returns the Value type.
func (t CIDRType) ValueType(context.Context) attr.Value {
	return CIDR{}
}

// Equal returns true if the given type is equivalent.
func (t CIDRType) Equal(o attr.Type) bool {
	other, ok := o.(CIDRType)
	if !ok {
		return false
	}
	return t.StringType.Equal(other.StringType)
}

// ValueFromString wraps a StringValue as a CIDR.
func (t CIDRType) ValueFromString(_ context.Context, in basetypes.StringValue) (basetypes.StringValuable, diag.Diagnostics) {
	return CIDR{StringValue: in}, nil
}

// ValueFromTerraform converts a tftypes.Value into a CIDR.
func (t CIDRType) ValueFromTerraform(ctx context.Context, in tftypes.Value) (attr.Value, error) {
	attrValue, err := t.StringType.ValueFromTerraform(ctx, in)
	if err != nil {
		return nil, err
	}

	stringValue, ok := attrValue.(basetypes.StringValue)
	if !ok {
		return nil, fmt.Errorf("unexpected value type of %T", attrValue)
	}

	stringValuable, diags := t.ValueFromString(ctx, stringValue)
	if diags.HasError() {
		return nil, fmt.Errorf("unexpected error converting StringValue to StringValuable: %v", diags)
	}

	return stringValuable, nil
}
