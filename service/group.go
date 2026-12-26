package service

import (
	"math"
	"strings"

	"github.com/QuantumNous/new-api/common"
	"github.com/QuantumNous/new-api/constant"
	"github.com/QuantumNous/new-api/model"
	"github.com/QuantumNous/new-api/setting"
	"github.com/QuantumNous/new-api/setting/ratio_setting"
	"github.com/gin-gonic/gin"
)

func GetUserUsableGroups(userGroup string) map[string]string {
	groupsCopy := setting.GetUserUsableGroupsCopy()
	if userGroup != "" {
		specialSettings, b := ratio_setting.GetGroupRatioSetting().GroupSpecialUsableGroup.Get(userGroup)
		if b {
			// 处理特殊可用分组
			for specialGroup, desc := range specialSettings {
				if after, ok := strings.CutPrefix(specialGroup, "-:"); ok {
					// 移除分组
					groupToRemove := after
					delete(groupsCopy, groupToRemove)
				} else if after, ok := strings.CutPrefix(specialGroup, "+:"); ok {
					// 添加分组
					groupToAdd := after
					groupsCopy[groupToAdd] = desc
				} else {
					// 直接添加分组
					groupsCopy[specialGroup] = desc
				}
			}
		}
		// 如果userGroup不在UserUsableGroups中，返回UserUsableGroups + userGroup。
		// 描述是英文源文本，由 web 控制台翻译；管理员配置的描述原样显示。
		if _, ok := groupsCopy[userGroup]; !ok {
			groupsCopy[userGroup] = "User group"
		}
	}
	return groupsCopy
}

// GetUserUsableGroupsWithUserGrants adds direct per-user grants without removing
// any groups made available by the existing global or user-group rules.
func GetUserUsableGroupsWithUserGrants(userGroup string, userGrants []string) map[string]string {
	groups := GetUserUsableGroups(userGroup)
	for _, group := range userGrants {
		if group != "" && group != "auto" && ratio_setting.ContainsGroupRatio(group) {
			if _, exists := groups[group]; !exists {
				groups[group] = setting.GetUsableGroupDescription(group)
			}
		}
	}
	return groups
}

// GetUserUsableGroupsForUser resolves the existing group rules and direct grants.
func GetUserUsableGroupsForUser(userId int, userGroup string) map[string]string {
	if userId <= 0 {
		return GetUserUsableGroups(userGroup)
	}
	userCache, err := model.GetUserCache(userId)
	if err != nil {
		return GetUserUsableGroups(userGroup)
	}
	return GetUserUsableGroupsWithUserGrants(userGroup, userCache.AllowedGroups)
}

func GroupInUserUsableGroups(userGroup, groupName string) bool {
	_, ok := GetUserUsableGroups(userGroup)[groupName]
	return ok
}

func GroupInUserUsableGroupsForUser(userId int, userGroup, groupName string) bool {
	_, ok := GetUserUsableGroupsForUser(userId, userGroup)[groupName]
	return ok
}

func IsUserSelectableGroup(userGroup, groupName string) bool {
	return IsUserSelectableGroupWithUserGrants(userGroup, groupName, nil)
}

func IsUserSelectableGroupWithUserGrants(userGroup, groupName string, userGrants []string) bool {
	if groupName == "" || groupName == "auto" {
		return false
	}
	_, ok := GetUserUsableGroupsWithUserGrants(userGroup, userGrants)[groupName]
	return ok && ratio_setting.ContainsGroupRatio(groupName)
}

func IsUserSelectableGroupForUser(userId int, userGroup, groupName string) bool {
	if groupName == "" || groupName == "auto" {
		return false
	}
	_, ok := GetUserUsableGroupsForUser(userId, userGroup)[groupName]
	return ok && ratio_setting.ContainsGroupRatio(groupName)
}

// GetUserAutoGroup 根据用户分组获取自动分组设置
func GetUserAutoGroup(userGroup string) []string {
	return GetUserAutoGroupWithUserGrants(userGroup, nil)
}

func GetUserAutoGroupForUser(userId int, userGroup string) []string {
	groups := GetUserUsableGroupsForUser(userId, userGroup)
	return filterAutoGroups(userGroup, groups)
}

