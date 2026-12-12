package service

import "testing"

// TestPublishedAssetNameReadsTheVersionedListing pins the naming the release
// workflow produces: the tag is part of the file name, so a hard-coded name
// never matches and every install fails with "has no checksum for <asset>".
func TestPublishedAssetNameReadsTheVersionedListing(t *testing.T) {
	listing := []byte("61b2789d1a8f6aa0b4d8d9bb6948e5e202e279c9f187e6b47fde58b45b213209  new-api-arm64-v1.0.0-rc.53-bree.22\n" +
		"58b10dff109f002075ac17cd060f11de06ef32dfb1b15659c6867d8e5d2d4c3d  new-api-v1.0.0-rc.53-bree.22\n")
	amd, ok := publishedAssetName(listing, "amd64")
	if !ok || amd != "new-api-v1.0.0-rc.53-bree.22" {
		t.Fatalf("amd64 = %q ok=%v", amd, ok)
	}
	arm, ok := publishedAssetName(listing, "arm64")
	if !ok || arm != "new-api-arm64-v1.0.0-rc.53-bree.22" {
		t.Fatalf("arm64 = %q ok=%v", arm, ok)
	}
	if _, ok := publishedAssetName([]byte(""), "amd64"); ok {
		t.Fatal("empty listing must not resolve")
	}
	if _, ok := publishedAssetName([]byte("deadbeef  checksums-linux.txt"), "amd64"); ok {
		t.Fatal("checksum files must not be treated as builds")
	}
}

// TestReleaseAssetMatchesHandlesEveryPublishedShape covers the four file names
// the workflow emits.
func TestReleaseAssetMatchesHandlesEveryPublishedShape(t *testing.T) {
	cases := []struct {
		name string
		arch string
		want bool
	}{
		{"new-api-v1.0.0-rc.53-bree.22", "amd64", true},
		{"new-api-v1.0.0-rc.53-bree.22", "arm64", false},
		{"new-api-arm64-v1.0.0-rc.53-bree.22", "arm64", true},
		{"new-api-arm64-v1.0.0-rc.53-bree.22", "amd64", false},
		{"new-api-macos-v1.0.0-rc.53-bree.22", "arm64", false},
		{"new-api-v1.0.0-rc.53-bree.22.exe", "amd64", false},
		{"checksums-linux.txt", "amd64", false},
	}
	for _, tc := range cases {
		if got := releaseAssetMatches(tc.name, tc.arch); got != tc.want {
			t.Fatalf("releaseAssetMatches(%q, %q) = %v, want %v", tc.name, tc.arch, got, tc.want)
		}
	}
}
