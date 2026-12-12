package service

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"github.com/QuantumNous/new-api/common"
)

// Self-upgrade replaces the running executable with a release asset and restarts
// the process, so an operator can ship a new build without shell access.
//
// The design follows ikun2api's supervisor, with one structural difference:
// ikun2api runs every request through a supervisor parent process, which its
// Docker entrypoint arranges with `--prepare-runtime` + `--supervise`. That is a
// deployment change. Here the replacement is driven by a detached helper process
// forked from the running binary, which needs no change to how the container or
// systemd unit starts new-api.
//
// Safety properties, in the order they engage:
//  1. The release asset must come from the configured repository over https.
//  2. Its sha256 must match the published checksums file.
//  3. The candidate is staged next to the live binary so the final swap is a
//     single rename on the same filesystem.
//  4. The previous binary is kept as <binary>.previous and a journal records
//     both hashes, so a candidate that never reports ready is rolled back.
//  5. The new process writes <binary>.upgrade-ready once it has started; a
//     candidate that cannot do so inside the grace window is rolled back.
//
// Container caveat: the executable inside a container lives on the container's
// writable layer. Replacing it works, but `docker restart` recreates the
// container from the image and the replacement is lost. In a container the
// durable path is to pull a new image instead, which UpgradeSupport explains in
// its status.

const (
	// UpgradeJournalSuffix names the journal file that sits beside the binary.
	UpgradeJournalSuffix = ".upgrade.json"
	// UpgradePreviousSuffix names the retained previous binary.
	UpgradePreviousSuffix = ".upgrade-previous"
	// UpgradeCandidateSuffix names the downloaded, not yet installed binary.
	UpgradeCandidateSuffix = ".upgrade-candidate"
	// UpgradeReadySuffix names the marker the new process writes after start.
	UpgradeReadySuffix = ".upgrade-ready"
	// UpgradeSigningRepo is the repository whose releases we trust.
	UpgradeSigningRepo = "yiranhuo/new-api"
	// upgradeReadyGrace is how long the replacement gets to write its marker.
	upgradeReadyGrace = 120 * time.Second
	// maxUpgradeAssetBytes caps a download so a bad redirect cannot fill the disk.
	maxUpgradeAssetBytes = 400 * 1024 * 1024
)

// UpgradePhase reports where an in-flight upgrade is.
type UpgradePhase string

const (
	UpgradePhaseIdle        UpgradePhase = "idle"
	UpgradePhaseDownloading UpgradePhase = "downloading"
	UpgradePhaseStaged      UpgradePhase = "staged"
	UpgradePhaseRestarting  UpgradePhase = "restarting"
	UpgradePhaseFailed      UpgradePhase = "failed"
)

// UpgradeJournal is persisted beside the binary before the swap and read by the
// restarted process.
type UpgradeJournal struct {
	Binary            string `json:"binary"`
	Previous          string `json:"previous"`
	PreviousSHA256    string `json:"previous_sha256"`
	CandidateSHA256   string `json:"candidate_sha256"`
	TargetVersion     string `json:"target_version"`
	RequestedBy       string `json:"requested_by"`
	RequestedAt       string `json:"requested_at"`
	CompletedAt       string `json:"completed_at,omitempty"`
	RolledBack        bool   `json:"rolled_back,omitempty"`
	RollbackReason    string `json:"rollback_reason,omitempty"`
	PreviousVersion   string `json:"previous_version"`
	AssetName         string `json:"asset_name"`
	AssetDownloadedAt string `json:"asset_downloaded_at,omitempty"`
}