func filterAutoGroups(userGroup string, usableGroups map[string]string) []string {
	autoGroups := make([]string, 0)
	seen := make(map[string]struct{})
	for _, group := range setting.GetAutoGroups() {
		if group == "" || group == "auto" || !ratio_setting.ContainsGroupRatio(group) {
			continue
		}
		if _, ok := usableGroups[group]; !ok {
			continue
		}
		if _, ok := seen[group]; ok {
			continue
		}
		seen[group] = struct{}{}
		autoGroups = append(autoGroups, group)
	}
	return autoGroups
}

func GetUserAutoGroupWithUserGrants(userGroup string, userGrants []string) []string {
	return filterAutoGroups(userGroup, GetUserUsableGroupsWithUserGrants(userGroup, userGrants))
}

// FilterUserTokenAutoGroups applies current permissions before the current
// per-token limit. It intentionally does not fall back to the global Auto list.
func FilterUserTokenAutoGroups(userGroup string, groups []string) []string {
	return FilterUserTokenAutoGroupsWithUserGrants(userGroup, groups, nil)
}

func FilterUserTokenAutoGroupsWithUserGrants(userGroup string, groups, userGrants []string) []string {
	maxCount := setting.GetMaxTokenAutoGroups()
	filtered := make([]string, 0, min(len(groups), maxCount))
	seen := make(map[string]struct{})
	for _, group := range groups {
		if !IsUserSelectableGroupWithUserGrants(userGroup, group, userGrants) {
			continue
		}
		if _, ok := seen[group]; ok {
			continue
		}
		seen[group] = struct{}{}
		filtered = append(filtered, group)
		if len(filtered) == maxCount {
			break
		}
	}
	return filtered
}

// GetRequestAutoGroups resolves the ordered Auto groups for the current token.
// The absence of the context value means that the token inherits the complete
// global Auto list; a present (even empty) value is an explicit token snapshot.
func getCachedUserAllowedGroups(userId int) []string {
	if userId <= 0 {
		return nil
	}
	userCache, err := model.GetUserCache(userId)
	if err != nil {
		return nil
	}
	return userCache.AllowedGroups
}

func GetRequestAutoGroups(c *gin.Context, userGroup string) []string {
	value, ok := common.GetContextKey(c, constant.ContextKeyTokenAutoGroups)
	userGrants := getCachedUserAllowedGroups(c.GetInt("id"))
	if !ok {
		return GetUserAutoGroupWithUserGrants(userGroup, userGrants)
	}
	groups, ok := value.([]string)
	if !ok {
		return []string{}
	}
	return FilterUserTokenAutoGroupsWithUserGrants(userGroup, groups, userGrants)
}

// GetGroupsEnabledModels 按 groups 顺序获取各分组启用的模型并去重
func GetGroupsEnabledModels(groups []string) []string {
	seen := make(map[string]struct{})
	models := make([]string, 0)
	for _, group := range groups {
		for _, modelName := range model.GetGroupEnabledModels(group) {
			if _, ok := seen[modelName]; !ok {
				seen[modelName] = struct{}{}
				models = append(models, modelName)
			}
		}
	}
	return models
}

// GetUserGroupRatio 获取用户使用某个分组的倍率
// userGroup 用户分组
// group 需要获取倍率的分组
func GetUserGroupRatio(userGroup, group string) float64 {
	ratio, ok := ratio_setting.GetGroupGroupRatio(userGroup, group)
	if ok {
		return ratio
	}
	return ratio_setting.GetGroupRatio(group)
}

// GetUserGroupDefaultRatio returns the inherited ratio before any per-user,
// per-billing-group override. The legacy user-wide ratio takes precedence over
// the primary-user-group rule, matching request billing behavior.
func GetUserGroupDefaultRatio(userGroup, group string, userPriceRatio float64) float64 {
	if userPriceRatio > 0 && !math.IsNaN(userPriceRatio) && !math.IsInf(userPriceRatio, 0) {
		return userPriceRatio
	}
	return GetUserGroupRatio(userGroup, group)
}

// GetUserGroupEffectiveRatio returns the ratio used for a user's billing group.
// A per-user, per-group override wins over the legacy user-wide ratio and the
// inherited group rules.
func GetUserGroupEffectiveRatio(userGroup, group string, userPriceRatio, userGroupRatio float64) float64 {
	if userGroupRatio > 0 && !math.IsNaN(userGroupRatio) && !math.IsInf(userGroupRatio, 0) {
		return userGroupRatio
	}
	return GetUserGroupDefaultRatio(userGroup, group, userPriceRatio)
}
