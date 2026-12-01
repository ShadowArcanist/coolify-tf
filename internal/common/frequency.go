package common

import (
	"context"
	"fmt"
	"math"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/hashicorp/terraform-plugin-framework/schema/validator"
)

// namedFrequencies are the words that Coolify takes instead of a cron expression
// (VALID_CRON_STRINGS in bootstrap/helpers/constants.php).
var namedFrequencies = []string{
	"every_minute", "hourly", "daily", "weekly", "monthly", "yearly",
	"@hourly", "@daily", "@weekly", "@monthly", "@yearly",
}

// ValidFrequency copies validate_cron_expression() of Coolify v4.7.10 (bootstrap/helpers/shared.php):
// a named frequency or a cron expression that poliander/cron 3.4.0 accepts. Scheduled tasks and
// backups use it.
func ValidFrequency(s string) bool {
	if s == "" || s == "0" { // PHP's empty()
		return false
	}
	return slices.Contains(namedFrequencies, s) || validCron(s)
}

// Frequency refuses a value that ValidFrequency refuses.
func Frequency() validator.String { return frequencyValidator{} }

type frequencyValidator struct{}

func (frequencyValidator) Description(context.Context) string {
	return "must be a cron expression with 5 fields or one of " + strings.Join(namedFrequencies, ", ")
}

func (v frequencyValidator) MarkdownDescription(ctx context.Context) string {
	return v.Description(ctx)
}

func (v frequencyValidator) ValidateString(ctx context.Context, req validator.StringRequest, resp *validator.StringResponse) {
	if req.ConfigValue.IsNull() || req.ConfigValue.IsUnknown() || ValidFrequency(req.ConfigValue.ValueString()) {
		return
	}
	resp.Diagnostics.AddAttributeError(req.Path, "Invalid frequency",
		fmt.Sprintf("Coolify refuses %q: the value %s, e.g. \"0 3 * * *\" or \"daily\".", req.ConfigValue.ValueString(), v.Description(ctx)))
}

// The rest copies Poliander\Cron\CronExpression::parse() (poliander/cron 3.4.0, the version in
// Coolify's composer.lock): five fields (minute, hour, day, month, weekday); each a month or
// weekday name, or a list of values, ranges and "*", each with an optional "/step"; and at least one
// date in the next 27 years must match.

var (
	cronBounds    = [5][2]int{{0, 59}, {0, 23}, {1, 31}, {1, 12}, {0, 7}}
	cronNames     = [5]map[string]int{3: {"jan": 1, "feb": 2, "mar": 3, "apr": 4, "may": 5, "jun": 6, "jul": 7, "aug": 8, "sep": 9, "oct": 10, "nov": 11, "dec": 12}, 4: {"sun": 0, "mon": 1, "tue": 2, "wed": 3, "thu": 4, "fri": 5, "sat": 6}}
	cronSpace     = regexp.MustCompile(`[\t\n\v\f\r ]+`) // PCRE's \s without /u
	phpNumberHead = regexp.MustCompile(`^[+-]?(\d+(\.\d*)?|\.\d+)([eE][+-]?\d+)?`)
)

func validCron(expression string) bool {
	segments := cronSpace.Split(strings.Trim(expression, " \t\n\r\x00\v"), -1)
	if len(segments) != 5 {
		return false
	}
	var registers [5]map[int]bool
	for i, segment := range segments {
		registers[i] = map[int]bool{}
		if !parseCronSegment(registers[i], i, segment) {
			return false
		}
	}
	if registers[4][7] {
		registers[4][0] = true
	}
	return cronDateCanMatch(registers)
}

func parseCronSegment(register map[int]bool, index int, segment string) bool {
	if v, ok := cronNames[index][asciiLower(segment)]; ok {
		register[v] = true // a name cannot be part of a list or range
		return true
	}
	for element := range strings.SplitSeq(segment, ",") {
		if !parseCronElement(register, index, element) {
			return false
		}
	}
	return true
}

func parseCronElement(register map[int]bool, index int, element string) bool {
	step := 1
	if parts := strings.Split(element, "/"); len(parts) > 1 {
		if len(parts) != 2 {
			return false
		}
		n := phpInt(parts[1])
		if n < 1 || n > int64(cronBounds[index][1]) {
			return false
		}
		element, step = parts[0], int(n)
	}
	if allDigits(element) { // a single value cannot have a step
		v, ok := cronValue(element, index)
		if !ok || step != 1 {
			return false
		}
		register[v] = true
		return true
	}
	var low, high int
	if element == "*" {
		low, high = cronBounds[index][0], cronBounds[index][1]
	} else {
		parts := strings.Split(element, "-")
		if len(parts) != 2 {
			return false
		}
		var ok1, ok2 bool
		low, ok1 = cronValue(parts[0], index)
		high, ok2 = cronValue(parts[1], index)
		if !ok1 || !ok2 || low > high {
			return false
		}
	}
	boundary := cronBounds[index][1] + 1
	if index == 4 {
		boundary = 7 // 7 is Sunday, like 0
	}
	for i := 0; i <= high-low; i += step {
		register[(low+i)%boundary] = true
	}
	return true
}

// cronValue copies validateValue(): only digits, inside the bounds of the field.
func cronValue(s string, index int) (int, bool) {
	if !allDigits(s) {
		return 0, false
	}
	v, err := strconv.Atoi(s)
	return v, err == nil && v >= cronBounds[index][0] && v <= cronBounds[index][1]
}

// cronDateCanMatch copies validateDate(): a day of the months, on one of the weekdays, in this
// year or the next 26.
func cronDateCanMatch(registers [5]map[int]bool) bool {
	year := time.Now().Year()
	for y := range 27 {
		for month := range registers[3] {
			for day := range registers[2] {
				d := time.Date(year+y, time.Month(month), day, 0, 0, 0, 0, time.UTC)
				if d.Day() == day && registers[4][int(d.Weekday())] {
					return true
				}
			}
		}
	}
	return false
}

// allDigits is PHP's ctype_digit: not empty, only 0-9.
func allDigits(s string) bool {
	return s != "" && strings.Trim(s, "0123456789") == ""
}

// phpInt is PHP's (int) cast of a string: the number at its start (after whitespace), else 0.
func phpInt(s string) int64 {
	head := phpNumberHead.FindString(strings.TrimLeft(s, " \t\n\r\v\f"))
	if head == "" {
		return 0
	}
	f, _ := strconv.ParseFloat(head, 64) // the syntax is right; only the range can fail (Inf)
	switch {
	case math.IsInf(f, 0):
		return 0 // PHP 8 casts INF to 0
	case f >= math.MaxInt64:
		return math.MaxInt64
	case f <= math.MinInt64:
		return math.MinInt64
	}
	return int64(f)
}

// asciiLower is PHP 8's strtolower: only A-Z change.
func asciiLower(s string) string {
	return strings.Map(func(r rune) rune {
		if r >= 'A' && r <= 'Z' {
			return r + ('a' - 'A')
		}
		return r
	}, s)
}
