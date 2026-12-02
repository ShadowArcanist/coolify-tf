package common

import (
	"bytes"
	"encoding/json"
	"math/big"
	"regexp"
	"strconv"
	"strings"
	"testing"
	"unicode"
	"unicode/utf8"

	"github.com/hashicorp/terraform-plugin-framework/path"
	"github.com/hashicorp/terraform-plugin-framework/resource"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema"
	"github.com/hashicorp/terraform-plugin-framework/schema/validator"
	"github.com/hashicorp/terraform-plugin-framework/tfsdk"
	"github.com/hashicorp/terraform-plugin-framework/types"
	"github.com/hashicorp/terraform-plugin-go/tfprotov6"
	"github.com/hashicorp/terraform-plugin-go/tftypes"
)

// Fuzz tests of the validators that copy Coolify's rules. Each property compares a validator with a
// model of what Coolify does to the text (written from the PHP source, not from the validator): a
// value that the provider accepts must be one that Coolify takes and stores as it is.

// textSeeds are the known edge cases of Coolify's text handling.
var textSeeds = []string{
	"", "a", "ab", "abc", " abc", "abc ", "a b", "a\tb", "a\nb", "\U000000a0abc", "abc\U00003000", "\U00003164abc", "\U0000034fabc",
	"abc\U0000200b", "\U0000feffabc", "a\U00000085b", "\U00000085ab", "a\U0000180eb", "abc\x00", "a\x00b", "ab\vc", "\vabc",
	"Ünïcode 日本", "🚀 rocket", "e\U00000301", "1\U00000301", "<b>x</b>", "a<b", "a>b", "a < b", "50% off", "x;y", "$HOME", "${x}",
	"Prod", "\U00002161", strings.Repeat("é", 255), strings.Repeat("é", 256), strings.Repeat("a", 2),
}

func addSeeds(f *testing.F) {
	for _, s := range textSeeds {
		f.Add(s)
	}
}

func accepts(validators []validator.String, value string) bool {
	for _, v := range validators {
		if !validString(v, value) {
			return false
		}
	}
	return true
}

// laravelTrimSet is what Str::trim removes at the ends (Str::INVISIBLE_CHARACTERS, trim()'s
// defaults and PCRE's \s with PCRE2_UCP: \p{Z}, \h and \v), as a function of its own.
func laravelTrimSet(r rune) bool {
	switch r {
	case 0, '\t', '\n', '\v', '\f', '\r', 0x85, 0xAD, 0x34F, 0x61C, 0x115F, 0x1160, 0x17B4, 0x17B5, 0x180E, 0x2800, 0x3164, 0xFEFF,
		0xFFA0, 0x1D159, 0xE0020:
		return true
	}
	return unicode.Is(unicode.Z, r) || (r >= 0x200B && r <= 0x200F) || (r >= 0x2060 && r <= 0x2065) || (r >= 0x206A && r <= 0x206F) ||
		(r >= 0x1D173 && r <= 0x1D17A)
}

// coolifyTrim is TrimStrings (Str::trim) as a model.
func coolifyTrim(s string) string {
	return strings.TrimFunc(s, laravelTrimSet)
}

// pcreSpace is PCRE's \s with PCRE2_UCP: \p{Z}, \h and \v (U+180E is left out: newer PCRE2
// versions do not match it, so the provider refuses it).
func pcreSpace(r rune) bool {
	return unicode.Is(unicode.Z, r) || strings.ContainsRune("\t\n\v\f\r\U00000085", r)
}

// coolifyStoresText says whether Coolify takes the text for a field with the character rule
// (letters, marks, numbers, \s and the extra characters), min and max characters, and stores it
// unchanged (after the trim, which may make it null, and strip_tags, which removes NUL and tags).
func coolifyStoresText(s, extra string, minimum, maximum int) bool {
	t := coolifyTrim(s)
	if t != s || t == "" {
		return false
	}
	if n := utf8.RuneCountInString(t); n < minimum || n > maximum {
		return false
	}
	for _, r := range t {
		if !unicode.In(r, unicode.L, unicode.M, unicode.N) && !pcreSpace(r) && !strings.ContainsRune(extra, r) {
			return false
		}
	}
	return true
}

