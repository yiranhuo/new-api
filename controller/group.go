package controller

import (
	"net/http"
	"sort"

	"github.com/QuantumNous/new-api/model"
	"github.com/QuantumNous/new-api/service"
	"github.com/QuantumNous/new-api/setting"
	"github.com/QuantumNous/new-api/setting/ratio_setting"

	"github.com/gin-gonic/gin"
)

func GetGroups(c *gin.Context) {
	configuredGroups := ratio_setting.GetGroupRatioCopy()
	groupNames := make([]string, 0, len(configuredGroups))
	inheritedGroups := make(map[string][]string, len(configuredGroups))
	for groupName := range configuredGroups {
		groupNames = append(groupNames, groupName)
		inheritedGroups[groupName] = make([]string, 0)
		for inheritedGroup := range service.GetUserUsableGroups(groupName) {
			if inheritedGroup == "auto" {
				continue
			}
			if _, exists := configuredGroups[inheritedGroup]; exists {
				inheritedGroups[groupName] = append(inheritedGroups[groupName], inheritedGroup)
			}
		}
		sort.Strings(inheritedGroups[groupName])
	}
	sort.Strings(groupNames)
	c.JSON(http.StatusOK, gin.H{
		"success":          true,
		"message":          "",
		"data":             groupNames,
		"inherited_groups": inheritedGroups,
	})
}

func GetUserGroups(c *gin.Context) {
	usableGroups := make(map[string]map[string]any)
	userGroup := ""
	// /api/user/groups is public, so anonymous requests have no user id and use the public groups
	if userId := c.GetInt("id"); userId > 0 {
		userGroup, _ = model.GetUserGroup(userId, false)
	}
	userUsableGroups := service.GetUserUsableGroupsForUser(c.GetInt("id"), userGroup)
	for groupName, _ := range ratio_setting.GetGroupRatioCopy() {
		// UserUsableGroups contains the groups that the user can use
		if desc, ok := userUsableGroups[groupName]; ok {
			ratio := service.GetUserGroupRatio(userGroup, groupName)
			if userId := c.GetInt("id"); userId > 0 {
				userPriceRatio, _ := model.CacheGetUserPriceRatio(userId)
				ratio = service.GetUserGroupEffectiveRatio(
					userGroup,
					groupName,
					userPriceRatio,
					model.CacheGetUserGroupRate(userId, groupName),
				)
			}
			usableGroups[groupName] = map[string]any{
				"ratio": ratio,
				"desc":  desc,
			}
		}
	}
	if _, ok := userUsableGroups["auto"]; ok {
		usableGroups["auto"] = map[string]any{
			"ratio": "auto",
			"desc":  setting.GetUsableGroupDescription("auto"),
		}
	}
	c.JSON(http.StatusOK, gin.H{
		"success": true,
		"message": "",
		"data":    usableGroups,
	})
}
