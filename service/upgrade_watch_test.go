package service

import (
	"encoding/json"
	"os"
	"path/filepath"
	"testing"
	"time"
)

// writeTestJournal lays down the three files the watchdog consults: the journal,
// the retained previous binary, and the marker left by the last start.
func writeTestJournal(t *testing.T, journal *UpgradeJournal, markerVersion string, markerAge time.Duration) string {
	t.Helper()
	dir := t.TempDir()
	binary := filepath.Join(dir, "new-api")
	if err := os.WriteFile(binary, []byte("candidate"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(binary+UpgradePreviousSuffix, []byte("previous"), 0o755); err != nil {
		t.Fatal(err)
	}
	journal.Binary = binary
	journal.Previous = binary + UpgradePreviousSuffix
	if err := writeUpgradeJournal(binary, journal); err != nil {
		t.Fatal(err)
	}
	marker := map[string]string{
		"version":  markerVersion,
		"sha256":   "previous-sha",
		"ready_at": time.Now().Add(-markerAge).UTC().Format(time.RFC3339),
	}
	payload, _ := json.Marshal(marker)
	if err := os.WriteFile(binary+UpgradeReadySuffix, payload, 0o600); err != nil {
		t.Fatal(err)
	}
	_ = dir
	return binary
}

func TestWatchUpgradeStartupRollsBackAfterCandidateFailure(t *testing.T) {
	journal := &UpgradeJournal{
		CandidateSHA256: "candidate-sha",
		TargetVersion:   "v1.0.0-rc.53-bree.10",
		PreviousVersion: "v1.0.0-rc.52-bree.2",
	}
	// Marker was written by the previous build moments ago: the candidate ran
	// and died, and the supervisor started the old binary.
	binary := writeTestJournal(t, journal, "v1.0.0-rc.52-bree.2", 30*time.Second)

	watchUpgradeStartupAt(binary)

	raw, err := os.ReadFile(binary)
	if err != nil {
		t.Fatal(err)
	}
	if string(raw) != "previous" {
		t.Fatalf("binary was not rolled back: %q", raw)
	}
	loaded, err := ReadUpgradeJournal(binary)
	if err != nil || loaded == nil {
		t.Fatal(err)
	}
	if !loaded.RolledBack || loaded.RollbackReason == "" {
		t.Fatalf("journal not marked rolled back: %#v", loaded)
	}
}

func TestWatchUpgradeStartupIgnoresStaleMarker(t *testing.T) {
	journal := &UpgradeJournal{CandidateSHA256: "candidate-sha", TargetVersion: "v2"}
	// Old marker, well outside the grace window: an unrelated past run.
	binary := writeTestJournal(t, journal, "v1", 30*time.Minute)

	watchUpgradeStartupAt(binary)

	raw, _ := os.ReadFile(binary)
	if string(raw) != "candidate" {
		t.Fatalf("a stale marker must not trigger a rollback: %q", raw)
	}
}

func TestWatchUpgradeStartupIgnoresCandidateMarker(t *testing.T) {
	journal := &UpgradeJournal{CandidateSHA256: "candidate-sha", TargetVersion: "v2"}
	binary := writeTestJournal(t, journal, "v2", time.Second)
	marker := map[string]string{
		"version":  "v2",
		"sha256":   "candidate-sha",
		"ready_at": time.Now().UTC().Format(time.RFC3339),
	}
	payload, _ := json.Marshal(marker)
	_ = os.WriteFile(binary+UpgradeReadySuffix, payload, 0o600)

	watchUpgradeStartupAt(binary)

	raw, _ := os.ReadFile(binary)
	if string(raw) != "candidate" {
		t.Fatalf("the replacement's own marker must not roll it back: %q", raw)
	}
}

// TestRecoverInterruptedUpgradeClearsJournalWhenSwapDidNotTake covers the case
// a container start exposes: the candidate was renamed into place but cannot
// run, so the next start is again the previous binary. The journal must be
// cleared instead of lingering as a permanent "upgrade in progress".
func TestRecoverInterruptedUpgradeClearsJournalWhenSwapDidNotTake(t *testing.T) {
	dir := t.TempDir()
	binary := filepath.Join(dir, "new-api")
	if err := os.WriteFile(binary, []byte("previous-sha"), 0o755); err != nil {
		t.Fatal(err)
	}
	previous := binary + UpgradePreviousSuffix
	if err := os.WriteFile(previous, []byte("previous-sha"), 0o755); err != nil {
		t.Fatal(err)
	}
	journal := &UpgradeJournal{
		Binary:          binary,
		Previous:        previous,
		CandidateSHA256: "candidate-sha",
		TargetVersion:   "v1.0.0-rc.53-bree.15",
		SwapStarted:     true,
		SwapAttemptedAt: time.Now().Add(-10 * time.Minute).UTC().Format(time.RFC3339),
		PreviousVersion: "v1.0.0-rc.53-bree.15",
	}
	if err := writeUpgradeJournal(binary, journal); err != nil {
		t.Fatal(err)
	}

	recoverInterruptedUpgrade(binary)

	if current, err := ReadUpgradeJournal(binary); err != nil || current != nil {
		t.Fatalf("journal should be cleared, got %+v err %v", current, err)
	}
	if _, err := os.Stat(previous); !os.IsNotExist(err) {
		t.Fatalf("previous binary should be removed, stat err = %v", err)
	}
}

// TestRecoverInterruptedUpgradeLeavesFreshSwapAlone guards the opposite error:
// deciding inside the grace window would undo a candidate that is simply slow
// to boot.
func TestRecoverInterruptedUpgradeLeavesFreshSwapAlone(t *testing.T) {
	dir := t.TempDir()
	binary := filepath.Join(dir, "new-api")
	if err := os.WriteFile(binary, []byte("previous-sha"), 0o755); err != nil {
		t.Fatal(err)
	}
	journal := &UpgradeJournal{
		Binary:          binary,
		CandidateSHA256: "candidate-sha",
		TargetVersion:   "v1.0.0-rc.53-bree.15",
		SwapStarted:     true,
		SwapAttemptedAt: time.Now().UTC().Format(time.RFC3339),
	}
	if err := writeUpgradeJournal(binary, journal); err != nil {
		t.Fatal(err)
	}

	recoverInterruptedUpgrade(binary)

	if current, err := ReadUpgradeJournal(binary); err != nil || current == nil {
		t.Fatalf("journal inside the grace window must be kept, got %+v err %v", current, err)
	}
}
