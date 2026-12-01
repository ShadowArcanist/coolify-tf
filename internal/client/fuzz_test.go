package client

import (
	"strings"
	"testing"
)

// FuzzVersionOlder: VersionOlder is a strict weak order on the versions it can read (irreflexive,
// asymmetric, transitive, and versions that neither precedes are the same version for all others),
// it ignores a leading "v" and spaces around the version, and a version it cannot read is never
// older or newer.
func FuzzVersionOlder(f *testing.F) {
	for _, s := range [][3]string{
		{"4.7.10", "4.7.9", "4.8.0-rc.1"}, {"v4.5.1", "4.5.0", "4.5.1-beta.1"}, {"4.7.0-rc.1", "4.7.0-beta.3", "4.7.0"},
		{"4.10.0", "4.9.99", "5.0.0"}, {" 4.7.10\n", "4.7.10", "4.7"}, {"4.7.x", "", "-1.0.0"}, {"4.7.10-", "4.7.10", "04.07.010"},
		{"99999999999999999999.0.0", "4.0.0", "+4.0.0"},
	} {
		f.Add(s[0], s[1], s[2])
	}
	f.Fuzz(func(t *testing.T, a, b, c string) {
		if VersionOlder(a, a) {
			t.Fatalf("VersionOlder(%q, %q) is true", a, a)
		}
		if VersionOlder(a, b) && VersionOlder(b, a) {
			t.Fatalf("%q and %q are both older than the other", a, b)
		}
		if VersionOlder(a, b) && VersionOlder(b, c) && !VersionOlder(a, c) {
			t.Fatalf("%q < %q < %q, but not %q < %q", a, b, c, a, c)
		}
		// Neither older: the same place in the order, so c compares the same with both.
		_, _, okA := splitVersion(a)
		_, _, okB := splitVersion(b)
		if okA && okB && !VersionOlder(a, b) && !VersionOlder(b, a) &&
			(VersionOlder(a, c) != VersionOlder(b, c) || VersionOlder(c, a) != VersionOlder(c, b)) {
			t.Fatalf("%q and %q are the same version, but compare differently with %q", a, b, c)
		}
		if okA && VersionOlder(" v"+strings.TrimSpace(a)+"\t", b) != VersionOlder(a, b) && !strings.HasPrefix(strings.TrimSpace(a), "v") {
			t.Fatalf("a leading v or spaces change VersionOlder(%q, %q)", a, b)
		}
		if !okA && (VersionOlder(a, b) || VersionOlder(b, a)) {
			t.Fatalf("%q cannot be read, but compares with %q", a, b)
		}
	})
}