// FuzzTrimmed: Trimmed accepts exactly the values that Laravel's Str::trim leaves as they are, and
// trimsTo is that trim (idempotent).
func FuzzTrimmed(f *testing.F) {
	addSeeds(f)
	f.Fuzz(func(t *testing.T, s string) {
		if !utf8.ValidString(s) { // Terraform strings are UTF-8
			return
		}
		trimmed := trimsTo(s)
		if trimsTo(trimmed) != trimmed || !validString(Trimmed(), trimmed) {
			t.Fatalf("trimsTo(%q) = %q is not trimmed", s, trimmed)
		}
		if got, want := validString(Trimmed(), s), coolifyTrim(s) == s; got != want {
			t.Fatalf("Trimmed on %q = %t, but Str::trim gives %q", s, got, coolifyTrim(s))
		}
	})
}

// FuzzNameRules: NameRules accepts a name exactly when Coolify's nameRules() take it and the model
// stores it unchanged.
func FuzzNameRules(f *testing.F) {
	addSeeds(f)
	f.Fuzz(func(t *testing.T, s string) {
		if !utf8.ValidString(s) {
			return
		}
		if got, want := accepts(NameRules(), s), coolifyStoresText(s, "-_.@/&()#,:+", 3, 255); got != want {
			t.Fatalf("NameRules on %q = %t, Coolify stores it unchanged = %t", s, got, want)
		}
	})
}

// FuzzDescriptionRules: like FuzzNameRules for descriptionRules(); "" becomes null.
func FuzzDescriptionRules(f *testing.F) {
	addSeeds(f)
	f.Fuzz(func(t *testing.T, s string) {
		if !utf8.ValidString(s) {
			return
		}
		if got, want := accepts(DescriptionRules(), s), coolifyStoresText(s, "-_.,!?()'\"+=*@/&", 1, 255); got != want {
			t.Fatalf("DescriptionRules on %q = %t, Coolify stores it unchanged = %t", s, got, want)
		}
	})
}

// phpStripTags removes what strip_tags removes from a text without "<" followed by a letter, "!",
// "?" or "/" (a tag): NUL characters; a "<" that starts a tag removes the rest of the text.
var phpTag = regexp.MustCompile(`<[A-Za-z!?/][^>]*(>|$)`)

// FuzzTagName: a tag name that TagName accepts is stored unchanged:
// strtolower(trim(strip_tags(name))) after TrimStrings, 2 to 255 characters.
func FuzzTagName(f *testing.F) {
	addSeeds(f)
	f.Fuzz(func(t *testing.T, s string) {
		if !utf8.ValidString(s) || !accepts(TagName(), s) {
			return
		}
		stored := coolifyTrim(s)
		stored = strings.ReplaceAll(phpTag.ReplaceAllString(stored, ""), "\x00", "")
		stored = asciiLower(strings.Trim(stored, " \t\n\r\x00\x0B"))
		if n := utf8.RuneCountInString(stored); stored != s || n < 2 || n > 255 {
			t.Fatalf("TagName accepts %q, which Coolify stores as %q", s, stored)
		}
	})
}

// FuzzFrequency: ValidFrequency never panics, and cron names are case-insensitive (the named
// frequencies are not).
func FuzzFrequency(f *testing.F) {
	for _, s := range []string{"daily", "@hourly", "every_minute", "* * * * *", "0 3 * * *", "*/5 * * * *", "0 0 31 2 *", "0 0 30 2 *",
		"0 0 * JAN MON", "0 0 * jan-mar *", "1-5/2 * * * *", "0 0 29 2 *", "60 * * * *", "* * * * 7", "0", "", " * * * * * ", "*/0 * * * *",
		"*/1e1 * * * *", "1,2,3 4 5 6 0", "0 0 1 1 sun,mon"} {
		f.Add(s)
	}
	f.Fuzz(func(t *testing.T, s string) {
		valid := ValidFrequency(s)
		upper := strings.Map(func(r rune) rune {
			if r >= 'a' && r <= 'z' {
				return r - ('a' - 'A')
			}
			return r
		}, s)
		lower := asciiLower(s)
		named := func(v string) bool { return strings.Contains(" "+strings.Join(namedFrequencies, " ")+" ", " "+v+" ") }
		if !named(s) && !named(upper) && !named(lower) && ValidFrequency(upper) != valid {
			t.Fatalf("ValidFrequency(%q) = %t, but ValidFrequency(%q) = %t", s, valid, upper, !valid)
		}
	})
}

