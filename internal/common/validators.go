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

// laravelTrimmed is a character that Laravel's Str::trim removes at the start and the end of a
// string: PCRE's \s with /u (Unicode white space), NUL, and Str::INVISIBLE_CHARACTERS (zero-width
// characters, fillers such as U+3164 that are letters, and marks such as U+034F that are not).
// https://github.com/laravel/framework/blob/v12.74.0/src/Illuminate/Support/Str.php#L32 and #L1608-L1620
const laravelTrimmed = `[\s\v\p{Z}\x{85}\x00\x{AD}\x{34F}\x{61C}\x{115F}\x{1160}\x{17B4}\x{17B5}\x{180E}\x{200B}-\x{200F}` +
	`\x{2060}-\x{2065}\x{206A}-\x{206F}\x{2800}\x{3164}\x{FEFF}\x{FFA0}\x{1D159}\x{1D173}-\x{1D17A}\x{E0020}]`

// Trimmed refuses a value that starts or ends with whitespace or an invisible character. Coolify
// trims every string it receives (Laravel's TrimStrings middleware with Str::trim), so it would
// store a value that is not the configured one and Terraform would fail with "Provider produced
// inconsistent result". Str::trim removes more than Go's \s: no-break spaces, \v, zero-width
// characters and some letters (U+3164 HANGUL FILLER).
func Trimmed() validator.String {
	return trimmed{}
}

type trimmed struct{}

func (trimmed) Description(context.Context) string {
	return "must not start or end with whitespace or an invisible character, because Coolify removes it"
}

func (v trimmed) MarkdownDescription(ctx context.Context) string { return v.Description(ctx) }

func (v trimmed) ValidateString(ctx context.Context, req validator.StringRequest, resp *validator.StringResponse) {
	if req.ConfigValue.IsNull() || req.ConfigValue.IsUnknown() {
		return
	}
	if value := req.ConfigValue.ValueString(); trimsTo(value) != value {
		resp.Diagnostics.AddAttributeError(req.Path, "Invalid Attribute Value Match",
			fmt.Sprintf("Attribute %s %s, got: %q", req.Path, v.Description(ctx), value))
	}
}

var (
	leadingTrimmed  = regexp.MustCompile(`^` + laravelTrimmed + `+`)
	trailingTrimmed = regexp.MustCompile(laravelTrimmed + `+$`)
)

// trimsTo returns the value as Coolify stores it after Laravel's TrimStrings middleware (Str::trim).
func trimsTo(value string) string {
	return trailingTrimmed.ReplaceAllString(leadingTrimmed.ReplaceAllString(value, ""), "")
}

var (
	// ValidationPatterns::NAME_PATTERN and DESCRIPTION_PATTERN. Coolify's \s (PCRE with /u) can
	// match more whitespace than Go's, so \v, \p{Z} and U+0085 are allowed too: never refuse what
	// Coolify takes.
	namePattern        = regexp.MustCompile(`^[\p{L}\p{M}\p{N}\s\v\p{Z}\x{85}\-_.@/&()#,:+]*$`)
	descriptionPattern = regexp.MustCompile(`^[\p{L}\p{M}\p{N}\s\v\p{Z}\x{85}\-_.,!?()'"+=*@/&]*$`)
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

// NotZero refuses the string "0" for a field that Coolify checks with PHP's `! $request->field`:
// PHP treats "0" as empty, so Coolify replaces it with its default (or refuses it), and the
// apply would fail with an inconsistent result.
func NotZero() validator.String {
	return stringvalidator.RegexMatches(notZeroPattern, `must not be "0": Coolify treats "0" as empty and replaces it`)
}

// notZeroPattern is any value but "0" (and ""): one character that is not 0, or two or more.
var notZeroPattern = regexp.MustCompile(`^(?s:[^0]|..+)$`)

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
// A-Z) and without HTML tags or NUL characters (strip_tags removes both), 2 to 255 characters.
// Another name would come back changed.
func TagName() []validator.String {
	return []validator.String{
		Characters(2, 255),
		Trimmed(),
		stringvalidator.RegexMatches(regexp.MustCompile(`^[^A-Z<\x00]*$`),
			"must be lower case and must not contain < or a NUL character, because Coolify changes the name"),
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
