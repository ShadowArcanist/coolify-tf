package provider

import (
	"context"
	"fmt"
	"net/netip"
	"regexp"
	"strings"

	"github.com/hashicorp/terraform-plugin-framework-validators/stringvalidator"
	"github.com/hashicorp/terraform-plugin-framework/schema/validator"
)

// trimmed refuses a value that starts or ends with whitespace. Coolify trims every string it
// receives (Laravel's TrimStrings middleware), so it would store a value that is not the
// configured one and Terraform would fail with "Provider produced inconsistent result".
func trimmed() validator.String {
	return stringvalidator.RegexMatches(regexp.MustCompile(`^(\S(?s:.*\S)?)?$`),
		"must not start or end with whitespace, because Coolify removes it")
}

// canonicalIPv6 refuses an IPv6 address that is not in its short lower-case form (RFC 5952) or
// has brackets. Coolify stores the short form (normalizeIpAddress), so another form would come
// back changed. Host names and IPv4 addresses pass.
type canonicalIPv6 struct{}

func (canonicalIPv6) Description(context.Context) string {
	return "an IPv6 address must be in its short lower-case form without brackets"
}

func (v canonicalIPv6) MarkdownDescription(ctx context.Context) string { return v.Description(ctx) }

func (canonicalIPv6) ValidateString(ctx context.Context, req validator.StringRequest, resp *validator.StringResponse) {
	if req.ConfigValue.IsNull() || req.ConfigValue.IsUnknown() {
		return
	}
	value := req.ConfigValue.ValueString()
	addr, err := netip.ParseAddr(strings.Trim(value, "[]"))
	if err != nil || !addr.Is6() || addr.Is4In6() {
		return
	}
	if short := addr.String(); short != value {
		resp.Diagnostics.AddAttributeError(req.Path, "IPv6 address not in short form",
			fmt.Sprintf("Coolify stores %q as %q. Use %q in the configuration.", value, short, short))
	}
}
