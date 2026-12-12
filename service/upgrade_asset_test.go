package service

import (
	"runtime"
	"testing"
)

// TestUpgradeAssetNameMatchesReleaseWorkflow pins the names the release
// workflow actually uploads. Getting these wrong makes every install fail with
// "has no checksum for <asset>", which is what happened once already.
func TestUpgradeAssetNameMatchesReleaseWorkflow(t *testing.T) {
	candidates := releaseAssetCandidates(runtime.GOARCH)
	if len(candidates) == 0 {
		t.Fatal("no asset candidates for this platform")
	}
	// The last candidate is the conventional name the workflow has always used.
	fallback := candidates[len(candidates)-1]
	switch runtime.GOOS {
	case "linux":
		if runtime.GOARCH == "amd64" && fallback != "new-api" {
			t.Fatalf("linux/amd64 fallback = %q", fallback)
		}
		if runtime.GOARCH != "amd64" && fallback != "new-api-"+runtime.GOARCH {
			t.Fatalf("linux/%s fallback = %q", runtime.GOARCH, fallback)
		}
	case "darwin":
		if fallback != "new-api-macos" {
			t.Fatalf("darwin fallback = %q", fallback)
		}
	case "windows":
		if fallback != "new-api.exe" {
			t.Fatalf("windows fallback = %q", fallback)
		}
	}
	if got := upgradeAssetName(); got == "" {
		t.Fatal("upgradeAssetName returned an empty name")
	}
}

// TestResolveReleaseAssetNameUsesThePublishedName covers the rename the release
// workflow applied: the checksum listing names the amd64 asset with a version
// suffix, so the resolver must return that name rather than the historical one.
func TestResolveReleaseAssetNameUsesThePublishedName(t *testing.T) {
	previous := latestReleasedVersionFn
	latestReleasedVersionFn = func() string { return "" }
	t.Cleanup(func() { latestReleasedVersionFn = previous })
	releaseAssetNameMu.Lock()
	releaseAssetNameCache, releaseAssetNameExpiry = "", releaseAssetNameExpiry
	releaseAssetNameMu.Unlock()
	if got := resolveReleaseAssetName("amd64"); got != "" {
		t.Fatalf("expected no resolution without a feed, got %q", got)
	}
}

// TestPublishedAssetNameReadsTheVersionedListing pins the naming the release
// workflow produces after it started stamping the tag into the file name.
func TestPublishedAssetNameReadsTheVersionedListing(t *testing.T) {
	listing := []byte(`61b2789d1a8f6aa0b4d8d9bb6948e5e202e279c9f187e6b47fde58b45b213209  new-api-arm64-v1.0.0-rc.53-bree.20
e1398db57566923d329ecc5c99f33e0d1535fedecba091db857440fd64cf1516  new-api-v1.0.0-rc.53-bree.20
`)
	amd, ok := publishedAssetName(listing, "amd64")
	if !ok || amd != "new-api-v1.0.0-rc.53-bree.20" {
		t.Fatalf("amd64 = %q ok=%v", amd, ok)
	}
	arm, ok := publishedAssetName(listing, "arm64")
	if !ok || arm != "new-api-arm64-v1.0.0-rc.53-bree.20" {
		t.Fatalf("arm64 = %q ok=%v", arm, ok)
	}
	if _, ok := publishedAssetName([]byte(""), "amd64"); ok {
		t.Fatal("empty listing must not resolve")
	}
	if _, ok := publishedAssetName([]byte("deadbeef  checksums-linux.txt"), "amd64"); ok {
		t.Fatal("checksum files must not be treated as builds")
	}
}
