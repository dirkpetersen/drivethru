package drive

import "testing"

func TestMacFUSEVersions(t *testing.T) {
	for v, old := range map[string]bool{"": false, "4.10.2": true, "5.4.0": true, "5.5": false, "5.5.0": false, "5.10.0": false, "6.0": false} {
		if got := MacFUSEOld(v); got != old {
			t.Errorf("%q old: %v", v, got)
		}
	}
	for _, c := range []struct {
		macOS, macFUSE string
		want           bool
	}{{"15.3.2", "5.5.0", false}, {"15.4", "5.0.0", true}, {"26.7.3", "5.5.0", true}, {"26.0", "4.10.2", false}, {"14.7", "5.5.0", false}, {"26.0", "", false}} {
		if got := hasFSKit(c.macOS, c.macFUSE); got != c.want {
			t.Errorf("macOS %s, macFUSE %q: %v", c.macOS, c.macFUSE, got)
		}
	}
}
