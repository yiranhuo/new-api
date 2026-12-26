package model

import (
	"errors"
	"math"
	"sort"
	"sync"
	"time"

	"github.com/QuantumNous/new-api/common"
	"gorm.io/gorm"
)

// UserGroupRate stores a per-user price ratio override for a specific pricing
// group (the same concept as ikun2api's user_group_rate_multipliers table).
// When a row exists with a positive RateMultiplier, it replaces the group's
// default ratio for that user across billing, pricing and log generation.
// A missing row (or a NULL RateMultiplier) means "use the group default".
type UserGroupRate struct {
	Id             int      `json:"id" gorm:"primaryKey"`
	UserId         int      `json:"user_id" gorm:"not null;uniqueIndex:idx_user_group_rate_pair;index"`
	GroupName      string   `json:"group" gorm:"column:group_name;type:varchar(64);not null;uniqueIndex:idx_user_group_rate_pair;index"`
	RateMultiplier *float64 `json:"rate_multiplier" gorm:"type:decimal(20,9)"`
	CreatedAt      int64    `json:"created_at" gorm:"autoCreateTime"`
	UpdatedAt      int64    `json:"updated_at" gorm:"autoUpdateTime"`
}

func (UserGroupRate) TableName() string {
	return "user_group_rate_multipliers"
}

type userGroupRateKey struct {
	userId int
	group  string
}

var (
	userGroupRateMu     sync.RWMutex
	userGroupRateCache  = make(map[userGroupRateKey]float64)
	userGroupRateLoaded bool
)

// InitUserGroupRateCache reloads all user×group rate overrides into memory.
func InitUserGroupRateCache() error {
	if DB == nil {
		return nil
	}
	if !DB.Migrator().HasTable(&UserGroupRate{}) {
		rebuildUserGroupRateCache(nil)
		return nil
	}
	var rows []UserGroupRate
	if err := DB.Find(&rows).Error; err != nil {
		common.SysError(common.LogText("failed to load user_group_rate_multipliers: %s", err.Error()))
		return err
	}
	rebuildUserGroupRateCache(rows)
	return nil
}

func rebuildUserGroupRateCache(rows []UserGroupRate) {
	cache := make(map[userGroupRateKey]float64)
	for _, row := range rows {
		if row.UserId <= 0 || row.GroupName == "" || row.RateMultiplier == nil {
			continue
		}
		v := *row.RateMultiplier
		if v <= 0 || math.IsNaN(v) || math.IsInf(v, 0) {
			continue
		}
		cache[userGroupRateKey{userId: row.UserId, group: row.GroupName}] = v
	}
	userGroupRateMu.Lock()
	userGroupRateCache = cache
	userGroupRateLoaded = true
	userGroupRateMu.Unlock()
}

func ensureUserGroupRateCacheLoaded() {
	userGroupRateMu.RLock()
	loaded := userGroupRateLoaded
	userGroupRateMu.RUnlock()
	if loaded {
		return
	}
	_ = InitUserGroupRateCache()
}

// ClearUserGroupRateCache drops the in-memory snapshot (tests / cold start).
func ClearUserGroupRateCache() {
	userGroupRateMu.Lock()
	userGroupRateCache = make(map[userGroupRateKey]float64)
	userGroupRateLoaded = false
	userGroupRateMu.Unlock()
}

// CacheGetUserGroupRate returns the user×group override for (userId, group).
// Returns 0 when no override is configured (caller falls back to defaults).
func CacheGetUserGroupRate(userId int, group string) float64 {
	if userId <= 0 || group == "" {
		return 0
	}
	ensureUserGroupRateCacheLoaded()
	userGroupRateMu.RLock()
	v := userGroupRateCache[userGroupRateKey{userId: userId, group: group}]
	userGroupRateMu.RUnlock()
	if v <= 0 || math.IsNaN(v) || math.IsInf(v, 0) {
		return 0
	}
	return v
}

// CacheGetUserGroupRateEntries returns a copy of all overrides for one group
// (used by the admin listing endpoint).
func CacheGetUserGroupRateEntries(group string) map[int]float64 {
	if group == "" {
		return map[int]float64{}
	}
	ensureUserGroupRateCacheLoaded()
	userGroupRateMu.RLock()
	out := make(map[int]float64)
	for k, v := range userGroupRateCache {
		if k.group == group {
			out[k.userId] = v
		}
	}
	userGroupRateMu.RUnlock()
	return out
}

// CacheGetUserGroupRates returns a copy of all positive per-group overrides for a user.
func CacheGetUserGroupRates(userId int) map[string]float64 {
	if userId <= 0 {
		return map[string]float64{}
	}
	ensureUserGroupRateCacheLoaded()
	userGroupRateMu.RLock()
	out := make(map[string]float64)
	for key, value := range userGroupRateCache {
		if key.userId == userId && value > 0 && !math.IsNaN(value) && !math.IsInf(value, 0) {
			out[key.group] = value
		}
	}
	userGroupRateMu.RUnlock()
	return out
}

// ReplaceUserGroupRatesForUser replaces all per-group overrides for one user.
func ReplaceUserGroupRatesForUser(userId int, rates map[string]*float64) error {
	if userId <= 0 || DB == nil || !DB.Migrator().HasTable(&UserGroupRate{}) {
		return nil
	}
	err := DB.Transaction(func(tx *gorm.DB) error {
		return ReplaceUserGroupRatesForUserTx(tx, userId, rates)
	})
	if err != nil {
		return err
	}
	return InitUserGroupRateCache()
}

