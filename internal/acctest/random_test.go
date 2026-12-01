package acctest

import (
	"errors"
	"math/rand/v2"
	"strconv"
	"strings"
	"testing"
	"unicode/utf8"
)

// decodeHCL reads a quoted HCL string literal as Terraform does (hclsyntax spec, "Template
// Literals" and the escapes of quoted templates). It fails on what Terraform would not read as a
// plain string: a raw line break or quote, a template sequence (${ or %{), an unknown escape.
func decodeHCL(quoted string) (string, error) {
	if len(quoted) < 2 || quoted[0] != '"' || quoted[len(quoted)-1] != '"' {
		return "", errors.New("not quoted")
	}
	s := quoted[1 : len(quoted)-1]
	var b strings.Builder
	for i := 0; i < len(s); {
		c := s[i]
		switch {
		case c == '\n' || c == '\r':
			return "", errors.New("raw line break")
		case c == '"':
			return "", errors.New("raw quote")
		case c == '\\':
			if i+1 >= len(s) {
				return "", errors.New("backslash at the end")
			}
			simple := map[byte]string{'n': "\n", 'r': "\r", 't': "\t", '"': `"`, '\\': `\`}
			if out, ok := simple[s[i+1]]; ok {
				b.WriteString(out)
				i += 2
				continue
			}
			digits := map[byte]int{'u': 4, 'U': 8}[s[i+1]]
			if digits == 0 || i+2+digits > len(s) {
				return "", errors.New("unknown escape")
			}
			n, err := strconv.ParseUint(s[i+2:i+2+digits], 16, 32)
			if err != nil {
				return "", err
			}
			b.WriteRune(rune(n))
			i += 2 + digits
		case (c == '$' || c == '%') && i+1 < len(s) && s[i+1] == '{':
			return "", errors.New("template sequence")
		case (c == '$' || c == '%') && i+2 < len(s) && s[i+1] == c && s[i+2] == '{':
			b.WriteByte(c)
			b.WriteByte('{')
			i += 3
		default:
			b.WriteByte(c)
			i++
		}
	}
	return b.String(), nil
}

func TestHCLString(t *testing.T) {
	for in, want := range map[string]string{
		"":              `""`,
		"plain":         `"plain"`,
		`a"b\c`:         `"a\"b\\c"`,
		"line\nbreak\t": `"line\nbreak\t"`,
		"${var.x}":      `"$${var.x}"`,
		"%{ if x }":     `"%%{ if x }"`,
		"$${x}":         `"$$${x}"`,
		"$ % $$ %%":     `"$ % $$ %%"`,
		"\x00\x7f":      `"\u0000\u007F"`,
		"\U00002028":    `"\u2028"`,
		"\U000E0020":    `"\U000E0020"`,
		"日本 🚀":          `"日本 🚀"`,
		"\xff":          `"\uFFFD"`,
	} {
		if got := HCLString(in); got != want {
			t.Errorf("HCLString(%q) = %s, want %s", in, got, want)
		}
	}
}

// FuzzHCLString: Terraform reads every quoted string back as the text.
func FuzzHCLString(f *testing.F) {
	for _, s := range append(StrangeTexts, "", "${", "%{", "$${", "$$${", "%%{", "%%%{", "$", "%", "\\", "\\u0041", "\x00", "\U00002028", "\xff") {
		f.Add(s)
	}
	f.Fuzz(func(t *testing.T, s string) {
		quoted := HCLString(s)
		got, err := decodeHCL(quoted)
		if err != nil {
			t.Fatalf("HCLString(%q) = %s: %v", s, quoted, err)
		}
		if utf8.ValidString(s) && got != s {
			t.Fatalf("HCLString(%q) = %s reads as %q", s, quoted, got)
		}
		if !utf8.ValidString(got) {
			t.Fatalf("HCLString(%q) = %s reads as invalid UTF-8 %q", s, quoted, got)
		}
	})
}

// TestRandomText: random texts are valid UTF-8, at most one character over the limit plus an edge
// character, and repeat with the same seed.
func TestRandomText(t *testing.T) {
	for _, kind := range []TextKind{AnyText, NameText, DescriptionText} {
		a, b := rand.New(rand.NewPCG(1, 2)), rand.New(rand.NewPCG(1, 2))
		for range 500 {
			text := RandomText(a, kind, 40)
			if !utf8.ValidString(text) || text == "" || utf8.RuneCountInString(text) > 42 || strings.ContainsRune(text, 0) {
				t.Fatalf("RandomText(%d) = %q", kind, text)
			}
			if again := RandomText(b, kind, 40); again != text {
				t.Fatalf("RandomText(%d) with the same seed = %q, then %q", kind, text, again)
			}
		}
	}
}