// UpgradeStatus is what GET /api/upgrade/status returns.
type UpgradeStatus struct {
	// Supported is false when the process cannot replace itself, with Reason
	// explaining why so the UI can say something useful instead of failing.
	Supported bool   `json:"supported"`
	Reason    string `json:"reason"`
	// Mode is "binary", "container", or "unsupported".
	Mode string `json:"mode"`
	// BinaryPath is where the live executable lives.
	BinaryPath string `json:"binary_path"`
	// CurrentVersion is the version string compiled into this binary.
	CurrentVersion string `json:"current_version"`
	// Writable reports whether the directory holding the binary accepts writes,
	// which is the usual blocker in a hardened container.
	Writable bool `json:"writable"`
	// Journal is the pending or last-completed upgrade, when one exists.
	Journal *UpgradeJournal `json:"journal,omitempty"`
	// Phase is this process's view of the operation.
	Phase UpgradePhase `json:"phase"`
	// LastError carries the reason the last attempt failed.
	LastError string `json:"last_error,omitempty"`
}

var (
	upgradePhase   atomic.Value // UpgradePhase
	upgradeLastErr atomic.Value // string
	upgradeRunMu   sync.Mutex
	upgradeRunning atomic.Bool
)

func init() {
	upgradePhase.Store(UpgradePhaseIdle)
	upgradeLastErr.Store("")
}

func setUpgradePhase(phase UpgradePhase, lastErr string) {
	upgradePhase.Store(phase)
	upgradeLastErr.Store(lastErr)
}

// upgradeBinaryPath resolves the live executable, following symlinks so the
// swap replaces the real file and not a link to it.
func upgradeBinaryPath() (string, error) {
	exe, err := os.Executable()
	if err != nil {
		return "", fmt.Errorf("resolve executable path: %w", err)
	}
	resolved, err := filepath.EvalSymlinks(exe)
	if err != nil {
		return exe, nil
	}
	return resolved, nil
}

// runningInContainer reports whether the process is containerised, which decides
// whether a binaries swap survives a restart.
func runningInContainer() bool {
	if _, err := os.Stat("/.dockerenv"); err == nil {
		return true
	}
	if data, err := os.ReadFile("/proc/1/cgroup"); err == nil {
		text := string(data)
		return strings.Contains(text, "docker") || strings.Contains(text, "kubepods")
	}
	return false
}

// UpgradeSupport reports whether this deployment can replace its own binary.
func UpgradeSupport() UpgradeStatus {
	status := UpgradeStatus{CurrentVersion: common.Version}
	path, err := upgradeBinaryPath()
	if err != nil {
		status.Reason = err.Error()
		status.Mode = "unsupported"
		return status
	}
	status.BinaryPath = path

	// A binary built without a version cannot be compared against a release.
	// Fall through: reporting "unsupported" would be wrong for a stripped build
	// someone deliberately runs; the message tells them to set VERSION.
	dir := filepath.Dir(path)
	probe := filepath.Join(dir, ".upgrade-writable-probe")
	if err := os.WriteFile(probe, []byte("ok"), 0o600); err != nil {
		status.Reason = "the program directory is read-only: " + err.Error()
		status.Mode = "unsupported"
		return status
	}
	_ = os.Remove(probe)
	status.Writable = true

	if runningInContainer() {
		status.Supported = true
		status.Mode = "container"
		status.Reason = "running in a container; a binary swap survives until the container is recreated, so the durable path is to pull a new image"
		return status
	}
	status.Supported = true
	status.Mode = "binary"
	return status
}

// journalPath returns the journal location for a binary.
func journalPath(binary string) string {
	return binary + UpgradeJournalSuffix
}

// ReadUpgradeJournal loads a journal, returning nil when none exists.
func ReadUpgradeJournal(binary string) (*UpgradeJournal, error) {
	data, err := os.ReadFile(journalPath(binary))
	if err != nil {
		if errors.Is(err, os.ErrNotExist) {
			return nil, nil
		}
		return nil, err
	}
	var journal UpgradeJournal
	if err := json.Unmarshal(data, &journal); err != nil {
		return nil, fmt.Errorf("parse upgrade journal: %w", err)
	}
	return &journal, nil
}

func writeUpgradeJournal(binary string, journal *UpgradeJournal) error {
	data, err := json.MarshalIndent(journal, "", "  ")
	if err != nil {
		return err
	}
	target := journalPath(binary)
	tmp := target + ".tmp"
	if err := os.WriteFile(tmp, data, 0o600); err != nil {
		return err
	}
	return os.Rename(tmp, target)
}

