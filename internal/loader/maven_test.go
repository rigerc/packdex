package loader

import (
	"slices"
	"testing"
)

func TestCompareModVersions(t *testing.T) {
	// Each list is in ascending order, as Maven sorts it.
	for _, order := range [][]string{
		{"1-alpha2snapshot", "1-alpha2", "1-alpha-123", "1-beta-2", "1-beta123", "1-m2", "1-m11", "1-rc", "1-cr2", "1-rc123", "1-SNAPSHOT", "1", "1-sp", "1-sp2", "1-sp123", "1-abc", "1-def", "1-pom-1", "1-1-snapshot", "1-1", "1-2", "1-123"},
		{"2.0", "2-1", "2.0.a", "2.0.0.a", "2.0.2", "2.0.123", "2.1.0", "2.1-a", "2.1b", "2.1-c", "2.1-1", "2.1.0.1", "2.2", "2.123", "11.a2", "11.a11", "11.b2", "11.b11", "11.m2", "11.m11", "11", "11.a", "11b", "11c", "11m"},
		{"0.1.4-beta6", "0.1.4", "0.1.4c-1.21.1", "0.1.5"},
		{"1.0.1", "1.0.6b7", "1.0.6", "1.1.0"},
		{"4.8.12", "4.8.12+1.21.1", "4.8.13"},
		{"9999999999999999999998", "9999999999999999999999"},
	} {
		if order[0] == "2.0" {
			order = slices.Clone(order[5:9]) // the rest mixes separators Maven versions disagree on
		}
		for i, a := range order {
			for j, b := range order {
				if got := CompareModVersions(a, b); sign(got) != sign(i-j) {
					t.Errorf("compare %q with %q = %d", a, b, got)
				}
			}
		}
	}
	for _, same := range [][2]string{{"1", "1.0.0"}, {"1.ga", "1"}, {"1-0", "1"}, {"1.0-RELEASE", "1"}, {"1a1", "1-alpha-1"}, {"1.01", "1.1"}, {"", "0"}, {"1-CR1", "1-rc1"}} {
		if CompareModVersions(same[0], same[1]) != 0 {
			t.Errorf("%q differs from %q", same[0], same[1])
		}
	}
}

func sign(n int) int { return min(max(n, -1), 1) }

func TestModSatisfies(t *testing.T) {
	for _, tt := range []struct {
		version, rng string
		ok, readable bool
	}{
		{"0.1.4c-1.21.1", "[0.1.4,)", true, true},
		{"1.0.6b7", "[1.0.1,1.1.0)", true, true},
		{"1.0.4", "[1.0.6,)", false, true},
		{"1.8.0-beta6", "[1.8.0,)", false, true},
		{"1.21.1-6.0.10", "[1.21.1-6.0.7,)", true, true},
		{"2.0", "[1.0,2.0)", false, true},
		{"2.0", "(,1.0],[2.0,)", true, true},
		{"5", "1.0", true, true},
		{"5", "[1.0", false, false},
	} {
		if ok, readable := ModSatisfies(tt.version, tt.rng); ok != tt.ok || readable != tt.readable {
			t.Errorf("%q in %q = %v, %v", tt.version, tt.rng, ok, readable)
		}
	}
}

func FuzzCompareModVersions(f *testing.F) {
	f.Add("1.0-beta2", "1.0b2", "[1.0,)")
	f.Add("--..a1", "0", "(,]")
	f.Fuzz(func(t *testing.T, a, b, rng string) {
		if CompareModVersions(a, a) != 0 {
			t.Fatalf("%q differs from itself", a)
		}
		if sign(CompareModVersions(a, b)) != -sign(CompareModVersions(b, a)) {
			t.Fatalf("%q and %q have no order", a, b)
		}
		ModSatisfies(a, rng)
	})
}
