package model

import (
	"math"
	"sync"
	"time"

	"github.com/QuantumNous/new-api/common"
)

const userPriceRatioCacheTTL = 60 * time.Second

type cachedUserPriceRatio struct {
	ratio     float64
	expiresAt time.Time
}

var (
	userPriceRatioCacheMu sync.RWMutex
	userPriceRatioCache   = make(map[int]cachedUserPriceRatio)
)

// CacheGetUserPriceRatio returns a user's configured price ratio override (0 = unset).
// It uses a lightweight in-process TTL cache instead of extending UserBase in Redis,
// because common.RedisHGetObj does not deserialize float fields and UserBase participates
// in auth MAC validation.
func CacheGetUserPriceRatio(userId int) (float64, error) {
	if userId <= 0 || DB == nil {
		return 0, nil
	}

	now := time.Now()
	if common.MemoryCacheEnabled {
		userPriceRatioCacheMu.RLock()
		entry, ok := userPriceRatioCache[userId]
		userPriceRatioCacheMu.RUnlock()
		if ok && now.Before(entry.expiresAt) {
			return entry.ratio, nil
		}
	}

	var result struct {
		PriceRatio float64 `gorm:"column:price_ratio"`
	}
	if err := DB.Model(&User{}).Select("price_ratio").Where("id = ?", userId).Take(&result).Error; err != nil {
		return 0, err
	}

	ratio := result.PriceRatio
	if ratio <= 0 || math.IsNaN(ratio) || math.IsInf(ratio, 0) {
		ratio = 0
	}

	if common.MemoryCacheEnabled {
		userPriceRatioCacheMu.Lock()
		userPriceRatioCache[userId] = cachedUserPriceRatio{
			ratio:     ratio,
			expiresAt: now.Add(userPriceRatioCacheTTL),
		}
		userPriceRatioCacheMu.Unlock()
	}

	return ratio, nil
}

// InvalidateUserPriceRatioCache evicts one user's cached price ratio after an update.
func InvalidateUserPriceRatioCache(userId int) {
	if userId <= 0 {
		return
	}
	userPriceRatioCacheMu.Lock()
	delete(userPriceRatioCache, userId)
	userPriceRatioCacheMu.Unlock()
}

// ClearUserPriceRatioCache clears the entire in-process price ratio cache (primarily for tests).
func ClearUserPriceRatioCache() {
	userPriceRatioCacheMu.Lock()
	clear(userPriceRatioCache)
	userPriceRatioCacheMu.Unlock()
}
