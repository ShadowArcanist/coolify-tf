package common

import (
	"context"
	_ "embed"
	"fmt"
	"strings"

	"github.com/hashicorp/terraform-plugin-framework/schema/validator"
)

// timezones.txt is PHP's timezone_identifiers_list() in the Coolify image. Go's time.LoadLocation
// is no copy: it also takes old names such as "US/Eastern", which Coolify refuses.
//
//go:embed timezones.txt
var timezoneList string

var timezones = func() map[string]bool {
	out := map[string]bool{}
	for line := range strings.Lines(timezoneList) {
		if line = strings.TrimSpace(line); line != "" && !strings.HasPrefix(line, "#") {
			out[line] = true
		}
	}
	return out
}()

// ValidTimezone copies validate_timezone() (bootstrap/helpers/shared.php): a name of PHP's
// timezone_identifiers_list().
func ValidTimezone(s string) bool {
	return timezones[s]
}

// Timezone refuses a value that validate_timezone() refuses.
func Timezone() validator.String { return timezoneValidator{} }

type timezoneValidator struct{}

func (timezoneValidator) Description(context.Context) string {
	return "must be a timezone name, e.g. Europe/Berlin or UTC"
}

func (v timezoneValidator) MarkdownDescription(ctx context.Context) string { return v.Description(ctx) }

func (v timezoneValidator) ValidateString(ctx context.Context, req validator.StringRequest, resp *validator.StringResponse) {
	if req.ConfigValue.IsNull() || req.ConfigValue.IsUnknown() || ValidTimezone(req.ConfigValue.ValueString()) {
		return
	}
	resp.Diagnostics.AddAttributeError(req.Path, "Invalid timezone",
		fmt.Sprintf("Coolify refuses %q: the value %s (a name of the IANA time zone database; old names such as US/Eastern are refused).",
			req.ConfigValue.ValueString(), v.Description(ctx)))
}
