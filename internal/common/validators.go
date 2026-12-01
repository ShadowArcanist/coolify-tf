package common

import (
	"context"
	"fmt"
	"net/netip"
	"regexp"
	"strings"

	"github.com/hashicorp/terraform-plugin-framework-validators/stringvalidator"
	"github.com/hashicorp/terraform-plugin-framework/schema/validator"
)

// Trimmed refuses a value that starts or ends with whitespace. Coolify trims every string it
// receives (Laravel's TrimStrings middleware), so it would store a value that is not the
// configured one and Terraform would fail with "Provider produced inconsistent result".
func Trimmed() validator.String {
	return stringvalidator.RegexMatches(regexp.MustCompile(`^(\S(?s:.*\S)?)?$`),
		"must not start or end with whitespace, because Coolify removes it")
}

var (
	// ValidationPatterns::NAME_PATTERN and DESCRIPTION_PATTERN. Coolify's \s (PCRE with /u) can
	// match more whitespace than Go's, so \v and \p{Z} are allowed too: never refuse what Coolify takes.
	namePattern        = regexp.MustCompile(`^[\p{L}\p{M}\p{N}\s\v\p{Z}\-_.@/&()#,:+]*$`)
	descriptionPattern = regexp.MustCompile(`^[\p{L}\p{M}\p{N}\s\v\p{Z}\-_.,!?()'"+=*@/&]*$`)
)

// Characters checks the length in characters, as Laravel's min and max rules count them
// (stringvalidator.LengthBetween counts bytes).
func Characters(minimum, maximum int) validator.String {
	return stringvalidator.RegexMatches(regexp.MustCompile(fmt.Sprintf(`^(?s:.){%d,%d}$`, minimum, maximum)),
		fmt.Sprintf("must be %d to %d characters", minimum, maximum))
}

// NameRules checks a name like ValidationPatterns::nameRules(): 3 to 255 characters, letters,
// numbers, spaces and - _ . @ / & ( ) # , : +, without whitespace around it.
func NameRules(extra ...validator.String) []validator.String {
	return append([]validator.String{
		Characters(3, 255),
		Trimmed(),
		stringvalidator.RegexMatches(namePattern, "may only contain letters, numbers, spaces and - _ . @ / & ( ) # , : +"),
	}, extra...)
}

// DescriptionRules checks a description like ValidationPatterns::descriptionRules(): up to 255
// characters, letters, numbers, spaces and - _ . , ! ? ( ) ' " + = * @ / &. "" is refused too:
// Coolify stores it as null.
func DescriptionRules() []validator.String {
	return []validator.String{
		Characters(1, 255),
		Trimmed(),
		stringvalidator.RegexMatches(descriptionPattern, `may only contain letters, numbers, spaces and - _ . , ! ? ( ) ' " + = * @ / &`),
	}
}

// TagName checks a tag name like Coolify stores it: trimmed, lower case (strtolower changes only
// A-Z) and without HTML tags (strip_tags), 2 to 255 characters. Another name would come back
// changed.
func TagName() []validator.String {
	return []validator.String{
		Characters(2, 255),
		Trimmed(),
		stringvalidator.RegexMatches(regexp.MustCompile(`^[^A-Z<]*$`),
			"must be lower case and must not contain <, because Coolify changes the name"),
	}
}

// EmailAddress checks Laravel's `email` rule (RFC validation) only for the basic form: a local
// part, @ and a domain. Coolify checks the rest.
func EmailAddress() validator.String {
	return stringvalidator.RegexMatches(regexp.MustCompile(`^[^@\s]+@[^@\s]+$`), "must be an email address")
}

// Hostname copies App\Rules\ValidHostname (RFC 1123): labels of 1 to 63 letters, digits and
// hyphens, not starting or ending with a hyphen, at most 253 characters.
func Hostname() validator.String {
	return stringvalidator.All(stringvalidator.LengthAtMost(253), stringvalidator.RegexMatches(
		regexp.MustCompile(`^[A-Za-z0-9]([A-Za-z0-9-]{0,61}[A-Za-z0-9])?(\.[A-Za-z0-9]([A-Za-z0-9-]{0,61}[A-Za-z0-9])?)*$`),
		"must be a host name: letters, digits, hyphens and dots"))
}

// CanonicalIPv6 refuses an IPv6 address that is not in its short lower-case form (RFC 5952) or
// has brackets. Coolify stores the short form (normalizeIpAddress), so another form would come
// back changed. Host names and IPv4 addresses pass.
type CanonicalIPv6 struct{}

func (CanonicalIPv6) Description(context.Context) string {
	return "an IPv6 address must be in its short lower-case form without brackets"
}

func (v CanonicalIPv6) MarkdownDescription(ctx context.Context) string { return v.Description(ctx) }

func (CanonicalIPv6) ValidateString(ctx context.Context, req validator.StringRequest, resp *validator.StringResponse) {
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
