package common

import "testing"

// TestValidURL: the results of Laravel's pattern in PHP 8.4 (preg_match with the pattern of
// Str::isUrl at v12.74.0) for each value.
func TestValidURL(t *testing.T) {
	for value, want := range map[string]bool{
		"https://example.com":               true,
		"http://apps.example.com:8080":      true,
		"example.com":                       false,
		"https://":                          false,
		"https://a":                         true,
		"https://a.b":                       true,
		"https://-a.com":                    true,
		"https://a_b.com":                   true,
		"https://xn--bcher-kva.ch":          true,
		"https://bücher.ch":                 true,
		"https://192.168.1.1":               true,
		"https://999.1.1.1":                 true,
		"https://[2001:db8::1]":             true,
		"https://[2001:db8::1]:8080/x":      true,
		"https://[2001:db8::g]":             false,
		"https://user:pass@example.com":     true,
		"https://example.com/path?q=1#frag": true,
		"https://example.com/ path":         false,
		"ftp://example.com":                 true,
		"javascript:alert(1)":               false,
		"https://example.com.":              true,
		"HTTPS://EXAMPLE.COM":               true,
		"https://exa mple.com":              false,
		"mailto://x":                        true,
		"https://example.com:99999":         true,
		"https://a..b":                      false,
		"https://.example.com":              false,
		"https://example.com/%zz":           false,
		"https://example.com/%20":           true,
		"https://١٢٣.com":                   true,
		"https://١.٢.٣.٤":                   true,
		"https://example.com?a=[1]":         true,
		"https://example.com#a#b":           false,
		"https://*.example.com":             false,
		"https://ex$ample.com":              true,
		"https://exa😀mple.com":              true,
		"https://example.com/":              true,
		"https://example.com:":              false,
		"https://exámple.com":              true,
		"hxxp://example.com":                true,
		"s3://bucket.x":                     true,
		"https://a.b-c":                     false,
		"https://a.b1":                      true,
		"https://a.123":                     true,
		"https://a.xn--p1ai":                true,
		"https://example.com\\":             false,
		"http://localhost":                  true,
		"http://localhost:3000":             true,
	} {
		if got := ValidURL(value); got != want {
			t.Errorf("ValidURL(%q) = %t, PHP: %t", value, got, want)
		}
	}
}

// TestValidTimezone: PHP's list has the canonical names and UTC, not the old aliases.
func TestValidTimezone(t *testing.T) {
	for value, want := range map[string]bool{
		"UTC": true, "Europe/Berlin": true, "America/New_York": true, "Europe/Kyiv": true, "Asia/Kolkata": true,
		"US/Eastern": false, "Europe/Kiev": false, "GMT": false, "Etc/UTC": false, "europe/berlin": false, "": false, "# PHP": false,
	} {
		if got := ValidTimezone(value); got != want {
			t.Errorf("ValidTimezone(%q) = %t, want %t", value, got, want)
		}
	}
	if len(timezones) != 419 {
		t.Errorf("%d timezones, want the 419 of PHP 8.4.28", len(timezones))
	}
}
