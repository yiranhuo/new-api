package model

import (
	"sort"

	"github.com/QuantumNous/new-api/common"
	"gorm.io/gorm"
)

// UserGroupAccess records a group granted directly to one user.
// Groups remain unavailable to other users unless a global rule grants them.
type UserGroupAccess struct {
	Id        int    `json:"id" gorm:"primaryKey"`
	UserId    int    `json:"user_id" gorm:"not null;uniqueIndex:idx_user_group_access_pair"`
	GroupName string `json:"group" gorm:"type:varchar(64);not null;uniqueIndex:idx_user_group_access_pair"`
	CreatedAt int64  `json:"created_at" gorm:"autoCreateTime"`
}

func (UserGroupAccess) TableName() string {
	return "user_group_access"
}

// CacheGetUserAllowedGroups loads a user's direct grants for a user-cache fill.
// The signed user cache is the request-time cache, so this DB read only occurs
// when that snapshot is created or refreshed.
func CacheGetUserAllowedGroups(userId int) []string {
	if userId <= 0 || DB == nil || !DB.Migrator().HasTable(&UserGroupAccess{}) {
		return nil
	}
	var groups []string
	if err := DB.Model(&UserGroupAccess{}).Where("user_id = ?", userId).Order("group_name").Pluck("group_name", &groups).Error; err != nil {
		common.SysError(common.LogText("failed to load direct user group grants for user %d: %s", userId, err.Error()))
		return nil
	}
	return groups
}

func ReplaceUserAllowedGroups(userId int, groups []string) error {
	if userId <= 0 || DB == nil || !DB.Migrator().HasTable(&UserGroupAccess{}) {
		return nil
	}
	return DB.Transaction(func(tx *gorm.DB) error {
		return ReplaceUserAllowedGroupsTx(tx, userId, groups)
	})
}

func ReplaceUserAllowedGroupsTx(tx *gorm.DB, userId int, groups []string) error {
	if tx == nil || userId <= 0 {
		return nil
	}
	if err := tx.Where("user_id = ?", userId).Delete(&UserGroupAccess{}).Error; err != nil {
		return err
	}
	seen := make(map[string]struct{}, len(groups))
	rows := make([]UserGroupAccess, 0, len(groups))
	for _, group := range groups {
		if group == "" || group == "auto" {
			continue
		}
		if _, exists := seen[group]; exists {
			continue
		}
		seen[group] = struct{}{}
		rows = append(rows, UserGroupAccess{UserId: userId, GroupName: group})
	}
	if len(rows) == 0 {
		return nil
	}
	sort.Slice(rows, func(i, j int) bool { return rows[i].GroupName < rows[j].GroupName })
	return tx.Create(&rows).Error
}

func DeleteUserAllowedGroupsByUser(userId int) error {
	if userId <= 0 || DB == nil || !DB.Migrator().HasTable(&UserGroupAccess{}) {
		return nil
	}
	return DB.Where("user_id = ?", userId).Delete(&UserGroupAccess{}).Error
}

func sameUserGroupNames(left, right []string) bool {
	leftSet := make(map[string]struct{}, len(left))
	for _, group := range left {
		leftSet[group] = struct{}{}
	}
	rightSet := make(map[string]struct{}, len(right))
	for _, group := range right {
		rightSet[group] = struct{}{}
	}
	if len(leftSet) != len(rightSet) {
		return false
	}
	for group := range leftSet {
		if _, ok := rightSet[group]; !ok {
			return false
		}
	}
	return true
}
