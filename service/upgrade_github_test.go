package service

import (
	"os"
	"strings"
	"testing"
)

// TestUpgradeReleaseBaseHonoursOverride proves the asset URL can be pointed at a
// mirror without touching the signing repository name.
func TestUpgradeReleaseBaseHonoursOverride(t *testing.T) {
	t.Setenv(UpgradeReleaseBaseEnv, "http://127.0.0.1:8099/releases")
	got := upgradeReleaseBase("v1.0.0")
	if got != "http://127.0.0.1:8099/releases/" {
		t.Fatalf("override ignored: %q", got)
	}
	if _, err := os.Stat("/nonexistent"); err == nil {
		t.Fatal("unreachable")
	}
}

// TestUpgradeReleaseBaseDefaultsToTheFork keeps the production default honest:
// an install must fetch from the repository whose checksums file we trust.
func TestUpgradeReleaseBaseDefaultsToTheFork(t *testing.T) {
	os.Unsetenv(UpgradeReleaseBaseEnv)
	got := upgradeReleaseBase("v1.0.0-rc.52-bree.2")
	want := "https://github.com/" + UpgradeSigningRepo + "/releases/download/v1.0.0-rc.52-bree.2/"
	if got != want || !strings.HasPrefix(got, "https://github.com/") {
		t.Fatalf("default base = %q, want %q", got, want)
	}
}
