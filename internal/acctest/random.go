package acctest

import (
	"fmt"
	"maps"
	"math/rand/v2"
	"os"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"testing"
	"time"
	"unicode"
	"unicode/utf8"

	"github.com/coollabsio/terraform-provider-coolify/internal/emulator"
	"github.com/coollabsio/terraform-provider-coolify/internal/provider"
	"github.com/hashicorp/terraform-plugin-framework/path"
	"github.com/hashicorp/terraform-plugin-framework/resource"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema"
	"github.com/hashicorp/terraform-plugin-framework/schema/validator"
	"github.com/hashicorp/terraform-plugin-framework/types"
	tfresource "github.com/hashicorp/terraform-plugin-testing/helper/resource"
	"github.com/hashicorp/terraform-plugin-testing/knownvalue"
	"github.com/hashicorp/terraform-plugin-testing/statecheck"
	"github.com/hashicorp/terraform-plugin-testing/tfjsonpath"
)

// Random input tests: strange and random text goes through the provider into Coolify (or the
// emulator) and must come back as it went in. A text that the provider's validators refuse must
// fail at plan time, never at apply.

const (
	// EnvTestSeed repeats a random test run: each random test logs the seed it used.
	EnvTestSeed = "COOLIFY_TEST_SEED"
	// EnvTestRandom sets how many random texts each random test tries per attribute (default 20
	// against the emulator, 3 against a real Coolify), besides StrangeTexts (all of them when it is
	// set; else 8 against a real Coolify).
	EnvTestRandom = "COOLIFY_TEST_RANDOM"
	// EnvTestRandomQuick=1 gives the emulator the size of a real Coolify run (a sample of 8
	// StrangeTexts and 3 random texts), for the CI jobs that test other Terraform versions: the
	// random tests check the provider, not the Terraform version, so one job runs them in full.
	EnvTestRandomQuick = "COOLIFY_TEST_RANDOM_QUICK"
)

// quickRandom reports whether the random tests use the small size: against a real Coolify, or
// with EnvTestRandomQuick, unless EnvTestRandom asks for a size.
func quickRandom() bool {
	if os.Getenv(EnvTestRandom) != "" {
		return false
	}
	return os.Getenv(provider.EnvDevkitRun) != emulator.DevkitRun || os.Getenv(EnvTestRandomQuick) == "1"
}

// Rand returns the random source of one test. The seed comes from COOLIFY_TEST_SEED or the clock;
// the test logs it (go test shows it when the test fails), so a failed run can be repeated.
func Rand(t *testing.T) *rand.Rand {
	t.Helper()
	seed := uint64(time.Now().UnixNano())
	if s := os.Getenv(EnvTestSeed); s != "" {
		n, err := strconv.ParseUint(s, 10, 64)
		if err != nil {
			t.Fatalf("%s=%q is not a number", EnvTestSeed, s)
		}
		seed = n
	}
	t.Logf("%s=%d", EnvTestSeed, seed)
	t.Cleanup(func() {
		if t.Failed() {
			t.Logf("repeat this run with %s=%d", EnvTestSeed, seed)
		}
	})
	return rand.New(rand.NewPCG(seed, seed^0x636f6f6c696679))
}

// RandomCount is the number of random texts per attribute: COOLIFY_TEST_RANDOM, or 20 against the
// emulator and 3 against a real Coolify (each text is an apply).
func RandomCount(t *testing.T) int {
	t.Helper()
	if s := os.Getenv(EnvTestRandom); s != "" {
		n, err := strconv.Atoi(s)
		if err != nil || n < 0 {
			t.Fatalf("%s=%q is not a number", EnvTestRandom, s)
		}
		return n
	}
	if quickRandom() {
		return 3
	}
	return 20
}

