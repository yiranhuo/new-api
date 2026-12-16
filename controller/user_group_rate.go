package controller

import (
	"net/http"
	"strings"

	"github.com/QuantumNous/new-api/common"
	"github.com/QuantumNous/new-api/model"
	"github.com/QuantumNous/new-api/setting/ratio_setting"

	"github.com/gin-gonic/gin"
)

type userGroupRateEntryRequest struct {
	UserId         int     `json:"user_id"`
	RateMultiplier float64 `json:"rate_multiplier"`
}

type userGroupRateBatchRequest struct {
	Group   string                      `json:"group"`
	Entries []userGroupRateEntryRequest `json:"entries"`
}

// GetUserGroupRates lists the per-user price ratio overrides configured for a
// pricing group (ikun2api user_group_rate_multipliers equivalent).
func GetUserGroupRates(c *gin.Context) {
	group := strings.TrimSpace(c.Query("group"))
	if group == "" {
		c.JSON(http.StatusBadRequest, gin.H{"success": false, "message": "group is required"})
		return
	}
	if _, ok := ratio_setting.GetGroupRatioCopy()[group]; !ok {
		c.JSON(http.StatusBadRequest, gin.H{"success": false, "message": "group does not exist"})
		return
	}
	rows, err := model.ListUserGroupRateRows(group)
	if err != nil {
		common.ApiError(c, err)
		return
	}
	c.JSON(http.StatusOK, gin.H{
		"success": true,
		"message": "",
		"data": gin.H{
			"group":       group,
			"group_ratio": ratio_setting.GetGroupRatio(group),
			"entries":     rows,
		},
	})
}

// PutUserGroupRates replaces all per-user price ratio overrides for a group.
func PutUserGroupRates(c *gin.Context) {
	var req userGroupRateBatchRequest
	if err := c.ShouldBindJSON(&req); err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"success": false, "message": err.Error()})
		return
	}
	group := strings.TrimSpace(req.Group)
	if group == "" {
		c.JSON(http.StatusBadRequest, gin.H{"success": false, "message": "group is required"})
		return
	}
	entries := make([]model.UserGroupRateInput, 0, len(req.Entries))
	for _, e := range req.Entries {
		if e.UserId <= 0 {
			c.JSON(http.StatusBadRequest, gin.H{"success": false, "message": "invalid user_id"})
			return
		}
		if e.RateMultiplier <= 0 {
			c.JSON(http.StatusBadRequest, gin.H{"success": false, "message": "rate_multiplier must be greater than 0"})
			return
		}
		entries = append(entries, model.UserGroupRateInput{UserId: e.UserId, RateMultiplier: e.RateMultiplier})
	}
	if err := model.ReplaceUserGroupRates(group, entries); err != nil {
		common.ApiError(c, err)
		return
	}
	recordManageAudit(c, "group.rate_multipliers.update", map[string]any{
		"group":   group,
		"entries": len(entries),
	})
	c.JSON(http.StatusOK, gin.H{"success": true, "message": ""})
}

// DeleteUserGroupRates removes all per-user price ratio overrides for a group.
func DeleteUserGroupRates(c *gin.Context) {
	group := strings.TrimSpace(c.Query("group"))
	if group == "" {
		var body struct {
			Group string `json:"group"`
		}
		_ = c.ShouldBindJSON(&body)
		group = strings.TrimSpace(body.Group)
	}
	if group == "" {
		c.JSON(http.StatusBadRequest, gin.H{"success": false, "message": "group is required"})
		return
	}
	if err := model.ReplaceUserGroupRates(group, nil); err != nil {
		common.ApiError(c, err)
		return
	}
	recordManageAudit(c, "group.rate_multipliers.clear", map[string]any{"group": group})
	c.JSON(http.StatusOK, gin.H{"success": true, "message": ""})
}
