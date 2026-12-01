package common

import "testing"

// TestValidFrequency follows validate_cron_expression() and poliander/cron 3.4.0.
func TestValidFrequency(t *testing.T) {
	for value, want := range map[string]bool{
		"* * * * *": true, "0 3 * * *": true, "*/5 * * * *": true, "0,30 * * * *": true, "0 9-17/2 * * 1-5": true,
		"0 0 1 1 *": true, "0 0 * * 7": true, "0 0 * * SUN": true, "0 0 1 jan *": true, "0 0 29 2 *": true,
		"*/59 */23 */31 */12 */7": true, "0  3 * * *": true, "*/5x * * * *": true, // (int)"5x" is 5 in PHP
		"daily": true, "every_minute": true, "hourly": true, "weekly": true, "monthly": true, "yearly": true,
		"@hourly": true, "@daily": true, "@weekly": true, "@monthly": true, "@yearly": true,

		"": false, "0": false, "every_day": false, "DAILY": false, "@reboot": false, "@annually": false, "@midnight": false,
		"* * * *": false, "* * * * * *": false, "60 * * * *": false, "* 24 * * *": false, "* * 0 * *": false,
		"* * * 13 *": false, "* * * * 8": false, "5/2 * * * *": false, "*/0 * * * *": false, "*/60 * * * *": false,
		"10-5 * * * *": false, "0 0 31 2 *": false, "0 0 30 2 *": false, "0 0 * * MON-FRI": false, "0 0 * JAN,FEB *": false,
		"1,,2 * * * *": false, "a * * * *": false, "+5 * * * *": false, "1.0 * * * *": false, "1-2-3 * * * *": false,
		"*/1/2 * * * *": false,
	} {
		if got := ValidFrequency(value); got != want {
			t.Errorf("ValidFrequency(%q) = %v, want %v", value, got, want)
		}
	}
}

func TestFrequencyValidator(t *testing.T) {
	if !validString(Frequency(), "0 3 * * *") || validString(Frequency(), "every_day") {
		t.Error("Frequency() must accept 0 3 * * * and refuse every_day")
	}
}