// StrangeTexts break careless code: quotes, template syntax, line breaks, whitespace that Coolify
// trims, scripts of all directions, emoji. Every random test tries them all. All are in Unicode
// normal form C, as Terraform keeps every string (cty normalizes them).
var StrangeTexts = []string{
	"two words", "tab\there", "line\nbreak", "carriage\r\nreturn", "trailing newline\n", " lead and trail ",
	"ünï 日本 🚀", "Ελληνικά кириллица", "עברית العربية", "\u202eright to left", "1\u0301 combining mark",
	"no\u00a0break space", "\u00a0edge", "edge\u3000", "zero\u200bwidth", "\u3164filler", "\ufeffbom",
	"emoji 👩\u200d💻 👍🏽 🇩🇪 1\ufe0f\u20e3",
	"quote\"'`", "back\\slash \\n \\u0041 \\", "$HOME $(id) `id`", "${var.x} ${", "%{ if true }%{ endif } %{",
	"$${x} %%{x}", "$$$ %%% $ % {}", "<b>bold</b>", "a&b=c&amp;d", "50% off", "semi; rm -rf x",
	"../../etc/passwd", "{\"json\":[1,null]}", "' OR 1=1 --", "{{team.KEY}}",
	"null", "true", "-1", "0", "-", ".", "..", "~", "ab", "abc", "ABC", "staging \u2161",
}

// TextKind is the alphabet of a random text.
type TextKind int

const (
	// AnyText has every kind of character: all scripts, emoji, controls, line breaks, invisible
	// characters, quotes and template syntax.
	AnyText TextKind = iota
	// NameText has mostly what ValidationPatterns::NAME_PATTERN allows (letters and numbers of all
	// scripts, combining marks, Unicode spaces, - _ . @ / & ( ) # , : +); a quarter of the texts get
	// one other character.
	NameText
	// DescriptionText is NameText with DESCRIPTION_PATTERN's characters (- _ . , ! ? ( ) ' " + = * @ / &).
	DescriptionText
)

type runeSpan struct{ lo, hi rune }

// The characters of random texts. Every text is in Unicode normal form C (a combining mark only
// follows a digit or an ideograph, nothing has a canonical decomposition of one character).
var (
	textLetters = []runeSpan{{'a', 'z'}, {'a', 'z'}, {'A', 'Z'}, {0xC0, 0xD6}, {0xD8, 0xF6}, {0xF8, 0x17F},
		{0x391, 0x3A1}, {0x3A3, 0x3A9}, {0x3B1, 0x3C9}, {0x410, 0x44F}, {0x5D0, 0x5EA}, {0x627, 0x63A},
		{0x641, 0x64A}, {0x3041, 0x3096}, {0x4E00, 0x9FFF}, {0xAC00, 0xD7A3}}
	textDigits     = []runeSpan{{'0', '9'}, {'0', '9'}, {0x660, 0x669}, {0xFF10, 0xFF19}}
	textBases      = []runeSpan{{'0', '9'}, {0x4E00, 0x9FFF}} // characters that no combining mark composes with
	textMarks      = []rune{0x300, 0x301, 0x302, 0x308, 0x327, 0x5B0, 0x20E3}
	textSpaces     = []rune{' ', ' ', ' ', 0xA0, 0x1680, 0x2002, 0x2005, 0x200A, 0x202F, 0x205F, 0x3000}
	textBreaks     = []rune{'\n', '\n', '\t', '\r', '\v', '\f', 0x85, 0x2028, 0x2029}
	textInvisible  = []rune{0x00AD, 0x034F, 0x061C, 0x115F, 0x200B, 0x200C, 0x200D, 0x200E, 0x200F, 0x202E, 0x2060, 0x2066, 0x2069, 0x3164, 0xFEFF, 0xE0020}
	textControls   = []runeSpan{{0x01, 0x08}, {0x0E, 0x1F}, {0x7F, 0x84}, {0x86, 0x9F}}
	textEmoji      = []runeSpan{{0x1F600, 0x1F64F}, {0x1F680, 0x1F6C5}, {0x2600, 0x26FF}}
	textSequences  = []string{"👩\u200d💻", "👍🏽", "🇩🇪", "❤\ufe0f", "1\ufe0f\u20e3"}
	textSyntax     = []string{"${", "%{", "$${", "%%{", "${var.x}", "%{ if true }", "}", "{", "$", "%", "\\", "\"", "'", "`", "<", ">", "<b>", "</b>", "&amp;", ";", "|", "*", "?", "~", "^", "[", "]", "\\n", "\\u0041", "%s", "%00", "../", "$(id)", "{{team.X}}", "=", "!"}
	nameExtras     = []rune("-_.@/&()#,:+")
	describeExtras = []rune("-_.,!?()'\"+=*@/&")
)

