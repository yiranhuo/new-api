package helper

import (
	"os"
	"path/filepath"
	"strings"
	"time"

	"github.com/QuantumNous/new-api/common"
	system_setting "github.com/QuantumNous/new-api/setting/system_setting"
)

// requestDumpSuffixes are the files a dump leaves behind for one request. The
// merge step writes through a .tmp and renames, so a crash can strand one; the
// sweep cleans those up too rather than letting them accumulate.
var requestDumpSuffixes = []string{".json", ".json.tmp"}

// requestDumpSweepInterval is how often the retention sweep runs. Hourly is far
// more granular than a day-resolution retention period needs, and it keeps a
// single pass short even on a directory with hundreds of thousands of files.
const requestDumpSweepInterval = time.Hour

// StartRequestDumpRetention runs the archive sweep now and then once an hour.
// It returns immediately; the goroutine stops when the process exits, which is
// the right lifetime for a janitor that owns nothing but stale files.
func StartRequestDumpRetention() {
	go func() {
		// A short initial delay keeps startup fast on a directory with a large
		// backlog: the first request must not wait behind a full scan.
		time.Sleep(30 * time.Second)
		ticker := time.NewTicker(requestDumpSweepInterval)
		defer ticker.Stop()
		for {
			if err := SweepRequestDumps(time.Now()); err != nil {
				common.SysLog(common.LogText("request dump retention skipped: %v", err))
			}
			<-ticker.C
		}
	}()
}

// SweepRequestDumps deletes archived files older than the configured retention
// window. now is a parameter so the sweep is testable without waiting days.
func SweepRequestDumps(now time.Time) error {
	settings := system_setting.GetRequestDumpSettings()
	if settings == nil || !settings.Enabled {
		// Nothing is being written, so nothing needs pruning. Leaving whatever
		// is already on disk alone keeps a disabled archive readable.
		return nil
	}
	days := settings.RequestDumpEffectiveRetentionDays()
	if days <= 0 {
		return nil
	}
	dir := settings.RequestDumpEffectiveDirectory()
	cutoff := now.Add(-time.Duration(days) * 24 * time.Hour)

	entries, err := os.ReadDir(dir)
	if err != nil {
		if os.IsNotExist(err) {
			return nil
		}
		return err
	}
	removed := 0
	for _, entry := range entries {
		if entry.IsDir() {
			continue
		}
		if !hasRequestDumpSuffix(entry.Name()) {
			continue
		}
		info, statErr := entry.Info()
		if statErr != nil {
			continue
		}
		// Modification time rather than name: the name is a request id and
		// carries no date, and mtime is what "how old is this file" means to an
		// operator looking at the directory.
		if info.ModTime().After(cutoff) {
			continue
		}
		if removeErr := os.Remove(filepath.Join(dir, entry.Name())); removeErr != nil {
			common.SysLog(common.LogText("request dump retention could not delete %s: %v", entry.Name(), removeErr))
			continue
		}
		removed++
	}
	if removed > 0 {
		common.SysLog(common.LogText("request dump retention removed %d file(s) older than %d day(s)", removed, days))
	}
	return nil
}

func hasRequestDumpSuffix(name string) bool {
	for _, suffix := range requestDumpSuffixes {
		if strings.HasSuffix(name, suffix) {
			return true
		}
	}
	return false
}
