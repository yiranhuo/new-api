package controller

import (
	"strconv"

	"github.com/QuantumNous/new-api/common"
	"github.com/QuantumNous/new-api/model"

	"github.com/gin-gonic/gin"
)

type UserChannelRouteChannelSummary struct {
	Id                 int    `json:"id"`
	Name               string `json:"name"`
	Type               int    `json:"type"`
	Group              string `json:"group"`
	Status             int    `json:"status"`
	ExclusiveUsersOnly bool   `json:"exclusive_users_only"`
}

type ChannelUserRouteUserSummary struct {
	Id          int    `json:"id"`
	Username    string `json:"username"`
	DisplayName string `json:"display_name"`
	Group       string `json:"group"`
	Status      int    `json:"status"`
}

type UpdateUserChannelRoutesRequest struct {
	ChannelIDs []int `json:"channel_ids"`
}

type UpdateChannelUserRoutesRequest struct {
	UserIDs            []int `json:"user_ids"`
	ExclusiveUsersOnly *bool `json:"exclusive_users_only,omitempty"`
}

// GetUserChannelRoutes returns the channels explicitly assigned to a user.
func GetUserChannelRoutes(c *gin.Context) {
	userId, err := strconv.Atoi(c.Param("id"))
	if err != nil || userId <= 0 {
		common.ApiErrorT(c, "Invalid parameters")
		return
	}
	originUser, err := model.GetUserById(userId, false)
	if err != nil {
		common.ApiError(c, err)
		return
	}
	myRole := c.GetInt("role")
	if !canManageTargetRole(myRole, originUser.Role) {
		common.ApiErrorT(c, "No permission to access users of same or higher level")
		return
	}

	channelIDs := model.CacheGetUserAllowedChannelIDs(userId)
	if channelIDs == nil {
		channelIDs = []int{}
	}

	channels := make([]UserChannelRouteChannelSummary, 0, len(channelIDs))
	if len(channelIDs) > 0 {
		var rows []*model.Channel
		if err := model.DB.Omit("key").Where("id IN ?", channelIDs).Order("id ASC").Find(&rows).Error; err != nil {
			common.ApiError(c, err)
			return
		}
		for _, ch := range rows {
			if ch == nil {
				continue
			}
			channels = append(channels, UserChannelRouteChannelSummary{
				Id:                 ch.Id,
				Name:               ch.Name,
				Type:               ch.Type,
				Group:              ch.Group,
				Status:             ch.Status,
				ExclusiveUsersOnly: model.IsChannelExclusiveUsersOnly(ch),
			})
		}
	}

	common.ApiSuccess(c, gin.H{
		"user_id":     userId,
		"channel_ids": channelIDs,
		"channels":    channels,
	})
}

// UpdateUserChannelRoutes replaces the channel whitelist assigned to a user.
func UpdateUserChannelRoutes(c *gin.Context) {
	userId, err := strconv.Atoi(c.Param("id"))
	if err != nil || userId <= 0 {
		common.ApiErrorT(c, "Invalid parameters")
		return
	}
	originUser, err := model.GetUserById(userId, false)
	if err != nil {
		common.ApiError(c, err)
		return
	}
	myRole := c.GetInt("role")
	if !canManageTargetRole(myRole, originUser.Role) {
		common.ApiErrorT(c, "No permission to update users of same or higher permission level")
		return
	}

	var req UpdateUserChannelRoutesRequest
	if err := c.ShouldBindJSON(&req); err != nil {
		common.ApiErrorT(c, "Invalid parameters")
		return
	}

	if err := model.ReplaceUserChannelRoutes(userId, req.ChannelIDs); err != nil {
		common.ApiError(c, err)
		return
	}

	saved := model.CacheGetUserAllowedChannelIDs(userId)
	if saved == nil {
		saved = []int{}
	}
	recordManageAuditFor(c, userId, "user.channel_routes.update", map[string]any{
		"username":    originUser.Username,
		"channel_ids": saved,
	})
	common.ApiSuccess(c, gin.H{
		"user_id":     userId,
		"channel_ids": saved,
	})
}