func pickSpan(r *rand.Rand, spans []runeSpan) rune {
	s := spans[r.IntN(len(spans))]
	return s.lo + rune(r.IntN(int(s.hi-s.lo+1)))
}

func pick[T any](r *rand.Rand, items []T) T { return items[r.IntN(len(items))] }

// anyPiece is a piece of AnyText: one or a few characters.
func anyPiece(r *rand.Rand) string {
	switch r.IntN(14) {
	case 0, 1, 2:
		return string(pickSpan(r, textLetters))
	case 3:
		return string(pickSpan(r, textDigits))
	case 4:
		return string(pickSpan(r, textBases)) + string(pick(r, textMarks))
	case 5:
		return string(pick(r, textSpaces))
	case 6:
		return string(pick(r, textBreaks))
	case 7:
		return string(pick(r, textInvisible))
	case 8:
		return string(pickSpan(r, textControls))
	case 9:
		return string(pickSpan(r, textEmoji))
	case 10:
		return pick(r, textSequences)
	default:
		return pick(r, textSyntax)
	}
}

// namePiece is a piece of NameText or DescriptionText.
func namePiece(r *rand.Rand, extras []rune) string {
	switch r.IntN(10) {
	case 0, 1, 2, 3, 4:
		return string(pickSpan(r, textLetters))
	case 5:
		return string(pickSpan(r, textDigits))
	case 6:
		return string(pickSpan(r, textBases)) + string(pick(r, textMarks))
	case 7:
		return string(pick(r, textSpaces))
	default:
		return string(pick(r, extras))
	}
}

// RandomText returns a random text of the kind with up to maxRunes characters: usually short, an
// eighth exactly maxRunes long and an eighth one character longer (the edges of a length limit),
// and a sixth with whitespace or an invisible character at an edge, which Coolify trims.
func RandomText(r *rand.Rand, kind TextKind, maxRunes int) string {
	length := 1 + r.IntN(min(maxRunes, 24))
	switch r.IntN(8) {
	case 0:
		length = maxRunes
	case 1:
		length = maxRunes + 1
	}
	var text []rune
	for len(text) < length {
		var piece string
		switch kind {
		case NameText:
			piece = namePiece(r, nameExtras)
		case DescriptionText:
			piece = namePiece(r, describeExtras)
		default:
			piece = anyPiece(r)
		}
		text = append(text, []rune(piece)...)
	}
	if kind != AnyText && r.IntN(4) == 0 {
		text = insertPiece(r, text, anyPiece(r))
	}
	text = text[:length]
	switch r.IntN(12) {
	case 0:
		text = append([]rune{edgeRune(r)}, text...)
	case 1:
		text = append(text, edgeRune(r))
	}
	return string(text)
}

// insertPiece puts piece into text at a random place that is not before a combining mark (which
// would then combine with the piece).
func insertPiece(r *rand.Rand, text []rune, piece string) []rune {
	at := r.IntN(len(text) + 1)
	for at < len(text) && unicode.Is(unicode.M, text[at]) {
		at++
	}
	return append(text[:at], append([]rune(piece), text[at:]...)...)
}

