package system_setting

import (
	"strings"

	"github.com/QuantumNous/new-api/setting/config"
)

// RequestDumpSettings controls the per-request archive: the prompt the caller
// sent, the answer they received, and the usage that was billed -- one JSON file
// per request under a directory on disk.
//
// Operators reach for this when they need to answer "what did this key actually
// ask, and what did the upstream actually answer" without turning on debug logs
// for the whole process. It is off by default because it writes prompt content to
// disk, which is data the gateway otherwise only holds in memory.
type RequestDumpSettings struct {
	// Enabled turns the archive on for every channel.
	Enabled bool `json:"enabled"`
	// Directory is where the per-request files land. A relative path is resolved
	// against the working directory of the process. Empty means
	// "./logs/request-dump".
	Directory string `json:"directory"`
	// Channels, when non-empty, restricts the archive to these channel IDs.
	// Empty means "every channel".
	Channels []int `json:"channels"`
	// Groups, when non-empty, restricts the archive to users whose billing group
	// matches one of these names. Empty means "every group".
	Groups []string `json:"groups"`
	// MaxBodyBytes caps a single dumped body. A body larger than this is stored
	// truncated and flagged, so one giant request cannot fill the disk. Zero
	// means the built-in default.
	MaxBodyBytes int `json:"max_body_bytes"`
	// IncludeUsage stores the billed usage block. Turning it off keeps the
	// prompt and the answer but drops the token accounting.
	IncludeUsage bool `json:"include_usage"`
	// RetentionDays deletes archived files older than this many days. Zero means
	// "keep forever", which is only safe on a volume someone else prunes: a busy
	// gateway writes one file per request and nobody deletes them by hand.
	RetentionDays int `json:"retention_days"`
}

// DefaultRequestDumpMaxBodyBytes is the per-body ceiling used when the operator
// leaves MaxBodyBytes unset. 1 MiB holds a 300k-token prompt with room to spare
// while keeping a busy gateway's dump directory from exploding.
const DefaultRequestDumpMaxBodyBytes = 1 << 20

// DefaultRequestDumpDirectory is where dumps go when no directory is configured.
// It sits next to the rolling log files so one volume mount covers both.
const DefaultRequestDumpDirectory = "./logs/request-dump"

// DefaultRequestDumpRetentionDays keeps three days of traffic. Long enough to
// answer "what did this key send an hour ago", short enough that a busy gateway
// cannot fill a disk before someone notices.
const DefaultRequestDumpRetentionDays = 3

var defaultRequestDumpSettings = RequestDumpSettings{
	Enabled:       false,
	Directory:     DefaultRequestDumpDirectory,
	Channels:      []int{},
	Groups:        []string{},
	MaxBodyBytes:  DefaultRequestDumpMaxBodyBytes,
	IncludeUsage:  true,
	RetentionDays: DefaultRequestDumpRetentionDays,
}

func init() {
	config.GlobalConfig.Register("request_dump", &defaultRequestDumpSettings)
}

// GetRequestDumpSettings returns the live settings struct. Callers must not
// mutate it.
func GetRequestDumpSettings() *RequestDumpSettings {
	return &defaultRequestDumpSettings
}

// RequestDumpEffectiveDirectory resolves the directory to write into, falling
// back to the built-in default when the operator cleared it.
func (s *RequestDumpSettings) RequestDumpEffectiveDirectory() string {
	if s == nil {
		return DefaultRequestDumpDirectory
	}
	if dir := strings.TrimSpace(s.Directory); dir != "" {
		return dir
	}
	return DefaultRequestDumpDirectory
}

// RequestDumpEffectiveRetentionDays resolves how long an archived file survives.
// A negative value means "keep forever"; zero means the operator never touched
// the field, so the default applies.
func (s *RequestDumpSettings) RequestDumpEffectiveRetentionDays() int {
	if s == nil {
		return DefaultRequestDumpRetentionDays
	}
	if s.RetentionDays < 0 {
		return 0
	}
	if s.RetentionDays == 0 {
		return DefaultRequestDumpRetentionDays
	}
	return s.RetentionDays
}

// RequestDumpEffectiveMaxBodyBytes resolves the per-body ceiling, falling back
// to the built-in default for unset or negative values.
func (s *RequestDumpSettings) RequestDumpEffectiveMaxBodyBytes() int {
	if s == nil || s.MaxBodyBytes <= 0 {
		return DefaultRequestDumpMaxBodyBytes
	}
	return s.MaxBodyBytes
}