// GetChannelUserRoutes returns users explicitly assigned to a channel plus its exclusive flag.
func GetChannelUserRoutes(c *gin.Context) {
	channelId, err := strconv.Atoi(c.Param("id"))
	if err != nil || channelId <= 0 {
		common.ApiErrorT(c, "Invalid parameters")
		return
	}
	channel, err := model.GetChannelById(channelId, false)
	if err != nil {
		common.ApiError(c, err)
		return
	}

	userIDs := model.CacheGetChannelAssignedUserIDs(channelId)
	if userIDs == nil {
		userIDs = []int{}
	}

	users := make([]ChannelUserRouteUserSummary, 0, len(userIDs))
	if len(userIDs) > 0 {
		var rows []*model.User
		if err := model.DB.Omit("password", "access_token").
			Where("id IN ?", userIDs).
			Order("id ASC").
			Find(&rows).Error; err != nil {
			common.ApiError(c, err)
			return
		}
		for _, u := range rows {
			if u == nil {
				continue
			}
			users = append(users, ChannelUserRouteUserSummary{
				Id:          u.Id,
				Username:    u.Username,
				DisplayName: u.DisplayName,
				Group:       u.Group,
				Status:      u.Status,
			})
		}
	}

	common.ApiSuccess(c, gin.H{
		"channel_id":           channelId,
		"channel_name":         channel.Name,
		"channel_group":        channel.Group,
		"exclusive_users_only": model.IsChannelExclusiveUsersOnly(channel),
		"user_ids":             userIDs,
		"users":                users,
	})
}

// UpdateChannelUserRoutes replaces the assigned users of a channel and optionally
// updates its exclusive_users_only flag in channels.settings.
func UpdateChannelUserRoutes(c *gin.Context) {
	channelId, err := strconv.Atoi(c.Param("id"))
	if err != nil || channelId <= 0 {
		common.ApiErrorT(c, "Invalid parameters")
		return
	}
	channel, err := model.GetChannelById(channelId, true)
	if err != nil {
		common.ApiError(c, err)
		return
	}

	var req UpdateChannelUserRoutesRequest
	if err := c.ShouldBindJSON(&req); err != nil {
		common.ApiErrorT(c, "Invalid parameters")
		return
	}

	myRole := c.GetInt("role")
	if myRole != common.RoleRootUser {
		oldSet := make(map[int]struct{})
		for _, uid := range model.CacheGetChannelAssignedUserIDs(channelId) {
			oldSet[uid] = struct{}{}
		}
		newSet := make(map[int]struct{}, len(req.UserIDs))
		for _, uid := range req.UserIDs {
			if uid > 0 {
				newSet[uid] = struct{}{}
			}
		}
		changedIDs := make([]int, 0)
		for uid := range newSet {
			if _, existed := oldSet[uid]; !existed {
				changedIDs = append(changedIDs, uid)
			}
		}
		for uid := range oldSet {
			if _, kept := newSet[uid]; !kept {
				changedIDs = append(changedIDs, uid)
			}
		}
		if len(changedIDs) > 0 {
			var changedUsers []struct {
				Id   int `gorm:"column:id"`
				Role int `gorm:"column:role"`
			}
			if err := model.DB.Model(&model.User{}).Select("id", "role").Where("id IN ?", changedIDs).Find(&changedUsers).Error; err != nil {
				common.ApiError(c, err)
				return
			}
			for _, u := range changedUsers {
				if !canManageTargetRole(myRole, u.Role) {
					common.ApiErrorT(c, "No permission to update users of same or higher permission level")
					return
				}
			}
		}
	}

	if err := model.ReplaceChannelUserRoutes(channelId, req.UserIDs); err != nil {
		common.ApiError(c, err)
		return
	}

	exclusive := model.IsChannelExclusiveUsersOnly(channel)
	if req.ExclusiveUsersOnly != nil && *req.ExclusiveUsersOnly != exclusive {
		otherSettings := channel.GetOtherSettings()
		otherSettings.ExclusiveUsersOnly = *req.ExclusiveUsersOnly
		channel.SetOtherSettings(otherSettings)
		if err := model.DB.Model(&model.Channel{}).Where("id = ?", channel.Id).Update("settings", channel.OtherSettings).Error; err != nil {
			common.ApiError(c, err)
			return
		}
		exclusive = *req.ExclusiveUsersOnly
		model.BumpSyncTopic(model.SyncTopicChannels)
		model.InitChannelCache()
	}

	saved := model.CacheGetChannelAssignedUserIDs(channelId)
	if saved == nil {
		saved = []int{}
	}
	recordManageAudit(c, "channel.user_routes.update", map[string]any{
		"channel_id":           channelId,
		"channel_name":         channel.Name,
		"user_ids":             saved,
		"exclusive_users_only": exclusive,
	})
	common.ApiSuccess(c, gin.H{
		"channel_id":           channelId,
		"exclusive_users_only": exclusive,
		"user_ids":             saved,
	})
}

func attachChannelAssignedUserCounts(channels []*model.Channel) {
	if len(channels) == 0 {
		return
	}
	ids := make([]int, 0, len(channels))
	for _, ch := range channels {
		if ch != nil && ch.Id > 0 {
			ids = append(ids, ch.Id)
		}
	}
	counts := model.CacheGetChannelAssignedUserCounts(ids)
	for _, ch := range channels {
		if ch != nil {
			ch.AssignedUserCount = counts[ch.Id]
		}
	}
}
