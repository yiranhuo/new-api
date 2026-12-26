package model

import (
	"testing"

	"github.com/QuantumNous/new-api/common"
	"github.com/glebarez/sqlite"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"gorm.io/gorm"
)

func TestReplaceUserAllowedGroupsUpdatesOnlyTargetUsersCache(t *testing.T) {
	db, err := gorm.Open(sqlite.Open(":memory:"), &gorm.Config{})
	require.NoError(t, err)
	sqlDB, err := db.DB()
	require.NoError(t, err)
	sqlDB.SetMaxOpenConns(1)
	t.Cleanup(func() { _ = sqlDB.Close() })

	oldDB := DB
	oldRedis := common.RedisEnabled
	DB = db
	common.RedisEnabled = false
	t.Cleanup(func() {
		DB = oldDB
		common.RedisEnabled = oldRedis
	})

	require.NoError(t, db.AutoMigrate(&User{}, &UserGroupAccess{}))
	users := []User{
		{Id: 11, Username: "group-access-11", Password: "x", Group: "default", AuthVersion: 1, AffCode: "group-access-a"},
		{Id: 12, Username: "group-access-12", Password: "x", Group: "default", AuthVersion: 1, AffCode: "group-access-b"},
	}
	for i := range users {
		require.NoError(t, db.Create(&users[i]).Error)
	}
	require.NoError(t, db.Create(&UserGroupAccess{UserId: 11, GroupName: "default"}).Error)
	require.NoError(t, db.Create(&UserGroupAccess{UserId: 12, GroupName: "vip"}).Error)

	require.NoError(t, ReplaceUserAllowedGroups(11, []string{"vip", "vip", "internal"}))
	assert.Equal(t, []string{"internal", "vip"}, CacheGetUserAllowedGroups(11))
	assert.Equal(t, []string{"vip"}, CacheGetUserAllowedGroups(12))
	userCache, err := GetUserCache(11)
	require.NoError(t, err)
	assert.Equal(t, []string{"internal", "vip"}, userCache.AllowedGroups)

	require.NoError(t, ReplaceUserAllowedGroups(11, nil))
	assert.Empty(t, CacheGetUserAllowedGroups(11))
	assert.Equal(t, []string{"vip"}, CacheGetUserAllowedGroups(12))
}

func TestUserEditWithTxStoresGroupGrantsAndRatesTogether(t *testing.T) {
	db, err := gorm.Open(sqlite.Open(":memory:"), &gorm.Config{})
	require.NoError(t, err)
	sqlDB, err := db.DB()
	require.NoError(t, err)
	sqlDB.SetMaxOpenConns(1)
	t.Cleanup(func() { _ = sqlDB.Close() })

	oldDB := DB
	DB = db
	t.Cleanup(func() {
		DB = oldDB
		ClearUserGroupRateCache()
	})

	require.NoError(t, db.AutoMigrate(&User{}, &UserGroupAccess{}, &UserGroupRate{}))
	user := User{
		Username: "editor@example.test", DisplayName: "Editor", Password: "x", Role: common.RoleCommonUser,
		Status: common.UserStatusEnabled, Group: "default", AuthVersion: 1, AffCode: "editor-aff",
	}
	require.NoError(t, db.Create(&user).Error)
	rate := 0.75
	user.AllowedGroups = []string{"private-models"}
	user.AllowedGroupsSet = true
	user.GroupRatesSet = true
	user.GroupRatesUpdate = map[string]*float64{"private-models": &rate}

	require.NoError(t, db.Transaction(func(tx *gorm.DB) error {
		return user.EditWithTx(tx, false)
	}))
	assert.Greater(t, user.AuthVersion, int64(1))
	var accessCount int64
	require.NoError(t, db.Model(&UserGroupAccess{}).Where("user_id = ? AND group_name = ?", user.Id, "private-models").Count(&accessCount).Error)
	assert.EqualValues(t, 1, accessCount)
	var rateRow UserGroupRate
	require.NoError(t, db.Where("user_id = ? AND group_name = ?", user.Id, "private-models").Take(&rateRow).Error)
	require.NotNil(t, rateRow.RateMultiplier)
	assert.InDelta(t, 0.75, *rateRow.RateMultiplier, 1e-9)
}

func TestUserEditWithoutGroupFieldsPreservesExistingAccessAndRates(t *testing.T) {
	db, err := gorm.Open(sqlite.Open(":memory:"), &gorm.Config{})
	require.NoError(t, err)
	sqlDB, err := db.DB()
	require.NoError(t, err)
	sqlDB.SetMaxOpenConns(1)
	t.Cleanup(func() { _ = sqlDB.Close() })

	oldDB := DB
	DB = db
	t.Cleanup(func() { DB = oldDB })
	require.NoError(t, db.AutoMigrate(&User{}, &UserGroupAccess{}, &UserGroupRate{}))

	user := User{
		Username: "legacy-editor@example.test", DisplayName: "Legacy editor", Password: "x",
		Role: common.RoleCommonUser, Status: common.UserStatusEnabled, Group: "default",
		AuthVersion: 1, AffCode: "legacy-editor-aff",
	}
	require.NoError(t, db.Create(&user).Error)
	rate := 1.25
	require.NoError(t, db.Create(&UserGroupAccess{UserId: user.Id, GroupName: "private-models"}).Error)
	require.NoError(t, db.Create(&UserGroupRate{UserId: user.Id, GroupName: "private-models", RateMultiplier: &rate}).Error)

	updated := User{
		Id: user.Id, Username: user.Username, DisplayName: "Updated by an older client",
		Group: user.Group, PriceRatio: user.PriceRatio,
	}
	require.NoError(t, db.Transaction(func(tx *gorm.DB) error {
		return updated.EditWithTx(tx, false)
	}))

	var accessCount, rateCount int64
	require.NoError(t, db.Model(&UserGroupAccess{}).Where("user_id = ?", user.Id).Count(&accessCount).Error)
	require.NoError(t, db.Model(&UserGroupRate{}).Where("user_id = ?", user.Id).Count(&rateCount).Error)
	assert.EqualValues(t, 1, accessCount)
	assert.EqualValues(t, 1, rateCount)
	assert.Equal(t, int64(1), updated.AuthVersion)
}
