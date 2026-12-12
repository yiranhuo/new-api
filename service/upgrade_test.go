package service

import (
	"os"
	"path/filepath"
	"testing"
)

func TestParseChecksums(t *testing.T) {
	listing := []byte("aaaabbbbccccddddeeeeffffgggghhhhiiiijjjjkkkkllllmmmnnnnooo  new-api\n" +
		"1111222233334444555566667777888899990000aaaabbbbccccddddeeeeffff *checksums-linux.txt\n")
	// The first line has a 63-char digest and must not match.
	if _, ok := parseChecksums(listing, "new-api"); ok {
		t.Fatalf("short digest must not match")
	}
	got, ok := parseChecksums(listing, "checksums-linux.txt")
	if !ok || got != "1111222233334444555566667777888899990000aaaabbbbccccddddeeeeffff" {
		t.Fatalf("star-prefixed entry not parsed: %q ok=%v", got, ok)
	}
	if _, ok := parseChecksums(listing, "missing"); ok {
		t.Fatalf("unknown asset must not match")
	}
}

func TestUpgradeAssetName(t *testing.T) {
	if name := upgradeAssetName(); name == "" {
		t.Fatalf("asset name must not be empty")
	}
	if name := upgradeChecksumAssetName(); name == "" {
		t.Fatalf("checksum asset name must not be empty")
	}
}

func TestJournalRoundTrip(t *testing.T) {
	dir := t.TempDir()
	binary := filepath.Join(dir, "new-api")
	if err := os.WriteFile(binary, []byte("old"), 0o755); err != nil {
		t.Fatal(err)
	}
	journal := &UpgradeJournal{
		Binary:          binary,
		Previous:        binary + UpgradePreviousSuffix,
		CandidateSHA256: "abc",
		TargetVersion:   "v1.0.0-rc.52-bree.9",
		PreviousVersion: "v1.0.0-rc.52-bree.8",
	}
	if err := writeUpgradeJournal(binary, journal); err != nil {
		t.Fatal(err)
	}
	loaded, err := ReadUpgradeJournal(binary)
	if err != nil {
		t.Fatal(err)
	}
	if loaded == nil || loaded.TargetVersion != journal.TargetVersion {
		t.Fatalf("journal did not round-trip: %#v", loaded)
	}
	// A second commit must not lose CompletedAt when the marker is written.
	loaded.CompletedAt = "2026-01-01T00:00:00Z"
	if err := writeUpgradeJournal(binary, loaded); err != nil {
		t.Fatal(err)
	}
	again, _ := ReadUpgradeJournal(binary)
	if again == nil || again.CompletedAt == "" {
		t.Fatalf("completed_at lost: %#v", again)
	}
	clearUpgradeJournal(binary)
	if remaining, _ := ReadUpgradeJournal(binary); remaining != nil {
		t.Fatalf("journal not cleared")
	}
}