func edgeRune(r *rand.Rand) rune {
	switch r.IntN(3) {
	case 0:
		return pick(r, textSpaces)
	case 1:
		return pick(r, textBreaks)
	default:
		return pick(r, textInvisible)
	}
}

// strangeSample is the number of StrangeTexts that a random test tries against a real Coolify
// (each is an apply of seconds); the seed picks them, so many runs try them all.
const strangeSample = 8

// RandomTexts returns the texts that a random test tries for an attribute: StrangeTexts (against a
// real Coolify without COOLIFY_TEST_RANDOM a random sample of 8), a text of maxRunes and one of
// maxRunes+1 characters (multi-byte, so a limit in bytes shows), and RandomCount random texts of
// the kind.
func RandomTexts(t *testing.T, r *rand.Rand, kind TextKind, maxRunes int) []string {
	t.Helper()
	texts := append([]string{}, StrangeTexts...)
	if quickRandom() {
		r.Shuffle(len(texts), func(i, j int) { texts[i], texts[j] = texts[j], texts[i] })
		texts = texts[:strangeSample]
	}
	texts = append(texts, strings.Repeat("é", maxRunes), strings.Repeat("日", maxRunes+1))
	for range RandomCount(t) {
		texts = append(texts, RandomText(r, kind, maxRunes))
	}
	return texts
}

// HCLString quotes s as an HCL string literal that Terraform reads back as s: quotes,
// backslashes and line breaks are escaped, template sequences doubled ($${ and %%{), and
// characters that are not printable written as \u or \U escapes. Invalid UTF-8 becomes U+FFFD.
// fmt's %q is not HCL: it leaves ${ and %{ as they are and writes \x and \a escapes.
func HCLString(s string) string {
	var b strings.Builder
	b.WriteByte('"')
	for i := 0; i < len(s); {
		c, size := utf8.DecodeRuneInString(s[i:])
		i += size
		switch {
		case c == '"':
			b.WriteString(`\"`)
		case c == '\\':
			b.WriteString(`\\`)
		case c == '\n':
			b.WriteString(`\n`)
		case c == '\r':
			b.WriteString(`\r`)
		case c == '\t':
			b.WriteString(`\t`)
		case (c == '$' || c == '%') && strings.HasPrefix(s[i:], "{"):
			b.WriteRune(c)
			b.WriteRune(c)
		case !unicode.IsPrint(c) || c == utf8.RuneError:
			if c > 0xFFFF {
				fmt.Fprintf(&b, `\U%08X`, c)
			} else {
				fmt.Fprintf(&b, `\u%04X`, c)
			}
		default:
			b.WriteRune(c)
		}
	}
	b.WriteByte('"')
	return b.String()
}

// RefusedAtPlan matches the error of a plan-time validator.
var RefusedAtPlan = regexp.MustCompile(`Invalid Attribute Value`)

// StringValidators returns the validators of the string attribute name of r.
func StringValidators(t *testing.T, r resource.Resource, name string) []validator.String {
	t.Helper()
	a, ok := ResourceSchema(t, r).Attributes[name].(schema.StringAttribute)
	if !ok {
		t.Fatalf("%T has no string attribute %s", r, name)
	}
	return a.Validators
}

// Accepts tells whether every validator accepts the value.
func Accepts(t *testing.T, validators []validator.String, value string) bool {
	t.Helper()
	for _, v := range validators {
		resp := &validator.StringResponse{}
		v.ValidateString(t.Context(), validator.StringRequest{Path: path.Root("x"), PathExpression: path.MatchRoot("x"),
			ConfigValue: types.StringValue(value)}, resp)
		if resp.Diagnostics.HasError() {
			return false
		}
	}
	return true
}

// RandomField is a string attribute that a random test fills with text.
type RandomField struct {
	Name       string             // the attribute
	Validators []validator.String // the attribute's validators; they decide which texts must round-trip
	Texts      []string           // the texts to try (RandomTexts)
	Initial    string             // the value before the first accepted text; "" leaves the attribute out
}

