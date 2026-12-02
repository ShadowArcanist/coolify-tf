package common

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"strconv"
	"strings"

	"github.com/hashicorp/terraform-plugin-framework/path"
	"github.com/hashicorp/terraform-plugin-framework/resource"
	"github.com/hashicorp/terraform-plugin-framework/types"
)

// The community providers that users move from with `moved {}` blocks (docs-src/internal/plan/13-migration.md).
const (
	CoolifyTerraformProvider = "registry.terraform.io/coolify-terraform/coolify"
	SierraJCProvider         = "registry.terraform.io/sierrajc/coolify"
)

// MoveSource is a resource type of another provider whose state can move into one of ours.
type MoveSource struct {
	// Provider is the full source provider address, e.g. CoolifyTerraformProvider.
	Provider string
	// Type is the source resource type, e.g. coolify_environment.
	Type string
	// Copy maps our attribute to theirs. Only the identity is copied (uuids of the object and its
	// parents, numeric ids): the refresh after the move reads everything else from Coolify. A
	// string or a number of theirs fits a String or an Int64 attribute of ours.
	Copy map[string]string
	// Optional maps attributes that are copied when the source has them.
	Optional map[string]string
	// Fixed sets our attributes to constant values (the fixed id of a settings resource).
	Fixed map[string]string
	// When names a source attribute that must be set for this source to apply: one of their
	// types can match several of ours (an environment_variable of an application or a service).
	When string
	// WhenValue, if set, is the value that the When attribute must have (a shared variable's scope).
	WhenValue string
}

// MoveFrom returns the state mover for `moved {}` blocks from the sources. A move from any
// other provider or type leaves the target state unset, so Terraform reports that the move is
// not supported.
func MoveFrom(sources ...MoveSource) []resource.StateMover {
	return []resource.StateMover{{
		StateMover: func(ctx context.Context, req resource.MoveStateRequest, resp *resource.MoveStateResponse) {
			for _, src := range sources {
				if !strings.EqualFold(req.SourceProviderAddress, src.Provider) || req.SourceTypeName != src.Type {
					continue
				}
				if req.SourceRawState == nil || req.SourceRawState.JSON == nil {
					resp.Diagnostics.AddError("Cannot move the resource", "The state of "+src.Type+" is empty.")
					return
				}
				// Numbers as written: a float64 would round ids over 2^53 and turn 1e300 into MinInt64.
				var raw map[string]any
				decoder := json.NewDecoder(bytes.NewReader(req.SourceRawState.JSON))
				decoder.UseNumber()
				if err := decoder.Decode(&raw); err != nil {
					resp.Diagnostics.AddError("Cannot move the resource", "Reading the state of "+src.Type+": "+err.Error())
					return
				}
				if v, _ := raw[src.When].(string); src.When != "" && (v == "" || (src.WhenValue != "" && v != src.WhenValue)) {
					continue
				}
				set := func(ours string, v any) bool {
					value, ok := moveValue(ctx, resp, ours, v)
					if ok {
						resp.Diagnostics.Append(resp.TargetState.SetAttribute(ctx, path.Root(ours), value)...)
					}
					return ok
				}
				for ours, theirs := range src.Optional {
					set(ours, raw[theirs])
				}
				for ours, value := range src.Fixed {
					set(ours, value)
				}
				for ours, theirs := range src.Copy {
					if !set(ours, raw[theirs]) {
						resp.Diagnostics.AddError("Cannot move the resource",
							fmt.Sprintf("The state of %s has no %s. Import the object instead.", src.Type, theirs))
						return
					}
				}
				return
			}
		},
	}}
}

// moveValue converts a source value (a string or a JSON number that is an integer) to the type of
// our attribute. It answers false for a missing or empty value and for one that does not fit.
func moveValue(ctx context.Context, resp *resource.MoveStateResponse, ours string, v any) (any, bool) {
	typ, diags := resp.TargetState.Schema.TypeAtPath(ctx, path.Root(ours))
	if diags.HasError() {
		resp.Diagnostics.Append(diags...)
		return nil, false
	}
	var s string
	switch v := v.(type) {
	case string:
		s = v
	case json.Number:
		n, ok := jsonInt(v.String())
		if !ok {
			return nil, false
		}
		s = strconv.FormatInt(n, 10)
	}
	if s == "" {
		return nil, false
	}
	if typ.Equal(types.Int64Type) {
		n, err := strconv.ParseInt(s, 10, 64)
		if err != nil {
			return nil, false
		}
		return types.Int64Value(n), true
	}
	return types.StringValue(s), true
}

// jsonInt is the int64 of a JSON number that is an integer (5, 5.0, 1e3, 50e-1), from its digits:
// a float64 would round 9007199254740993.0 and take -9223372036854776000 as MinInt64.
func jsonInt(text string) (int64, bool) {
	mantissa, exponent, hasExponent := strings.Cut(strings.ToLower(text), "e")
	negative := strings.HasPrefix(mantissa, "-")
	whole, fraction, _ := strings.Cut(strings.TrimPrefix(mantissa, "-"), ".")
	digits := strings.TrimLeft(whole+fraction, "0")
	if digits == "" {
		return 0, whole+fraction != "" // zero, with any exponent
	}
	shift := -len(fraction) // the value is digits × 10^shift
	if hasExponent {
		e, err := strconv.Atoi(exponent)
		// Out of these bounds the value is a fraction or has more than 19 digits.
		if err != nil || e > 40 || e < -len(text)-40 {
			return 0, false
		}
		shift += e
	}
	for shift < 0 && strings.HasSuffix(digits, "0") {
		digits, shift = digits[:len(digits)-1], shift+1
	}
	if shift < 0 || len(digits)+shift > 19 {
		return 0, false
	}
	digits += strings.Repeat("0", shift)
	if negative {
		digits = "-" + digits
	}
	n, err := strconv.ParseInt(digits, 10, 64)
	return n, err == nil
}