// FuzzMoveFrom: any source state moves without a panic; a uuid moves as it is, and an id moves
// exactly when it is an integer that fits an Int64.
func FuzzMoveFrom(f *testing.F) {
	for _, s := range []string{`{"uuid":"abc","id":5}`, `{"uuid":"abc","id":"5"}`, `{"uuid":"abc","id":5.0}`, `{"uuid":"abc","id":5.5}`,
		`{"uuid":"abc","id":1e300}`, `{"uuid":"abc","id":9007199254740993}`, `{"uuid":"abc","id":-9223372036854775808}`,
		`{"uuid":"abc","id":9223372036854775808}`, `{"uuid":"abc","id":-9223372036854776000}`, `{"uuid":"abc","id":9007199254740993.0}`,
		`{"uuid":"abc","id":50e-1}`, `{"uuid":"abc","id":-0}`, `{"uuid":"abc","id":0e99999999999999999999}`, `{"uuid":"abc","id":1e-99999999999999999999}`, `{"uuid":"","id":1}`, `{"uuid":7}`, `{"id":1}`, `{}`, `null`, `[]`, `"x"`, `{"uuid":"a","id":true}`,
		`{"uuid":"a","name":"n","id":"x"}`, `not json`} {
		f.Add([]byte(s))
	}
	s := schema.Schema{Attributes: map[string]schema.Attribute{
		"uuid": schema.StringAttribute{Computed: true}, "id": schema.Int64Attribute{Computed: true}, "name": schema.StringAttribute{Computed: true},
	}}
	mover := MoveFrom(MoveSource{Provider: CoolifyTerraformProvider, Type: "coolify_x", Copy: map[string]string{"uuid": "uuid"},
		Optional: map[string]string{"id": "id", "name": "name"}})[0]
	f.Fuzz(func(t *testing.T, state []byte) {
		resp := resource.MoveStateResponse{TargetState: tfsdk.State{Schema: s, Raw: tftypes.NewValue(s.Type().TerraformType(t.Context()), nil)}}
		mover.StateMover(t.Context(), resource.MoveStateRequest{SourceProviderAddress: CoolifyTerraformProvider, SourceTypeName: "coolify_x",
			SourceRawState: &tfprotov6.RawState{JSON: state}}, &resp)
		var raw map[string]any
		decoder := json.NewDecoder(bytes.NewReader(state))
		decoder.UseNumber()
		if decoder.Decode(&raw) != nil || resp.Diagnostics.HasError() {
			return
		}
		var uuid types.String
		var id types.Int64
		resp.TargetState.GetAttribute(t.Context(), path.Root("uuid"), &uuid)
		resp.TargetState.GetAttribute(t.Context(), path.Root("id"), &id)
		if want, ok := movedText(raw["uuid"]); !ok || uuid.ValueString() != want {
			t.Fatalf("uuid %v moved as %s", raw["uuid"], uuid)
		}
		var want *int64
		if text, ok := movedText(raw["id"]); ok {
			if n, err := strconv.ParseInt(text, 10, 64); err == nil {
				want = &n
			}
		}
		if (want == nil) != id.IsNull() || (want != nil && id.ValueInt64() != *want) {
			t.Fatalf("id %v moved as %s", raw["id"], id)
		}
	})
}

// movedText is the text of a source value that may move: a string that is not empty, or a JSON
// number that is an integer of the int64 range (5, 5.0, 1e3), checked exactly with big.Rat.
func movedText(v any) (string, bool) {
	switch v := v.(type) {
	case string:
		return v, v != ""
	case json.Number:
		text := strings.ToLower(v.String())
		// big.Rat builds 10^exponent: past this bound a number that is not zero is a fraction or
		// too large.
		if mantissa, e, ok := strings.Cut(text, "e"); ok {
			if n, err := strconv.Atoi(e); err != nil || n > len(text)+100 || n < -len(text)-100 {
				if strings.Trim(mantissa, "-0.") == "" {
					return "0", true
				}
				return "", false
			}
		}
		r, ok := new(big.Rat).SetString(text)
		if !ok || !r.IsInt() || !r.Num().IsInt64() {
			return "", false
		}
		return r.Num().String(), true
	}
	return "", false
}
