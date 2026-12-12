package controller

import (
	"net/http"
	"os"
	"strings"
	"time"

	"github.com/QuantumNous/new-api/common"
	"github.com/QuantumNous/new-api/service"
	"github.com/gin-gonic/gin"
)

// GetUpgradeStatus reports whether this deployment can replace its own binary
// and what the last attempt did.
func GetUpgradeStatus(c *gin.Context) {
	status := service.CurrentUpgradeStatus()
	common.ApiSuccess(c, status)
}

// InstallUpgrade downloads the named release, verifies its checksum, and stages
// it next to the live binary. It does not restart; the caller must follow with
// POST /api/upgrade/restart so the HTTP response reaches the client first.
func InstallUpgrade(c *gin.Context) {
	var req struct {
		Version string `json:"version"`
	}
	if err := c.ShouldBindJSON(&req); err != nil {
		common.ApiErrorMsg(c, "invalid request body")
		return
	}
	version := strings.TrimSpace(req.Version)
	if version == "" {
		common.ApiErrorMsg(c, "version is required")
		return
	}
	// Releases are tags; refuse anything that is not one so a crafted value
	// cannot walk out of the release URL.
	if !validUpgradeVersion(version) {
		common.ApiErrorMsg(c, "version must look like v1.2.3 or v1.2.3-bree.4")
		return
	}

	requestedBy := ""
	if username := c.GetString("username"); username != "" {
		requestedBy = username
	}
	if err := service.InstallUpgrade(c.Request.Context(), version, requestedBy); err != nil {
		common.ApiErrorMsg(c, err.Error())
		return
	}
	common.ApiSuccess(c, gin.H{"version": version, "staged": true})
}

// validUpgradeVersion accepts a release tag: optional leading v, dotted numeric
// core, optional pre-release suffix from a safe charset.
func validUpgradeVersion(version string) bool {
	if len(version) > 64 {
		return false
	}
	trimmed := strings.TrimPrefix(version, "v")
	core, _, hasPre := strings.Cut(trimmed, "-")
	parts := strings.Split(core, ".")
	if len(parts) < 2 {
		return false
	}
	for _, part := range parts {
		if part == "" || len(part) > 6 {
			return false
		}
		for _, r := range part {
			if r < '0' || r > '9' {
				return false
			}
		}
	}
	if hasPre {
		for _, r := range strings.SplitN(trimmed, "-", 2)[1] {
			ok := r >= '0' && r <= '9' || r >= 'a' && r <= 'z' || r >= 'A' && r <= 'Z' || r == '.' || r == '-'
			if !ok {
				return false
			}
		}
	}
	return true
}

// RestartForUpgrade applies the staged binary and restarts the process.
//
// The response is written and flushed before the swap so the caller sees a
// result even though the process it is talking to is about to be replaced.
func RestartForUpgrade(c *gin.Context) {
	if service.CurrentUpgradeStatus().Journal == nil {
		common.ApiErrorMsg(c, "no upgrade is staged; install one first")
		return
	}

	c.JSON(http.StatusOK, gin.H{
		"success": true,
		"message": "restarting into the staged build",
		"data":    gin.H{"restarting": true},
	})
	// Flush so the bytes leave the process before the swap below.
	if flusher, ok := c.Writer.(http.Flusher); ok {
		flusher.Flush()
	}

	// Give the response a moment to reach the client, then swap and exit. The
	// container's restart policy (or systemd) starts the new binary.
	go func() {
		time.Sleep(1200 * time.Millisecond)
		if err := service.ApplyStagedUpgrade(); err != nil {
			common.SysLog(common.LogText("upgrade restart failed: %s", err.Error()))
			return
		}
		time.Sleep(300 * time.Millisecond)
		common.SysLog(common.LogText("upgrade: exiting for supervisor restart"))
		// Exit non-zero so an orchestrator that distinguishes clean shutdown
		// from a crash still restarts us.
		exitForUpgrade()
	}()
}

// RollbackToPrevious restores the retained previous binary.
func RollbackToPrevious(c *gin.Context) {
	var req struct {
		Reason string `json:"reason"`
	}
	_ = c.ShouldBindJSON(&req)
	reason := strings.TrimSpace(req.Reason)
	if reason == "" {
		reason = "requested by an administrator"
	}
	if err := service.RollbackUpgrade(reason); err != nil {
		common.ApiErrorMsg(c, err.Error())
		return
	}
	common.ApiSuccess(c, gin.H{"rolled_back": true, "reason": reason})
}

// ConfirmUpgradeReady marks the current process as healthy after an upgrade. The
// UI calls it once it can reach the API again, which is the strongest possible
// signal that the new binary runs.
func ConfirmUpgradeReady(c *gin.Context) {
	service.WriteUpgradeReadyMarker()
	common.ApiSuccess(c, service.CurrentUpgradeStatus())
}

// exitForUpgrade terminates the process after the binary swap. It is a variable
// so tests can assert the intent without actually exiting.
var exitForUpgrade = func() {
	os.Exit(17)
}
