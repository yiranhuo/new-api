package controller

import (
	"testing"
)

func validUpgradeVersionForTest(version string) bool { return validUpgradeVersion(version) }

func TestValidUpgradeVersion(t *testing.T) {
	cases := map[string]bool{
		"v1.0.0-rc.52-bree.1": true,
		"v1.0.0":              true,
		"1.2":                 true,
		"v0.1.0":              true,
		"":                    false,
		"latest":              false,
		"v1":                  false,
		"v1.0.0/../evil":      false,
		"v1.0.0?x=1":          false,
		"v1234567.1":          false,
	}
	for input, want := range cases {
		if got := validUpgradeVersion(input); got != want {
			t.Fatalf("validUpgradeVersion(%q) = %v, want %v", input, got, want)
		}
	}
}
