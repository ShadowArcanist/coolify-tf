package emulator

import (
	"regexp"
	"slices"
	"strings"
)

// What Coolify does to the strings of every request before the controller sees them.

// laravelWhitespace is what Laravel's Str::trim removes at both ends: PCRE's \s with /u (PHP sets
// PCRE2_UCP), the default characters of trim() and Str::INVISIBLE_CHARACTERS.
// https://github.com/laravel/framework/blob/v12.74.0/src/Illuminate/Support/Str.php#L32 and #L1608-L1620
const laravelWhitespace = `[\s\v\p{Z}\x{85}\x00\x{AD}\x{34F}\x{61C}\x{115F}\x{1160}\x{17B4}\x{17B5}\x{180E}\x{200B}-\x{200F}` +
	`\x{2060}-\x{2065}\x{206A}-\x{206F}\x{2800}\x{3164}\x{FEFF}\x{FFA0}\x{1D159}\x{1D173}-\x{1D17A}\x{E0020}]`

var (
	laravelLeading  = regexp.MustCompile(`^` + laravelWhitespace + `+`)
	laravelTrailing = regexp.MustCompile(laravelWhitespace + `+$`)
)

// laravelTrim copies Str::trim($value) without a character list.
func laravelTrim(s string) string {
	return laravelTrailing.ReplaceAllString(laravelLeading.ReplaceAllString(s, ""), "")
}

// untrimmedFields are the keys that Coolify's TrimStrings middleware leaves as they are: passwords,
// and environment variable values, which the model handles itself (EnvironmentVariable::
// withoutEdgeLineBreaks).
// https://github.com/coollabsio/coolify/blob/v4.7.10/app/Http/Middleware/TrimStrings.php#L14-L21
var untrimmedFields = []string{"current_password", "password", "password_confirmation", "value"}

// phpTrim copies PHP's trim() without a character list: " \t\n\r\0\x0B".
func phpTrim(s string) string {
	return strings.Trim(s, " \t\n\r\x00\x0B")
}

// phpStrtolower copies PHP's strtolower (PHP 8.2 and newer): only A-Z change.
func phpStrtolower(s string) string {
	return strings.Map(func(r rune) rune {
		if r >= 'A' && r <= 'Z' {
			return r + 'a' - 'A'
		}
		return r
	}, s)
}

// trimInputString copies TrimStrings (Str::trim, except for untrimmedFields) and
// ConvertEmptyStringsToNull (then "" is null) for a top-level field of the request.
func trimInputString(field, s string) any {
	if !slices.Contains(untrimmedFields, field) {
		s = laravelTrim(s)
	}
	if s == "" {
		return nil
	}
	return s
}
