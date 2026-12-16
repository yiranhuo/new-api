package model

import (
	"testing"

	"github.com/glebarez/sqlite"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"gorm.io/gorm"
)

func TestReplaceUserGroupRatesAndCache(t *testing.T) {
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

	require.NoError(t, db.AutoMigrate(&User{}, &UserGroupRate{}))
	ClearUserGroupRateCache()

	alice := User{Username: "alice@example.com", DisplayName: "Alice", Password: "x", AffCode: "aff_a"}
	bob := User{Username: "bob@example.com", DisplayName: "Bob", Password: "x", AffCode: "aff_b"}
	require.NoError(t, db.Create(&alice).Error)
	require.NoError(t, db.Create(&bob).Error)

	// Batch set for group "vip": alice 1.5, bob 0.8 (duplicate alice entry ignored)
	require.NoError(t, ReplaceUserGroupRates("vip", []UserGroupRateInput{
		{UserId: alice.Id, RateMultiplier: 1.5},
		{UserId: alice.Id, RateMultiplier: 9},
		{UserId: bob.Id, RateMultiplier: 0.8},
	}))

	assert.InDelta(t, 1.5, CacheGetUserGroupRate(alice.Id, "vip"), 1e-9)
	assert.InDelta(t, 0.8, CacheGetUserGroupRate(bob.Id, "vip"), 1e-9)
	// Different group must not inherit the override.
	assert.Equal(t, 0.0, CacheGetUserGroupRate(alice.Id, "default"))

	rows, err := ListUserGroupRateRows("vip")
	require.NoError(t, err)
	require.Len(t, rows, 2)
	assert.Equal(t, alice.Id, rows[0].UserId)
	assert.Equal(t, "alice@example.com", rows[0].Username)
	assert.InDelta(t, 1.5, rows[0].RateMultiplier, 1e-9)

	// Updating the batch removes users no longer listed.
	require.NoError(t, ReplaceUserGroupRates("vip", []UserGroupRateInput{
		{UserId: bob.Id, RateMultiplier: 2},
	}))
	assert.Equal(t, 0.0, CacheGetUserGroupRate(alice.Id, "vip"))
	assert.InDelta(t, 2.0, CacheGetUserGroupRate(bob.Id, "vip"), 1e-9)

	// Clearing all removes every override for the group.
	require.NoError(t, ReplaceUserGroupRates("vip", nil))
	assert.Equal(t, 0.0, CacheGetUserGroupRate(bob.Id, "vip"))

	rows, err = ListUserGroupRateRows("vip")
	require.NoError(t, err)
	assert.Empty(t, rows)

	// Per-user delete only touches that user's rows.
	require.NoError(t, ReplaceUserGroupRates("g1", []UserGroupRateInput{{UserId: alice.Id, RateMultiplier: 1.1}}))
	require.NoError(t, ReplaceUserGroupRates("g2", []UserGroupRateInput{{UserId: alice.Id, RateMultiplier: 1.2}, {UserId: bob.Id, RateMultiplier: 1.3}}))
	require.NoError(t, DeleteUserGroupRateByUser(alice.Id))
	assert.Equal(t, 0.0, CacheGetUserGroupRate(alice.Id, "g1"))
	assert.Equal(t, 0.0, CacheGetUserGroupRate(alice.Id, "g2"))
	assert.InDelta(t, 1.3, CacheGetUserGroupRate(bob.Id, "g2"), 1e-9)
}
