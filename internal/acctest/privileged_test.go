package acctest

import "testing"

// TestPrivileged: with COOLIFY_TEST_PRIVILEGED=skip a privileged test skips and another runs; with
// "only" the other skips and the privileged one runs; unset, both run.
func TestPrivileged(t *testing.T) {
	t.Setenv("TF_ACC", "1")
	run := func(mode string, mark bool) (skipped bool) {
		t.Setenv(EnvTestPrivileged, mode)
		t.Run(mode, func(t *testing.T) {
			defer func() { skipped = t.Skipped() }()
			privileged.Delete(topLevel(t))
			if mark {
				Privileged(t)
			}
			skipUnprivileged(t)
		})
		return skipped
	}
	for _, c := range []struct {
		mode       string
		mark, skip bool
	}{
		{"skip", true, true}, {"skip", false, false},
		{"only", true, false}, {"only", false, true},
		{"", true, false}, {"", false, false},
	} {
		if got := run(c.mode, c.mark); got != c.skip {
			t.Errorf("mode %q, privileged %v: skipped = %v, want %v", c.mode, c.mark, got, c.skip)
		}
	}
}
