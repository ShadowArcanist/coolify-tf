package provider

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
	v := characters(3, 4)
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
	} {
		ok := true
		for _, v := range coolifyName() {
			ok = ok && validString(v, value)
		}
		if ok != want {
			t.Errorf("coolifyName on %q = %v, want %v", value, ok, want)
		}
	}
}
