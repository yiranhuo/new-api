package model

import (
	"slices"
	"strings"
	"sync"

	"github.com/QuantumNous/new-api/common"
	"gorm.io/gorm"
)

// UserChannelRoute binds a user to a specific channel for user-level account routing.
// When a user has one or more rows in this table, channel selection intersects the
// requested group/model candidates with the user's assigned channels.
type UserChannelRoute struct {
	Id        int   `json:"id" gorm:"primaryKey"`
	UserId    int   `json:"user_id" gorm:"not null;uniqueIndex:idx_user_channel_route_pair;index"`
	ChannelId int   `json:"channel_id" gorm:"not null;uniqueIndex:idx_user_channel_route_pair;index"`
	CreatedAt int64 `json:"created_at" gorm:"autoCreateTime"`
}

func (UserChannelRoute) TableName() string {
	return "user_channel_routes"
}

var (
	userChannelRouteMu     sync.RWMutex
	userToChannelRouteIDs  = make(map[int][]int)
	channelToUserRouteIDs  = make(map[int][]int)
	userChannelRouteLoaded bool
)

// InitUserChannelRouteCache reloads all user-to-channel routing rows into memory.
func InitUserChannelRouteCache() error {
	if DB == nil {
		return nil
	}
	if !DB.Migrator().HasTable(&UserChannelRoute{}) {
		rebuildUserChannelRouteCache(nil)
		return nil
	}
	var rows []UserChannelRoute
	if err := DB.Order("user_id ASC, channel_id ASC").Find(&rows).Error; err != nil {
		common.SysError(common.LogText("failed to load user_channel_routes: %s", err.Error()))
		return err
	}
	rebuildUserChannelRouteCache(rows)
	return nil
}

func rebuildUserChannelRouteCache(rows []UserChannelRoute) {
	u2c := make(map[int][]int)
	c2u := make(map[int][]int)
	for _, row := range rows {
		if row.UserId <= 0 || row.ChannelId <= 0 {
			continue
		}
		u2c[row.UserId] = append(u2c[row.UserId], row.ChannelId)
		c2u[row.ChannelId] = append(c2u[row.ChannelId], row.UserId)
	}
	for uid := range u2c {
		slices.Sort(u2c[uid])
		u2c[uid] = slices.Compact(u2c[uid])
	}
	for cid := range c2u {
		slices.Sort(c2u[cid])
		c2u[cid] = slices.Compact(c2u[cid])
	}

	userChannelRouteMu.Lock()
	userToChannelRouteIDs = u2c
	channelToUserRouteIDs = c2u
	userChannelRouteLoaded = true
	userChannelRouteMu.Unlock()
}

func ensureUserChannelRouteCacheLoaded() {
	if DB == nil {
		return
	}
	userChannelRouteMu.RLock()
	loaded := userChannelRouteLoaded
	userChannelRouteMu.RUnlock()
	if loaded {
		return
	}
	_ = InitUserChannelRouteCache()
}

// ClearUserChannelRouteCache resets the in-memory route maps (primarily for tests).
func ClearUserChannelRouteCache() {
	userChannelRouteMu.Lock()
	userToChannelRouteIDs = make(map[int][]int)
	channelToUserRouteIDs = make(map[int][]int)
	userChannelRouteLoaded = false
	userChannelRouteMu.Unlock()
}

// CacheGetUserAllowedChannelIDs returns a copy of channel IDs assigned to userId.
// Returns nil when the user has no explicit channel routing configured.
func CacheGetUserAllowedChannelIDs(userId int) []int {
	if userId <= 0 {
		return nil
	}
	ensureUserChannelRouteCacheLoaded()

	userChannelRouteMu.RLock()
	ids := userToChannelRouteIDs[userId]
	userChannelRouteMu.RUnlock()
	if len(ids) == 0 {
		return nil
	}
	out := make([]int, len(ids))
	copy(out, ids)
	return out
}

// CacheGetChannelAssignedUserIDs returns a copy of user IDs assigned to channelId.
func CacheGetChannelAssignedUserIDs(channelId int) []int {
	if channelId <= 0 {
		return nil
	}
	ensureUserChannelRouteCacheLoaded()

	userChannelRouteMu.RLock()
	ids := channelToUserRouteIDs[channelId]
	userChannelRouteMu.RUnlock()
	if len(ids) == 0 {
		return nil
	}
	out := make([]int, len(ids))
	copy(out, ids)
	return out
}

// CacheGetUserChannelRouteCounts returns assigned channel counts for the given user IDs.
func CacheGetUserChannelRouteCounts(userIDs []int) map[int]int {
	counts := make(map[int]int, len(userIDs))
	if len(userIDs) == 0 {
		return counts
	}
	ensureUserChannelRouteCacheLoaded()
	userChannelRouteMu.RLock()
	for _, uid := range userIDs {
		if n := len(userToChannelRouteIDs[uid]); n > 0 {
			counts[uid] = n
		}
	}
	userChannelRouteMu.RUnlock()
	return counts
}