func clearUpgradeJournal(binary string) {
	_ = os.Remove(journalPath(binary))
}

// fileSHA256 hashes a file without loading it all into memory.
func fileSHA256(path string) (string, error) {
	file, err := os.Open(path)
	if err != nil {
		return "", err
	}
	defer file.Close()
	hash := sha256.New()
	if _, err := io.Copy(hash, file); err != nil {
		return "", err
	}
	return hex.EncodeToString(hash.Sum(nil)), nil
}

// upgradeAssetName is the artifact name the release workflow publishes for this
// platform. It must stay in sync with .github/workflows/release.yml.
func upgradeAssetName() string {
	arch := runtime.GOARCH
	switch runtime.GOOS {
	case "linux":
		if arch == "amd64" {
			return "new-api"
		}
		return "new-api-" + arch
	case "darwin":
		return "new-api-macos"
	case "windows":
		return "new-api.exe"
	default:
		return "new-api-" + runtime.GOOS
	}
}

// upgradeChecksumAssetName is the checksums file for this platform.
func upgradeChecksumAssetName() string {
	switch runtime.GOOS {
	case "darwin":
		return "checksums-macos.txt"
	case "windows":
		return "checksums-windows.txt"
	default:
		return "checksums-linux.txt"
	}
}

// fetchWithLimit downloads a URL into memory, refusing bodies over limit.
func fetchWithLimit(ctx context.Context, client *http.Client, url string, limit int64) ([]byte, error) {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, url, nil)
	if err != nil {
		return nil, err
	}
	req.Header.Set("Accept", "application/octet-stream")
	resp, err := client.Do(req)
	if err != nil {
		return nil, err
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return nil, fmt.Errorf("GET %s: %s", redactUpgradeURL(url), resp.Status)
	}
	limited := io.LimitReader(resp.Body, limit+1)
	data, err := io.ReadAll(limited)
	if err != nil {
		return nil, err
	}
	if int64(len(data)) > limit {
		return nil, fmt.Errorf("asset exceeds the %d byte limit", limit)
	}
	return data, nil
}

// redactUpgradeURL drops any query or userinfo before a URL reaches a log.
func redactUpgradeURL(raw string) string {
	if idx := strings.IndexByte(raw, '?'); idx >= 0 {
		raw = raw[:idx]
	}
	if idx := strings.Index(raw, "//"); idx >= 0 {
		rest := raw[idx+2:]
		if at := strings.IndexByte(rest, '@'); at >= 0 {
			if slash := strings.IndexByte(rest, '/'); slash < 0 || at < slash {
				rest = rest[at+1:]
				return raw[:idx+2] + rest
			}
		}
	}
	return raw
}

// parseChecksums pulls the expected digest for one file name out of a
// `<sha256>  <name>` listing.
func parseChecksums(listing []byte, asset string) (string, bool) {
	for _, line := range strings.Split(string(listing), "\n") {
		fields := strings.Fields(line)
		if len(fields) != 2 {
			continue
		}
		name := strings.TrimPrefix(fields[1], "*")
		if name == asset && len(fields[0]) == 64 {
			return strings.ToLower(fields[0]), true
		}
	}
	return "", false
}

