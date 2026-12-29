package license

import (
	"testing"

	"github.com/rigerc/packdex/internal/model"
)

func TestDecideRows(t *testing.T) {
	yes, no := true, false
	const arr = "LicenseRef-All-Rights-Reserved"
	tests := []struct {
		name string
		in   Input
		want Decision
	}{
		{name: "redistribute false beats all", in: Input{Redistribute: &no, Distribution: &yes, Source: model.Modrinth, License: "MIT"}, want: Stop},
		{name: "redistribute true beats flag and ARR", in: Input{Redistribute: &yes, Distribution: &no, Source: model.CurseForge, License: arr}, want: Bundle},
		{name: "distribution false beats local", in: Input{Redistribute: nil, Distribution: &no, Source: model.Local, License: "MIT"}, want: Stop},
		{name: "local beats ARR", in: Input{Redistribute: nil, Distribution: nil, Source: model.Local, License: arr}, want: BundleWarn},
		{name: "ARR", in: Input{Redistribute: nil, Distribution: &yes, Source: model.CurseForge, License: arr}, want: Stop},
		{name: "allowed", in: Input{Redistribute: nil, Distribution: nil, Source: model.GitHub, License: "MIT"}, want: Bundle},
		{name: "custom", in: Input{Redistribute: nil, Distribution: nil, Source: model.Modrinth, License: "LicenseRef-Custom"}, want: BundleWarn},
		{name: "none", in: Input{Redistribute: nil, Distribution: &yes, Source: model.URL, License: ""}, want: BundleWarn},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got, reason := Decide(tt.in)
			if got != tt.want || reason == "" {
				t.Fatalf("Decide = %s %q, want %s", got, reason, tt.want)
			}
		})
	}
}

func TestDecideLicenses(t *testing.T) {
	tests := map[Decision][]string{
		Bundle: {
			"MIT", "mit", "Apache-2.0", "MPL-2.0", "GPL-3.0-only", "gpl-3.0-or-later", "LGPL-2.1+", "GPL-3.0", "Zlib",
			"CC0-1.0", "CC0", "CC-BY-4.0", "cc-by-sa-4.0", "CC-BY-SA-3.0-DE", "CC-BY", "CC-BY-SA",
			"GPL-2.0-only WITH Classpath-exception-2.0",
			"MIT OR LicenseRef-All-Rights-Reserved", "MIT OR Apache-2.0", "MIT AND CC-BY-4.0", "(MIT OR Apache-2.0)",
		},
		Stop: {
			"LicenseRef-All-Rights-Reserved", "licenseref-all-rights-reserved", "ARR", "All Rights Reserved", "All-Rights-Reserved",
			"MIT AND ARR", "ARR OR LicenseRef-All-Rights-Reserved", "(MIT OR ARR) AND Zlib",
		},
		BundleWarn: {
			"CC-BY-NC-4.0", "CC-BY-ND-4.0", "CC-BY-NC-SA-3.0", "CC-BY-NC", "LicenseRef-Custom", "Unknown-1.0",
			"MIT AND CC-BY-NC-4.0", "CC-BY-NC-4.0 OR ARR", "MIT OR Apache-2.0 AND Zlib", "(MIT OR Zlib) AND Apache-2.0", "   ",
		},
	}
	for want, licenses := range tests {
		for _, id := range licenses {
			got, _ := Decide(Input{Redistribute: nil, Distribution: nil, Source: model.Modrinth, License: id})
			if got != want {
				t.Errorf("%q: %s, want %s", id, got, want)
			}
		}
	}
}
