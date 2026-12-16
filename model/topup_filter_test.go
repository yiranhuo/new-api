package model

import (
	"testing"

	"github.com/QuantumNous/new-api/common"

	"github.com/glebarez/sqlite"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"gorm.io/gorm"
)

func TestQueryAllTopUpsUserFilterAndSummary(t *testing.T) {
	db, err := gorm.Open(sqlite.Open(":memory:"), &gorm.Config{})
	require.NoError(t, err)
	sqlDB, err := db.DB()
	require.NoError(t, err)
	sqlDB.SetMaxOpenConns(1)
	t.Cleanup(func() { _ = sqlDB.Close() })

	oldDB := DB
	DB = db
	t.Cleanup(func() { DB = oldDB })

	require.NoError(t, db.AutoMigrate(&User{}, &TopUp{}))

	alice := User{Username: "alice", DisplayName: "Alice Wu", Password: "hashedpassword", AffCode: "aff_alice"}
	bob := User{Username: "bob", DisplayName: "Bob Li", Password: "hashedpassword", AffCode: "aff_bob"}
	require.NoError(t, db.Create(&alice).Error)
	require.NoError(t, db.Create(&bob).Error)

	rows := []TopUp{
		{UserId: alice.Id, Amount: 20, Money: 140.0, TradeNo: "ORD-ALICE-001", PaymentMethod: "stripe", Status: common.TopUpStatusSuccess, CreateTime: 100},
		{UserId: alice.Id, Amount: 50, Money: 350.0, TradeNo: "ORD-ALICE-002", PaymentMethod: "stripe", Status: common.TopUpStatusPending, CreateTime: 200},
		{UserId: alice.Id, Amount: 30, Money: 210.0, TradeNo: "ORD-ALICE-003", PaymentMethod: "epay", Status: common.TopUpStatusSuccess, CreateTime: 300},
		{UserId: bob.Id, Amount: 100, Money: 700.0, TradeNo: "ORD-BOB-001", PaymentMethod: "stripe", Status: common.TopUpStatusSuccess, CreateTime: 400},
	}
	for i := range rows {
		require.NoError(t, db.Create(&rows[i]).Error)
	}

	pageInfo := &common.PageInfo{Page: 1, PageSize: 10}

	t.Run("filter by user_id returns user orders, username, and success-only summary", func(t *testing.T) {
		items, total, summary, err := QueryAllTopUps(TopUpQueryFilter{UserId: alice.Id}, pageInfo)
		require.NoError(t, err)
		assert.Equal(t, int64(3), total)
		require.Len(t, items, 3)
		for _, item := range items {
			assert.Equal(t, alice.Id, item.UserId)
			assert.Equal(t, "alice", item.Username)
		}
		require.NotNil(t, summary)
		assert.Equal(t, int64(50), summary.TotalAmount)
		assert.InDelta(t, 350.0, summary.TotalMoney, 1e-6)
		assert.Equal(t, int64(2), summary.SuccessCount)
	})

	t.Run("filter by username + keyword combines cleanly", func(t *testing.T) {
		items, total, summary, err := QueryAllTopUps(TopUpQueryFilter{Username: "alice", Keyword: "ORD-ALICE-003"}, pageInfo)
		require.NoError(t, err)
		assert.Equal(t, int64(1), total)
		require.Len(t, items, 1)
		assert.Equal(t, "ORD-ALICE-003", items[0].TradeNo)
		assert.Equal(t, "alice", items[0].Username)
		assert.Equal(t, int64(30), summary.TotalAmount)
		assert.Equal(t, int64(1), summary.SuccessCount)
	})

	t.Run("filter by partial username matches substring", func(t *testing.T) {
		items, total, _, err := QueryAllTopUps(TopUpQueryFilter{Username: "ali"}, pageInfo)
		require.NoError(t, err)
		assert.Equal(t, int64(3), total)
		require.Len(t, items, 3)
	})

	t.Run("unknown username returns empty result without error", func(t *testing.T) {
		items, total, summary, err := QueryAllTopUps(TopUpQueryFilter{Username: "nobody"}, pageInfo)
		require.NoError(t, err)
		assert.Equal(t, int64(0), total)
		assert.Empty(t, items)
		assert.Equal(t, int64(0), summary.SuccessCount)
	})
}