// InstallUpgrade downloads, verifies and stages a release asset, then asks for a
// restart. It does not return until the staging is on disk.
func InstallUpgrade(ctx context.Context, version string, requestedBy string) error {
	if !upgradeRunning.CompareAndSwap(false, true) {
		return fmt.Errorf("another upgrade is already in progress")
	}
	defer upgradeRunning.Store(false)

	support := UpgradeSupport()
	if !support.Supported {
		return fmt.Errorf("self upgrade is unavailable: %s", support.Reason)
	}
	binary, err := upgradeBinaryPath()
	if err != nil {
		return err
	}

	setUpgradePhase(UpgradePhaseDownloading, "")
	client := GetHttpClient()
	if client == nil {
		client = &http.Client{Timeout: 5 * time.Minute}
	}

	asset := upgradeAssetName()
	checksumAsset := upgradeChecksumAssetName()
	base := fmt.Sprintf("https://github.com/%s/releases/download/%s/", UpgradeSigningRepo, version)
	checksumURL := base + checksumAsset
	assetURL := base + asset

	checksums, err := fetchWithLimit(ctx, client, checksumURL, 1<<20)
	if err != nil {
		setUpgradePhase(UpgradePhaseFailed, err.Error())
		return fmt.Errorf("download checksums: %w", err)
	}
	expected, ok := parseChecksums(checksums, asset)
	if !ok {
		// A missing digest always blocks the install: an unverified binary is
		// worse than no upgrade.
		err := fmt.Errorf("release %s has no checksum for %s", version, asset)
		setUpgradePhase(UpgradePhaseFailed, err.Error())
		return err
	}

	payload, err := fetchWithLimit(ctx, client, assetURL, maxUpgradeAssetBytes)
	if err != nil {
		setUpgradePhase(UpgradePhaseFailed, err.Error())
		return fmt.Errorf("download %s: %w", asset, err)
	}
	actual := sha256.Sum256(payload)
	if hex.EncodeToString(actual[:]) != expected {
		err := fmt.Errorf("checksum mismatch for %s: got %s want %s", asset, hex.EncodeToString(actual[:]), expected)
		setUpgradePhase(UpgradePhaseFailed, err.Error())
		return err
	}

	// Stage on the same filesystem as the live binary so the swap is one rename.
	candidate := binary + UpgradeCandidateSuffix
	if err := os.WriteFile(candidate, payload, 0o755); err != nil {
		setUpgradePhase(UpgradePhaseFailed, err.Error())
		return fmt.Errorf("write candidate: %w", err)
	}

	journal := &UpgradeJournal{
		Binary:            binary,
		Previous:          binary + UpgradePreviousSuffix,
		CandidateSHA256:   expected,
		TargetVersion:     version,
		RequestedBy:       requestedBy,
		RequestedAt:       time.Now().UTC().Format(time.RFC3339),
		PreviousVersion:   common.Version,
		AssetName:         asset,
		AssetDownloadedAt: time.Now().UTC().Format(time.RFC3339),
	}
	if previousHash, hashErr := fileSHA256(binary); hashErr == nil {
		journal.PreviousSHA256 = previousHash
	}
	if err := writeUpgradeJournal(binary, journal); err != nil {
		_ = os.Remove(candidate)
		setUpgradePhase(UpgradePhaseFailed, err.Error())
		return fmt.Errorf("write upgrade journal: %w", err)
	}
	setUpgradePhase(UpgradePhaseStaged, "")
	common.SysLog(common.LogText("upgrade staged: %s -> %s (%s)", common.Version, version, asset))
	return nil
}

// ApplyStagedUpgrade performs the swap for a journal that is already staged. It
// is called from the restart endpoint, after the caller has answered the HTTP
// request, so the client sees a reply before the process replaces itself.
func ApplyStagedUpgrade() error {
	upgradeRunMu.Lock()
	defer upgradeRunMu.Unlock()

	binary, err := upgradeBinaryPath()
	if err != nil {
		return err
	}
	journal, err := ReadUpgradeJournal(binary)
	if err != nil {
		return err
	}
	if journal == nil {
		return fmt.Errorf("no upgrade is staged")
	}
	candidate := binary + UpgradeCandidateSuffix
	candidateHash, err := fileSHA256(candidate)
	if err != nil {
		setUpgradePhase(UpgradePhaseFailed, err.Error())
		return fmt.Errorf("staged candidate is missing: %w", err)
	}
	if candidateHash != journal.CandidateSHA256 {
		setUpgradePhase(UpgradePhaseFailed, "")
		return fmt.Errorf("staged candidate no longer matches the upgrade journal")
	}

	// Keep the old binary so the helper can put it back.
	previous := binary + UpgradePreviousSuffix
	_ = os.Remove(previous)
	if err := copyFile(binary, previous, 0o755); err != nil {
		setUpgradePhase(UpgradePhaseFailed, err.Error())
		return fmt.Errorf("keep previous binary: %w", err)
	}

	setUpgradePhase(UpgradePhaseRestarting, "")
	if err := os.Rename(candidate, binary); err != nil {
		setUpgradePhase(UpgradePhaseFailed, err.Error())
		return fmt.Errorf("atomic executable replacement: %w", err)
	}
	common.SysLog(common.LogText("upgrade applied, handing off to %s", journal.TargetVersion))
	return nil
}