// refusedSteps is the number of refused texts per attribute that a random test sends through
// Terraform; the validators refuse the others in the same way.
const refusedSteps = 4

// RandomSteps returns the steps of a random round trip of the fields of the resource at addr. Each
// apply step sets every field to its next text that the validators accept (a field with no more
// keeps its last one); after the apply the plan must be empty, the state must have each value, and
// check (if not nil) compares the values with the API. Then up to four refused texts of each field
// (picked at random) must fail at plan time. config builds the configuration from the value of every
// field ("" leaves the attribute out; quote a value with HCLString).
func RandomSteps(t *testing.T, r *rand.Rand, addr string, fields []RandomField, config func(values map[string]string) string,
	check func(values map[string]string) tfresource.TestCheckFunc) []tfresource.TestStep {
	t.Helper()
	values := map[string]string{}
	accepted := map[string][]string{}
	var refused []map[string]string
	rounds := 1
	for _, f := range fields {
		values[f.Name] = f.Initial
		var no []string
		for _, text := range f.Texts {
			if Accepts(t, f.Validators, text) {
				accepted[f.Name] = append(accepted[f.Name], text)
			} else {
				no = append(no, text)
			}
		}
		rounds = max(rounds, len(accepted[f.Name]))
		r.Shuffle(len(no), func(i, j int) { no[i], no[j] = no[j], no[i] })
		for _, text := range no[:min(len(no), refusedSteps)] {
			refused = append(refused, map[string]string{f.Name: text})
		}
	}
	var steps []tfresource.TestStep
	for round := range rounds {
		for _, f := range fields {
			if round < len(accepted[f.Name]) {
				values[f.Name] = accepted[f.Name][round]
			}
		}
		step := tfresource.TestStep{Config: config(maps.Clone(values))}
		for _, f := range fields {
			if v := values[f.Name]; v != "" {
				step.ConfigStateChecks = append(step.ConfigStateChecks,
					statecheck.ExpectKnownValue(addr, tfjsonpath.New(f.Name), knownvalue.StringExact(v)))
			}
		}
		if check != nil {
			step.Check = check(maps.Clone(values))
		}
		t.Logf("step %d: apply %s", len(steps)+1, quoteValues(values))
		steps = append(steps, step)
		if round > 0 {
			continue
		}
		// The refused texts change the first values: an update that must fail at plan time.
		for _, change := range refused {
			next := maps.Clone(values)
			for name, text := range change {
				next[name] = text
			}
			t.Logf("step %d: refused at plan %s", len(steps)+1, quoteValues(change))
			steps = append(steps, tfresource.TestStep{Config: config(next), PlanOnly: true, ExpectError: RefusedAtPlan})
		}
	}
	return steps
}

func quoteValues(values map[string]string) string {
	var parts []string
	for _, k := range slices.Sorted(maps.Keys(values)) {
		parts = append(parts, fmt.Sprintf("%s=%q", k, values[k]))
	}
	return strings.Join(parts, " ")
}

// CheckValues compares what the API returns (nil: null or left out) with the configured values of
// a random step.
func CheckValues(values map[string]string, api map[string]*string) error {
	for _, name := range slices.Sorted(maps.Keys(api)) {
		got := ""
		if api[name] != nil {
			got = *api[name]
		}
		if want := values[name]; got != want {
			return fmt.Errorf("API %s = %q, configured %q", name, got, want)
		}
	}
	return nil
}

// Prefixed puts tfacc- before every text (names of real objects start with it, so leftovers are
// easy to find).
func Prefixed(texts []string) []string {
	for i, text := range texts {
		texts[i] = "tfacc-" + text
	}
	return texts
}

// Attribute is the configuration line `name = "value"` (HCLString), or nothing for "".
func Attribute(name, value string) string {
	if value == "" {
		return ""
	}
	return "  " + name + " = " + HCLString(value) + "\n"
}
