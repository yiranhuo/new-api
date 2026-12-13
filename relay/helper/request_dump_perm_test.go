package helper

import (
	"os"
	"path/filepath"
	"testing"

	system_setting "github.com/QuantumNous/new-api/setting/system_setting"
)

// TestWriteRequestDumpKeepsTheArchivePrivate pins the permissions: the record
// carries prompts, completions and usernames, so a shared host must not be able
// to read it.
func TestWriteRequestDumpKeepsTheArchivePrivate(t *testing.T) {
	if os.Geteuid() == 0 {
		t.Skip("root bypasses the permission bits this test asserts")
	}
	dir := filepath.Join(t.TempDir(), "dump")
	settings := &system_setting.RequestDumpSettings{Directory: dir, Enabled: true}
	record := RequestDumpRecord{RequestID: "req-perm-check", Model: "claude-sonnet-5-5"}
	if err := writeRequestDump(settings, record); err != nil {
		t.Fatalf("write failed: %v", err)
	}

	dirInfo, err := os.Stat(dir)
	if err != nil {
		t.Fatalf("stat dir: %v", err)
	}
	if perm := dirInfo.Mode().Perm(); perm&0o077 != 0 {
		t.Fatalf("directory must not be world or group readable, got %o", perm)
	}

	fileInfo, err := os.Stat(filepath.Join(dir, "req-perm-check.json"))
	if err != nil {
		t.Fatalf("stat file: %v", err)
	}
	if perm := fileInfo.Mode().Perm(); perm&0o077 != 0 {
		t.Fatalf("record must not be world or group readable, got %o", perm)
	}
}
