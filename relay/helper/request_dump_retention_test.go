package helper

import (
	"os"
	"path/filepath"
	"testing"
	"time"

	system_setting "github.com/QuantumNous/new-api/setting/system_setting"
)

// TestSweepRequestDumpsDropsOnlyExpiredFiles pins the retention rule: files
// older than the window go, everything newer stays, and files that are not part
// of the archive are never touched.
func TestSweepRequestDumpsDropsOnlyExpiredFiles(t *testing.T) {
	dir := t.TempDir()
	settings := system_setting.GetRequestDumpSettings()
	previousEnabled, previousDir, previousDays := settings.Enabled, settings.Directory, settings.RetentionDays
	t.Cleanup(func() {
		settings.Enabled, settings.Directory, settings.RetentionDays = previousEnabled, previousDir, previousDays
	})
	settings.Enabled = true
	settings.Directory = dir
	settings.RetentionDays = 3

	now := time.Now()
	write := func(name string, age time.Duration) string {
		path := filepath.Join(dir, name)
		if err := os.WriteFile(path, []byte("{}"), 0o600); err != nil {
			t.Fatalf("seed %s: %v", name, err)
		}
		stamp := now.Add(-age)
		if err := os.Chtimes(path, stamp, stamp); err != nil {
			t.Fatalf("age %s: %v", name, err)
		}
		return path
	}

	expired := write("old-request.json", 4*24*time.Hour)
	fresh := write("new-request.json", 1*time.Hour)
	stranded := write("crashed-request.json.tmp", 5*24*time.Hour)
	foreign := write("notes.txt", 30*24*time.Hour)

	if err := SweepRequestDumps(now); err != nil {
		t.Fatalf("sweep: %v", err)
	}

	for _, gone := range []string{expired, stranded} {
		if _, err := os.Stat(gone); !os.IsNotExist(err) {
			t.Fatalf("%s should have been deleted", filepath.Base(gone))
		}
	}
	for _, kept := range []string{fresh, foreign} {
		if _, err := os.Stat(kept); err != nil {
			t.Fatalf("%s should have survived: %v", filepath.Base(kept), err)
		}
	}
}

// TestSweepRequestDumpsStaysOffWhenTheArchiveIsOff makes sure disabling the
// archive does not turn the janitor into a deleter: an operator who switches it
// off still expects to read what was already written.
func TestSweepRequestDumpsStaysOffWhenTheArchiveIsOff(t *testing.T) {
	dir := t.TempDir()
	settings := system_setting.GetRequestDumpSettings()
	previousEnabled, previousDir, previousDays := settings.Enabled, settings.Directory, settings.RetentionDays
	t.Cleanup(func() {
		settings.Enabled, settings.Directory, settings.RetentionDays = previousEnabled, previousDir, previousDays
	})
	settings.Enabled = false
	settings.Directory = dir
	settings.RetentionDays = 3

	path := filepath.Join(dir, "kept.json")
	if err := os.WriteFile(path, []byte("{}"), 0o600); err != nil {
		t.Fatalf("seed: %v", err)
	}
	stamp := time.Now().Add(-30 * 24 * time.Hour)
	if err := os.Chtimes(path, stamp, stamp); err != nil {
		t.Fatalf("age: %v", err)
	}

	if err := SweepRequestDumps(time.Now()); err != nil {
		t.Fatalf("sweep: %v", err)
	}
	if _, err := os.Stat(path); err != nil {
		t.Fatalf("a disabled archive must not be swept: %v", err)
	}
}

// TestRequestDumpRetentionDefaultsToThreeDays covers the settings accessor the
// sweep relies on.
func TestRequestDumpRetentionDefaultsToThreeDays(t *testing.T) {
	if got := (&system_setting.RequestDumpSettings{}).RequestDumpEffectiveRetentionDays(); got != 3 {
		t.Fatalf("unset retention should default to 3 days, got %d", got)
	}
	if got := (&system_setting.RequestDumpSettings{RetentionDays: -1}).RequestDumpEffectiveRetentionDays(); got != 0 {
		t.Fatalf("a negative retention should mean keep forever, got %d", got)
	}
	if got := (&system_setting.RequestDumpSettings{RetentionDays: 7}).RequestDumpEffectiveRetentionDays(); got != 7 {
		t.Fatalf("explicit retention lost, got %d", got)
	}
}