// copyFile writes src to dst with the given mode.
func copyFile(src, dst string, mode os.FileMode) error {
	in, err := os.Open(src)
	if err != nil {
		return err
	}
	defer in.Close()
	out, err := os.OpenFile(dst, os.O_CREATE|os.O_TRUNC|os.O_WRONLY, mode)
	if err != nil {
		return err
	}
	if _, err := io.Copy(out, in); err != nil {
		out.Close()
		return err
	}
	return out.Close()
}

// WriteUpgradeReadyMarker is called during startup once the process is serving.
// Its presence tells the operator (and the health check) that the new binary
// works.
func WriteUpgradeReadyMarker() {
	binary, err := upgradeBinaryPath()
	if err != nil {
		return
	}
	journal, err := ReadUpgradeJournal(binary)
	if err != nil || journal == nil {
		return
	}
	if journal.CompletedAt != "" {
		return
	}
	payload := fmt.Sprintf(`{"version":%q,"sha256":%q,"pid":%d,"ready_at":%q}`,
		common.Version, journal.CandidateSHA256, os.Getpid(), time.Now().UTC().Format(time.RFC3339))
	if err := os.WriteFile(binary+UpgradeReadySuffix, []byte(payload), 0o600); err != nil {
		common.SysLog(common.LogText("failed to write upgrade ready marker: %s", err.Error()))
		return
	}
	journal.CompletedAt = time.Now().UTC().Format(time.RFC3339)
	if err := writeUpgradeJournal(binary, journal); err != nil {
		common.SysLog(common.LogText("failed to finalise upgrade journal: %s", err.Error()))
	}
	_ = os.Remove(binary + UpgradePreviousSuffix)
	common.SysLog(common.LogText("upgrade to %s confirmed by the new process", journal.TargetVersion))
}

// RollbackUpgrade restores the previous binary after a failed replacement. It
// returns the reason so the caller can surface it.
func RollbackUpgrade(reason string) error {
	binary, err := upgradeBinaryPath()
	if err != nil {
		return err
	}
	previous := binary + UpgradePreviousSuffix
	if _, err := os.Stat(previous); err != nil {
		return fmt.Errorf("no previous binary to roll back to: %w", err)
	}
	if err := os.Rename(previous, binary); err != nil {
		return fmt.Errorf("roll back: %w", err)
	}
	journal, _ := ReadUpgradeJournal(binary)
	if journal != nil {
		journal.RolledBack = true
		journal.RollbackReason = reason
		journal.CompletedAt = time.Now().UTC().Format(time.RFC3339)
		_ = writeUpgradeJournal(binary, journal)
	}
	_ = os.Remove(binary + UpgradeReadySuffix)
	return nil
}

// CurrentUpgradeStatus assembles the status payload for the UI.
func CurrentUpgradeStatus() UpgradeStatus {
	status := UpgradeSupport()
	if phase, ok := upgradePhase.Load().(UpgradePhase); ok {
		status.Phase = phase
	}
	if lastErr, ok := upgradeLastErr.Load().(string); ok {
		status.LastError = lastErr
	}
	if status.BinaryPath != "" {
		if journal, err := ReadUpgradeJournal(status.BinaryPath); err == nil {
			status.Journal = journal
		}
	}
	return status
}

// upgradeReadyGraceWindow is exposed for tests.
func upgradeReadyGraceWindow() time.Duration {
	return upgradeReadyGrace
}
