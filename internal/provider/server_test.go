package provider_test

import (
	"testing"

	"github.com/coollabsio/terraform-provider-coolify/internal/provider"
	"github.com/hashicorp/terraform-plugin-go/tftypes"
)

// TestDiffers checks the comparison of the plan with the new state after a create or update: a
// known planned value must come back equal; unknown parts may take any value, as in Terraform's own
// check.
func TestDiffers(t *testing.T) {
	str := func(s string) tftypes.Value { return tftypes.NewValue(tftypes.String, s) }
	unknown := tftypes.NewValue(tftypes.String, tftypes.UnknownValue)
	obj := tftypes.Object{AttributeTypes: map[string]tftypes.Type{"a": tftypes.String, "b": tftypes.String}}
	object := func(a, b tftypes.Value) tftypes.Value {
		return tftypes.NewValue(obj, map[string]tftypes.Value{"a": a, "b": b})
	}
	list := func(items ...tftypes.Value) tftypes.Value {
		return tftypes.NewValue(tftypes.List{ElementType: tftypes.String}, items)
	}
	set := func(items ...tftypes.Value) tftypes.Value {
		return tftypes.NewValue(tftypes.Set{ElementType: tftypes.String}, items)
	}
	for _, c := range []struct {
		name           string
		planned, value tftypes.Value
		want           bool
	}{
		{"same string", str("x"), str("x"), false},
		{"other string", str("x"), str("y"), true},
		{"unknown takes anything", unknown, str("y"), false},
		{"null planned, value back", tftypes.NewValue(tftypes.String, nil), str("y"), true},
		{"object, known part equal", object(str("x"), unknown), object(str("x"), str("z")), false},
		{"object, known part differs", object(str("x"), unknown), object(str("y"), str("z")), true},
		{"list, known item differs", list(str("x"), unknown), list(str("y"), str("z")), true},
		{"list, other length", list(str("x"), unknown), list(str("x")), true},
		{"set with unknown parts is not compared", set(str("x"), unknown), set(str("y"), str("z")), false},
		{"known set differs", set(str("x")), set(str("y")), true},
	} {
		if got := provider.Differs(c.planned, c.value); got != c.want {
			t.Errorf("%s: differs = %t, want %t", c.name, got, c.want)
		}
	}
}
