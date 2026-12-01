package common

import (
	"context"
	"testing"

	"github.com/hashicorp/terraform-plugin-framework/path"
	"github.com/hashicorp/terraform-plugin-framework/schema/validator"
	"github.com/hashicorp/terraform-plugin-framework/types"
)

func validString(v validator.String, value string) bool {
	resp := &validator.StringResponse{}
	v.ValidateString(context.Background(), validator.StringRequest{Path: path.Root("x"), ConfigValue: types.StringValue(value)}, resp)
	return !resp.Diagnostics.HasError()
}

// TestValidators_charactersCountCharacters: Laravel's min and max count characters, not bytes.
func TestValidators_charactersCountCharacters(t *testing.T) {
	v := Characters(3, 4)
	for value, want := range map[string]bool{"äöü": true, "abcd": true, "ab": false, "abcde": false, "日本語の名": false, "a\nb": true} {
		if got := validString(v, value); got != want {
			t.Errorf("characters(3, 4) on %q = %v, want %v", value, got, want)
		}
	}
}

// TestValidators_coolifyName follows ValidationPatterns::NAME_PATTERN.
func TestValidators_coolifyName(t *testing.T) {
	for value, want := range map[string]bool{
		"my-app_1.0 (prod) #2, a@b/c&d:e+f": true, "Ünïcode": true, "a;b c": false, "<script>": false, "50%": false,
		"next\U00000085line": true, // PCRE's \s with /u matches U+0085
	} {
		ok := true
		for _, v := range NameRules() {
			ok = ok && validString(v, value)
		}
		if ok != want {
			t.Errorf("coolifyName on %q = %v, want %v", value, ok, want)
		}
	}
}

// TestValidators_tagName: Coolify stores strtolower(trim(strip_tags(name))), and strip_tags also
// removes NUL characters.
func TestValidators_tagName(t *testing.T) {
	for value, want := range map[string]bool{
		"prod": true, "ünï 日本": true, "Ärger": true, "a>b": true, "Prod": false, "a<b": false, "a\x00b": false, "a": false,
	} {
		ok := true
		for _, v := range TagName() {
			ok = ok && validString(v, value)
		}
		if ok != want {
			t.Errorf("TagName on %q = %v, want %v", value, ok, want)
		}
	}
}

// TestValidators_trimmed follows Laravel's Str::trim, which TrimStrings runs on every request:
// besides ASCII whitespace it removes Unicode spaces, \v, NUL and invisible characters, some of
// which NAME_PATTERN allows (U+00A0 is \s, U+3164 HANGUL FILLER is a letter, U+034F a mark).
func TestValidators_trimmed(t *testing.T) {
	for value, want := range map[string]bool{
		"": true, "a": true, "a b": true, "a\u00a0b": true, "a\u200bb": true, "日本": true, "🚀": true, "line\nbreak": true,
		" a": false, "a\t": false, "\na": false, "\va": false, "a\v": false, "\u00a0a": false, "a\u00a0": false,
		"\u3000a": false, "\u3164a": false, "a\u3164": false, "\u034fa": false, "\u200ba": false, "a\ufeff": false,
		"a\x00": false, "\u0085a": false, "\u2028a": false, "a\U000E0020": false, " ": false,
	} {
		if got := validString(Trimmed(), value); got != want {
			t.Errorf("Trimmed on %q = %v, want %v", value, got, want)
		}
		if got := trimsTo(value) == value; got != want {
			t.Errorf("trimsTo(%q) = %q", value, trimsTo(value))
		}
	}
}

// TestValidators_notZero: only the string "0" is refused (PHP's `! $value` is true for it);
// "00", "0.0", " 0" and "10" are not empty in PHP.
func TestValidators_notZero(t *testing.T) {
	for value, want := range map[string]bool{"0": false, "00": true, "0.0": true, "10": true, "a": true, "root": true} {
		if got := validString(NotZero(), value); got != want {
			t.Errorf("NotZero(%q) = %v, want %v", value, got, want)
		}
	}
}