func ReplaceUserGroupRatesForUserTx(tx *gorm.DB, userId int, rates map[string]*float64) error {
	if tx == nil || userId <= 0 {
		return nil
	}
	if err := tx.Where("user_id = ?", userId).Delete(&UserGroupRate{}).Error; err != nil {
		return err
	}
	rows := make([]UserGroupRate, 0, len(rates))
	for group, rate := range rates {
		if group == "" || rate == nil {
			continue
		}
		if *rate <= 0 || math.IsNaN(*rate) || math.IsInf(*rate, 0) {
			return errors.New("user group rate must be a finite number greater than 0: " + group)
		}
		value := *rate
		rows = append(rows, UserGroupRate{UserId: userId, GroupName: group, RateMultiplier: &value})
	}
	if len(rows) == 0 {
		return nil
	}
	return tx.Create(&rows).Error
}

// UserGroupRateInput is one entry in a batch upsert for a group.
type UserGroupRateInput struct {
	UserId         int     `json:"user_id"`
	RateMultiplier float64 `json:"rate_multiplier"`
}

// ReplaceUserGroupRates sets the full list of overrides for one group.
// Users previously configured for the group but absent from entries are removed.
// Entries with RateMultiplier <= 0 are rejected by the caller; here they are skipped.
func ReplaceUserGroupRates(group string, entries []UserGroupRateInput) error {
	if group == "" {
		return nil
	}
	if !DB.Migrator().HasTable(&UserGroupRate{}) {
		return nil
	}
	normalized := make([]UserGroupRate, 0, len(entries))
	seen := make(map[int]struct{}, len(entries))
	for _, e := range entries {
		if e.UserId <= 0 {
			continue
		}
		if _, dup := seen[e.UserId]; dup {
			continue
		}
		if e.RateMultiplier <= 0 || math.IsNaN(e.RateMultiplier) || math.IsInf(e.RateMultiplier, 0) {
			continue
		}
		seen[e.UserId] = struct{}{}
		v := e.RateMultiplier
		normalized = append(normalized, UserGroupRate{
			UserId:         e.UserId,
			GroupName:      group,
			RateMultiplier: &v,
		})
	}
	err := DB.Transaction(func(tx *gorm.DB) error {
		if len(normalized) == 0 {
			if err := tx.Where("group_name = ?", group).Delete(&UserGroupRate{}).Error; err != nil {
				return err
			}
		} else {
			userIDs := make([]int, 0, len(normalized))
			for _, n := range normalized {
				userIDs = append(userIDs, n.UserId)
			}
			if err := tx.Where("group_name = ? AND user_id NOT IN ?", group, userIDs).Delete(&UserGroupRate{}).Error; err != nil {
				return err
			}
			for i := range normalized {
				row := normalized[i]
				var existing UserGroupRate
				err := tx.Where("group_name = ? AND user_id = ?", group, row.UserId).Take(&existing).Error
				if err == nil {
					row.Id = existing.Id
					row.CreatedAt = existing.CreatedAt
					if err := tx.Model(&existing).Updates(map[string]any{
						"rate_multiplier": row.RateMultiplier,
						"updated_at":      time.Now().Unix(),
					}).Error; err != nil {
						return err
					}
					continue
				}
				if err != gorm.ErrRecordNotFound {
					return err
				}
				if err := tx.Create(&row).Error; err != nil {
					return err
				}
			}
		}
		return nil
	})
	if err != nil {
		return err
	}
	return InitUserGroupRateCache()
}

// DeleteUserGroupRateByUser removes all overrides belonging to a user.
func DeleteUserGroupRateByUser(userId int) error {
	if userId <= 0 || DB == nil || !DB.Migrator().HasTable(&UserGroupRate{}) {
		return nil
	}
	if err := DB.Where("user_id = ?", userId).Delete(&UserGroupRate{}).Error; err != nil {
		return err
	}
	return InitUserGroupRateCache()
}

// GroupUserRateRow is the admin-facing view of one override.
type GroupUserRateRow struct {
	UserId         int     `json:"user_id"`
	Username       string  `json:"username"`
	DisplayName    string  `json:"display_name"`
	Email          string  `json:"email"`
	Group          string  `json:"group"`
	Status         int     `json:"status"`
	Remark         string  `json:"remark"`
	RateMultiplier float64 `json:"rate_multiplier"`
}

// ListUserGroupRateRows returns all override rows for a group joined with user info.
func ListUserGroupRateRows(group string) ([]GroupUserRateRow, error) {
	if group == "" {
		return []GroupUserRateRow{}, nil
	}
	rates := CacheGetUserGroupRateEntries(group)
	if len(rates) == 0 {
		return []GroupUserRateRow{}, nil
	}
	userIDs := make([]int, 0, len(rates))
	for id := range rates {
		userIDs = append(userIDs, id)
	}
	sort.Ints(userIDs)
	var users []User
	if err := DB.Select([]string{"id", "username", "display_name", "email", "group", "status", "remark"}).Where("id IN ?", userIDs).Find(&users).Error; err != nil {
		return nil, err
	}
	byID := make(map[int]User, len(users))
	for _, u := range users {
		byID[u.Id] = u
	}
	rows := make([]GroupUserRateRow, 0, len(userIDs))
	for _, id := range userIDs {
		row := GroupUserRateRow{UserId: id, RateMultiplier: rates[id]}
		if u, ok := byID[id]; ok {
			row.Username = u.Username
			row.DisplayName = u.DisplayName
			row.Email = u.Email
			row.Group = u.Group
			row.Status = u.Status
			row.Remark = u.Remark
		}
		rows = append(rows, row)
	}
	return rows, nil
}
