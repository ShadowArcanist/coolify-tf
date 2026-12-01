package common

import (
	"context"
	"fmt"
	"regexp"

	"github.com/hashicorp/terraform-plugin-framework/attr"
	"github.com/hashicorp/terraform-plugin-framework/diag"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/int64planmodifier"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/planmodifier"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/stringplanmodifier"
	"github.com/hashicorp/terraform-plugin-framework/schema/validator"
	"github.com/hashicorp/terraform-plugin-framework/types"
	"github.com/hashicorp/terraform-plugin-go/tftypes"
)

// ComputedString is an Optional + Computed string that keeps its state value when it is not configured.
func ComputedString(description string, validators ...validator.String) schema.StringAttribute {
	return schema.StringAttribute{
		MarkdownDescription: description, Optional: true, Computed: true, Validators: validators,
		PlanModifiers: []planmodifier.String{stringplanmodifier.UseStateForUnknown()},
	}
}

// ComputedInt64 is an Optional + Computed number that keeps its state value when it is not configured.
func ComputedInt64(description string) schema.Int64Attribute {
	return schema.Int64Attribute{
		MarkdownDescription: description, Optional: true, Computed: true,
		PlanModifiers: []planmodifier.Int64{int64planmodifier.UseStateForUnknown()},
	}
}

// KnownBoolPointer returns nil for an unknown or null value.
func KnownBoolPointer(v types.Bool) *bool {
	if v.IsUnknown() {
		return nil
	}
	return v.ValueBoolPointer()
}

// KnownInt64Pointer returns nil for an unknown or null value.
func KnownInt64Pointer(v types.Int64) *int64 {
	if v.IsUnknown() {
		return nil
	}
	return v.ValueInt64Pointer()
}

// FullyKnown reports whether the value and everything in it is known.
func FullyKnown(v attr.Value) bool {
	tv, err := v.ToTerraformValue(context.Background())
	return err == nil && tv.IsFullyKnown()
}

// KnownStringPointer returns nil for an unknown or null value: Coolify then keeps or sets its default.
func KnownStringPointer(v types.String) *string {
	if v.IsUnknown() {
		return nil
	}
	return v.ValueStringPointer()
}

// EmptyIsNull maps "" (a value an older server may not have) to null.
func EmptyIsNull(v string) types.String {
	if v == "" {
		return types.StringNull()
	}
	return types.StringValue(v)
}

// Values are the attributes of a plan or state, by name.
type Values map[string]attr.Value

// Str returns the string attribute, null when it is missing or not a string.
func (v Values) Str(name string) types.String {
	if x, ok := v[name].(types.String); ok {
		return x
	}
	return types.StringNull()
}

// Int64 returns the number attribute, null when it is missing or not a number.
func (v Values) Int64(name string) types.Int64 {
	if x, ok := v[name].(types.Int64); ok {
		return x
	}
	return types.Int64Null()
}

// ValuesFrom reads a plan or state (get is its Get method) as a map of attributes.
func ValuesFrom(ctx context.Context, get func(context.Context, any) diag.Diagnostics, diags *diag.Diagnostics) Values {
	var obj types.Object
	diags.Append(get(ctx, &obj)...)
	return obj.Attributes()
}

// Bool returns the bool attribute, null when it is missing or not a bool.
func (v Values) Bool(name string) types.Bool {
	if x, ok := v[name].(types.Bool); ok {
		return x
	}
	return types.BoolNull()
}

// NullValue returns the null value of the type.
func NullValue(ctx context.Context, t attr.Type) attr.Value {
	v, err := t.ValueFromTerraform(ctx, tftypes.NewValue(t.TerraformType(ctx), nil))
	if err != nil {
		panic(fmt.Sprintf("null value of %s: %v", t, err)) // only for the schema's own types
	}
	return v
}

// DomainPattern is a domain in the form Coolify stores it: lower-case http(s) URL without a port.
// Coolify lower-cases the scheme and host and moves a port into its port overrides
// (DomainPortOverrides::normalize). validateApplicationDomains wants a host name with a dot, and
// refuses the characters that FILTER_VALIDATE_URL drops (spaces, non-ASCII) and ` $ ; & | < > ( ) \
// (APPLICATION_DOMAIN_FORBIDDEN_PATTERN).
// https://github.com/coollabsio/coolify/blob/v4.7.10/app/Support/ValidationPatterns.php#L646-L696
var DomainPattern = regexp.MustCompile(`^https?://[a-z0-9](?:[a-z0-9-]{0,61}[a-z0-9])?(?:\.[a-z0-9](?:[a-z0-9-]{0,61}[a-z0-9])?)+` +
	`(?:/[A-Za-z0-9\-_.+!*'{}^~\[\]#%"/?:@=]*)?$`)

// AlreadyExists is the text to add to Coolify's 409 answer of a create: the object (e.g. `the
// variable KEY`) exists, so the resource must import it. id is its import ID.
func AlreadyExists(object, id string) string {
	return fmt.Sprintf("\n\n%s already exists in Coolify: someone made it in the Coolify UI, through the API or "+
		"with another Terraform configuration. To manage it with this resource, import it (an import block with id = %q), "+
		"or remove it in Coolify.", object, id)
}
