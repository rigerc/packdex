package loader

import "testing"

func TestCompareSemver(t *testing.T) {
	ordered := []string{"0.9", "1.0-", "1.0-1", "1.0-2", "1.0-10", "1.0-alpha", "1.0-alpha.1", "1.0-beta", "1.0", "1.0.1", "1.2", "1.10", "2"}
	for i, a := range ordered {
		for j, b := range ordered {
			if got := compareSemver(a, b); sign(got) != sign(i-j) {
				t.Errorf("compare(%q, %q) = %d", a, b, got)
			}
		}
	}
	for _, same := range [][2]string{{"1.0", "1"}, {"1.0+a", "1.0.0+b"}, {"weird version", "weird version"}} {
		if compareSemver(same[0], same[1]) != 0 {
			t.Errorf("%q and %q differ", same[0], same[1])
		}
	}
}

func TestSemverSatisfies(t *testing.T) {
	for _, tt := range []struct {
		version, rng string
		ok, readable bool
	}{
		{"1.21.1", "*", true, true},
		{"1.21.1", "", true, true},
		{"1.21.1", ">=1.21- <1.21.2-", true, true}, // Fabric API
		{"1.21", ">=1.21- <1.21.2-", true, true},
		{"1.21.2", ">=1.21- <1.21.2-", false, true},
		{"1.21.2-rc.1", ">=1.21- <1.21.2-", false, true},
		{"1.21.1", "1.21 || 1.21.1", true, true}, // Sodium
		{"1.21.4", "1.21 || 1.21.1", false, true},
		{"1.21.1", "1.21", false, true},
		{"1.21.0", "=1.21", true, true},
		{"1.21.1", "1.21.x", true, true},
		{"1.21.1", "1.x", true, true},
		{"1.22", "1.21.x", false, true},
		{"1.2.3.9", "1.2.3.*", true, true},
		{"1.2.4", "1.2.3.x", false, true},
		{"1.21.4", "~1.21.1", true, true},
		{"1.21", "~1.21.1", false, true},
		{"1.22", "~1.21.1", false, true},
		{"1.22", "^1.21.1", true, true},
		{"2.0", "^1.21.1", false, true},
		{"0.20.1", ">=0.16.0", true, true},
		{"0.8.15+mc1.21.1", ">0.8.14  <=0.8.15", true, true},
		{"0.8.15+mc1.21.1", ">0.8.15", false, true},
		{"release-7", "release-7", true, true},
		{"release-7", ">=release-7", true, true},
		{"release-8", ">=1.0", false, true},
		{"1.0", ">release-7", false, false},
		{"1.0", ">=1.x", false, false},
	} {
		if ok, readable := semverSatisfies(tt.version, tt.rng); ok != tt.ok || readable != tt.readable {
			t.Errorf("%q in %q = %v, %v", tt.version, tt.rng, ok, readable)
		}
	}
	if got := AnyOf([]string{"1.21", "1.21.1"}); got != "1.21 || 1.21.1" {
		t.Errorf("AnyOf = %q", got)
	}
	if got := AnyOf([]string{"1.21", " * "}); got != "" {
		t.Errorf("AnyOf with * = %q", got)
	}
}

func FuzzSemver(f *testing.F) {
	f.Add("1.2.3-rc.1+b", "1.2", ">=1.2- <2 || ~1.2.x")
	f.Fuzz(func(t *testing.T, a, b, rng string) {
		if compareSemver(a, a) != 0 || sign(compareSemver(a, b)) != -sign(compareSemver(b, a)) {
			t.Errorf("no order for %q and %q", a, b)
		}
		semverSatisfies(a, rng)
	})
}
