package controller

import (
	"fmt"
	"net/http"

	"github.com/QuantumNous/new-api/common"
	"github.com/QuantumNous/new-api/model"
	"github.com/gin-gonic/gin"
)

// ExternalGenerateRedemption generates redemption codes for external systems
func ExternalGenerateRedemption(c *gin.Context) {
	type RedemptionRequest struct {
		Name        string `json:"name"`
		Quota       int    `json:"quota"`
		Count       int    `json:"count"`
		ExpiredTime int64  `json:"expired_time"` // 0 = never expire
	}
	var req RedemptionRequest
	if err := c.ShouldBindJSON(&req); err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"success": false, "message": "Invalid request: " + err.Error()})
		return
	}

	if req.Name == "" {
		req.Name = "External-API"
	}
	if req.Quota <= 0 {
		c.JSON(http.StatusBadRequest, gin.H{"success": false, "message": "quota must be positive"})
		return
	}
	if req.Count <= 0 {
		req.Count = 1
	}
	if req.Count > 100 {
		c.JSON(http.StatusBadRequest, gin.H{"success": false, "message": "count cannot exceed 100"})
		return
	}

	var keys []string
	for i := 0; i < req.Count; i++ {
		key := common.GetUUID()
		redemption := model.Redemption{
			UserId:      1, // admin user
			Name:        req.Name,
			Key:         key,
			CreatedTime: common.GetTimestamp(),
			Quota:       req.Quota,
			ExpiredTime: req.ExpiredTime,
		}
		if err := redemption.Insert(); err != nil {
			common.SysError("external API: failed to insert redemption: " + err.Error())
			c.JSON(http.StatusInternalServerError, gin.H{
				"success": false,
				"message": "Failed to create redemption code",
				"data":    gin.H{"keys": keys},
			})
			return
		}
		keys = append(keys, key)
	}

	c.JSON(http.StatusOK, gin.H{
		"success": true,
		"data": gin.H{
			"keys":  keys,
			"quota": req.Quota,
			"count": req.Count,
		},
	})
}

// ExternalCreateToken creates a token for external systems
func ExternalCreateToken(c *gin.Context) {
	type TokenRequest struct {
		UserId             int    `json:"user_id"`
		Name               string `json:"name"`
		RemainQuota        int    `json:"remain_quota"`
		ExpiredTime        int64  `json:"expired_time"`
		UnlimitedQuota     bool   `json:"unlimited_quota"`
		ModelLimitsEnabled bool   `json:"model_limits_enabled"`
		ModelLimits        string `json:"model_limits"`
		Group              string `json:"group"`
		DailyQuotaLimit    int    `json:"daily_quota_limit"`
		WeeklyQuotaLimit   int    `json:"weekly_quota_limit"`
		MonthlyQuotaLimit  int    `json:"monthly_quota_limit"`
	}
	var req TokenRequest
	if err := c.ShouldBindJSON(&req); err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"success": false, "message": "Invalid request: " + err.Error()})
		return
	}

	if req.UserId <= 0 {
		c.JSON(http.StatusBadRequest, gin.H{"success": false, "message": "user_id is required"})
		return
	}
	if req.Name == "" {
		req.Name = "External-API-Token"
	}

	key, err := common.GenerateKey()
	if err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{"success": false, "message": "Failed to generate token key"})
		return
	}

	token := model.Token{
		UserId:             req.UserId,
		Name:               req.Name,
		Key:                key,
		CreatedTime:        common.GetTimestamp(),
		AccessedTime:       common.GetTimestamp(),
		ExpiredTime:        req.ExpiredTime,
		RemainQuota:        req.RemainQuota,
		UnlimitedQuota:     req.UnlimitedQuota,
		ModelLimitsEnabled: req.ModelLimitsEnabled,
		ModelLimits:        req.ModelLimits,
		Group:              req.Group,
		DailyQuotaLimit:    req.DailyQuotaLimit,
		WeeklyQuotaLimit:   req.WeeklyQuotaLimit,
		MonthlyQuotaLimit:  req.MonthlyQuotaLimit,
	}

	if err := token.Insert(); err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{"success": false, "message": "Failed to create token: " + err.Error()})
		return
	}

	common.SysLog(fmt.Sprintf("external API: created token '%s' for user %d with quota %d", req.Name, req.UserId, req.RemainQuota))

	c.JSON(http.StatusOK, gin.H{
		"success": true,
		"data": gin.H{
			"key":   "sk-" + key,
			"token": token,
		},
	})
}
