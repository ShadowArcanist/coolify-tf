package env_test

import (
	"fmt"
	"math/rand/v2"
	"strconv"
	"strings"
	"testing"

	"github.com/coollabsio/terraform-provider-coolify/internal/acctest"
	"github.com/coollabsio/terraform-provider-coolify/internal/emulator"
	"github.com/coollabsio/terraform-provider-coolify/internal/env"
	tfacctest "github.com/hashicorp/terraform-plugin-testing/helper/acctest"
	tfresource "github.com/hashicorp/terraform-plugin-testing/helper/resource"
	"github.com/hashicorp/terraform-plugin-testing/terraform"
)

// The random test sends strange and random keys, values and comments of an application variable
// (acctest.RandomTexts), with is_multiline for values with a line break and is_literal for every
// second value. What the validators accept must come back as configured (a new key replaces the
// variable); what they refuse must fail at plan time. Coolify returns values only to tokens with
// read:sensitive, so the emulator test checks the stored value: Coolify v4.7 keeps it as it is,
// except that a value of one line loses the line breaks at its ends (withoutEdgeLineBreaks).

func TestAccApplicationEnv_random(t *testing.T) {
	tfresource.Test(t, testEnvRandom(t, applicationEnvType, nil))
}

func TestApplicationEnv_random(t *testing.T) {
	emu := acctest.NewDestinationTestEmulator(t)
	tfresource.UnitTest(t, testEnvRandom(t, applicationEnvType, emu))
}

// randomKeys are keys at the edges of Coolify's rule (^[A-Za-z_][A-Za-z0-9_.]*$, up to 255) and
// random keys, a quarter of them with one strange character.
func randomKeys(t *testing.T, r *rand.Rand) []string {
	keys := []string{"_", "a", "A.b_9", "lower_case", strings.Repeat("K", 255), strings.Repeat("K", 256),
		"1BAD", "BAD KEY", "BAD-KEY", " LEAD", "TRAIL\t", "ÜML", "KEY\n", "KEY${X}"}
	const first, rest = "ABCDEFGHIJKLMNOPQRSTUVWXYZabcdefghijklmnopqrstuvwxyz_", "ABCDEFGHIJKLMNOPQRSTUVWXYZabcdefghijklmnopqrstuvwxyz_0123456789."
	for range acctest.RandomCount(t) {
		key := []byte{first[r.IntN(len(first))]}
		for range r.IntN(30) {
			key = append(key, rest[r.IntN(len(rest))])
		}
		text := string(key)
		if r.IntN(4) == 0 {
			at := r.IntN(len(text) + 1)
			text = text[:at] + acctest.RandomText(r, acctest.AnyText, 1) + text[at:]
		}
		keys = append(keys, text)
	}
	return keys
}

// storedValue is what Coolify v4.7 stores of a value (EnvironmentVariable::withoutEdgeLineBreaks).
func storedValue(value string) string {
	if trimmed := strings.Trim(value, "\r\n"); !strings.Contains(trimmed, "\n") {
		return trimmed
	}
	return value
}

func testEnvRandom(t *testing.T, e envType, emu *emulator.Emulator) tfresource.TestCase {
	r := acctest.Rand(t)
	res := env.NewResource(e.kind.Name)()
	values := append(acctest.RandomTexts(t, r, acctest.AnyText, 1000),
		strings.Repeat("x", 20000), strings.Repeat("line\n", 200), " \t ", "=", "\n", "\r\n\r\n", "-----BEGIN KEY-----\nAAAA\n-----END KEY-----\n")
	fields := []acctest.RandomField{
		{Name: "key", Validators: acctest.StringValidators(t, res, "key"), Initial: envKey(),
			Texts: randomKeys(t, r)},
		{Name: "value", Texts: values}, // no rules: Coolify takes any value
		{Name: "comment", Validators: acctest.StringValidators(t, res, "comment"), Texts: acctest.RandomTexts(t, r, acctest.AnyText, 256)},
	}
	prefix := tfacctest.RandomWithPrefix("tfacc")
	config := func(v map[string]string) string {
		var parents strings.Builder
		for name, expr := range e.parents {
			fmt.Fprintf(&parents, "  %s = %s\n", name, expr)
		}
		return e.parent(prefix) + "resource \"coolify_" + e.kind.Name + "\" \"test\" {\n" + parents.String() +
			acctest.Attribute("key", v["key"]) + acctest.Attribute("value", v["value"]) + acctest.Attribute("comment", v["comment"]) +
			fmt.Sprintf("  is_multiline = %t\n  is_literal = %t\n}\n", strings.Contains(v["value"], "\n"), len(v["value"])%2 == 0)
	}
	check := func(v map[string]string) tfresource.TestCheckFunc {
		return func(s *terraform.State) error {
			path := e.itemPath(s)
			attrs := s.RootModule().Resources[e.addr()].Primary.Attributes
			envs, err := acctest.Client(t).ListEnvs(t.Context(), path[:strings.LastIndex(path, "/")])
			if err != nil {
				return err
			}
			for _, item := range envs {
				if item.UUID != attrs["uuid"] {
					continue
				}
				if item.IsMultiline != strings.Contains(v["value"], "\n") || item.IsLiteral != (len(v["value"])%2 == 0) {
					return fmt.Errorf("API is_multiline = %t, is_literal = %t for the value %q", item.IsMultiline, item.IsLiteral, v["value"])
				}
				if err := acctest.CheckValues(v, map[string]*string{"key": &item.Key, "comment": item.Comment}); err != nil {
					return err
				}
				if emu == nil {
					return nil
				}
				if stored, _ := emu.EnvValue(item.UUID); stored == nil || *stored != storedValue(v["value"]) {
					got := "nothing"
					if stored != nil {
						got = strconv.Quote(*stored)
					}
					return fmt.Errorf("Coolify stored the value %q as %s", v["value"], got)
				}
				return nil
			}
			return fmt.Errorf("variable %s is not in the list of %s", attrs["uuid"], path)
		}
	}
	return e.testCase(t, acctest.RandomSteps(t, r, e.addr(), fields, config, check)...)
}