// CacheGetChannelAssignedUserCounts returns assigned user counts for the given channel IDs.
func CacheGetChannelAssignedUserCounts(channelIDs []int) map[int]int {
	counts := make(map[int]int, len(channelIDs))
	if len(channelIDs) == 0 {
		return counts
	}
	ensureUserChannelRouteCacheLoaded()
	userChannelRouteMu.RLock()
	for _, cid := range channelIDs {
		if n := len(channelToUserRouteIDs[cid]); n > 0 {
			counts[cid] = n
		}
	}
	userChannelRouteMu.RUnlock()
	return counts
}

// IsChannelExclusiveUsersOnly checks whether ch is restricted to explicitly
// assigned users. Uses a fast substring guard so channels without the setting
// avoid JSON deserialization on the routing hot path.
func IsChannelExclusiveUsersOnly(ch *Channel) bool {
	if ch == nil || ch.OtherSettings == "" || !strings.Contains(ch.OtherSettings, "exclusive_users_only") {
		return false
	}
	return ch.GetOtherSettings().ExclusiveUsersOnly
}

func normalizePositiveIDs(ids []int) []int {
	if len(ids) == 0 {
		return nil
	}
	normalized := make([]int, 0, len(ids))
	for _, id := range ids {
		if id > 0 {
			normalized = append(normalized, id)
		}
	}
	slices.Sort(normalized)
	return slices.Compact(normalized)
}

// ReplaceUserChannelRoutes atomically replaces all assigned channels for userId.
func ReplaceUserChannelRoutes(userId int, channelIDs []int) error {
	if userId <= 0 || DB == nil {
		return nil
	}
	cleanIDs := normalizePositiveIDs(channelIDs)
	err := DB.Transaction(func(tx *gorm.DB) error {
		if err := tx.Where("user_id = ?", userId).Delete(&UserChannelRoute{}).Error; err != nil {
			return err
		}
		if len(cleanIDs) == 0 {
			return nil
		}
		var existingChannelIDs []int
		if err := tx.Model(&Channel{}).Where("id IN ?", cleanIDs).Pluck("id", &existingChannelIDs).Error; err != nil {
			return err
		}
		existingChannelIDs = normalizePositiveIDs(existingChannelIDs)
		if len(existingChannelIDs) == 0 {
			return nil
		}
		rows := make([]UserChannelRoute, 0, len(existingChannelIDs))
		for _, cid := range existingChannelIDs {
			rows = append(rows, UserChannelRoute{
				UserId:    userId,
				ChannelId: cid,
			})
		}
		return tx.Create(&rows).Error
	})
	if err != nil {
		return err
	}
	_ = InitUserChannelRouteCache()
	return nil
}

// ReplaceChannelUserRoutes atomically replaces all assigned users for channelId.
func ReplaceChannelUserRoutes(channelId int, userIDs []int) error {
	if channelId <= 0 || DB == nil {
		return nil
	}
	cleanIDs := normalizePositiveIDs(userIDs)
	err := DB.Transaction(func(tx *gorm.DB) error {
		if err := tx.Where("channel_id = ?", channelId).Delete(&UserChannelRoute{}).Error; err != nil {
			return err
		}
		if len(cleanIDs) == 0 {
			return nil
		}
		var existingUserIDs []int
		if err := tx.Model(&User{}).Where("id IN ?", cleanIDs).Pluck("id", &existingUserIDs).Error; err != nil {
			return err
		}
		existingUserIDs = normalizePositiveIDs(existingUserIDs)
		if len(existingUserIDs) == 0 {
			return nil
		}
		rows := make([]UserChannelRoute, 0, len(existingUserIDs))
		for _, uid := range existingUserIDs {
			rows = append(rows, UserChannelRoute{
				UserId:    uid,
				ChannelId: channelId,
			})
		}
		return tx.Create(&rows).Error
	})
	if err != nil {
		return err
	}
	_ = InitUserChannelRouteCache()
	return nil
}

// DeleteUserChannelRoutesByUser removes all routes referencing userId.
func DeleteUserChannelRoutesByUser(userId int) error {
	if userId <= 0 || DB == nil || !DB.Migrator().HasTable(&UserChannelRoute{}) {
		return nil
	}
	if err := DB.Where("user_id = ?", userId).Delete(&UserChannelRoute{}).Error; err != nil {
		return err
	}
	_ = InitUserChannelRouteCache()
	return nil
}

// DeleteUserChannelRoutesByChannel removes all routes referencing channelId.
func DeleteUserChannelRoutesByChannel(channelId int) error {
	if channelId <= 0 || DB == nil || !DB.Migrator().HasTable(&UserChannelRoute{}) {
		return nil
	}
	if err := DB.Where("channel_id = ?", channelId).Delete(&UserChannelRoute{}).Error; err != nil {
		return err
	}
	_ = InitUserChannelRouteCache()
	return nil
}
