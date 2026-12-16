package model

import (
	"testing"

	"github.com/QuantumNous/new-api/common"
	"github.com/glebarez/sqlite"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"gorm.io/gorm"
)

func TestQueryAdminBalanceHistoryAndBatchTotals(t *testing.T) {
	db, err := gorm.Open(sqlite.Open(":memory:"), &gorm.Config{})
	require.NoError(t, err)
	sqlDB, err := db.DB()
	require.NoError(t, err)
	sqlDB.SetMaxOpenConns(1)
	t.Cleanup(func() { _ = sqlDB.Close() })

	oldDB := DB
	oldLogDB := LOG_DB
	oldQuotaPerUnit := common.QuotaPerUnit
	DB = db
	LOG_DB = db
	common.QuotaPerUnit = 500000
	t.Cleanup(func() {
		DB = oldDB
		LOG_DB = oldLogDB
		common.QuotaPerUnit = oldQuotaPerUnit
	})

	require.NoError(t, db.AutoMigrate(&User{}, &Log{}, &TopUp{}, &Redemption{}))

	alice := User{Username: "alice@example.com", DisplayName: "Alice", Password: "hashedpassword", AffCode: "aff_alice"}
	bob := User{Username: "bob@example.com", DisplayName: "Bob", Password: "hashedpassword", AffCode: "aff_bob"}
	require.NoError(t, db.Create(&alice).Error)
	require.NoError(t, db.Create(&bob).Error)

	// 1. Exact production-shape admin quota logs (logs.quota == 0, amounts inside other.op.params)
	logAdd := Log{
		UserId:    alice.Id,
		Username:  alice.Username,
		CreatedAt: 1000,
		Type:      LogTypeTopup,
		Quota:     0,
		Content:   "Increased user quota by 13400000000",
		Other:     `{"op":{"action":"user.quota_add","params":{"from":3803179814,"mode":"add","quota":13400000000,"requested_quota":13400000000,"target_user_id":1,"target_username":"alice@example.com","to":17203179814}},"admin_info":{"admin_id":1,"admin_username":"admin@qq.com"}}`,
	}
	logSub := Log{
		UserId:    alice.Id,
		Username:  alice.Username,
		CreatedAt: 2000,
		Type:      LogTypeTopup,
		Quota:     0,
		Content:   "Decreased user quota by 7000000000",
		Other:     `{"op":{"action":"user.quota_subtract","params":{"from":17203179814,"mode":"subtract","quota":7000000000,"to":10203179814}},"admin_info":{"admin_id":1,"admin_username":"admin@qq.com"}}`,
	}
	logOverride := Log{
		UserId:    bob.Id,
		Username:  bob.Username,
		CreatedAt: 2500,
		Type:      LogTypeTopup,
		Quota:     0,
		Content:   "Overrode user quota to 1500000",
		Other:     `{"op":{"action":"user.quota_override","params":{"from":500000,"mode":"override","to":1500000}},"admin_info":{"admin_id":1,"admin_username":"admin@qq.com"}}`,
	}
	// Mirror logs for online top-up, redemption, and subscription purchase: MUST be skipped to avoid double-counting!
	logOnlineMirror := Log{
		UserId:    alice.Id,
		Username:  alice.Username,
		CreatedAt: 3000,
		Type:      LogTypeTopup,
		Quota:     0,
		Content:   "Online top-up succeeded, amount added: $10.00, payment amount: 70.000000",
		Other:     `{"admin_info":{"callback_payment_method":"epay","payment_method":"alipay"}}`,
	}
	logRedeemMirror := Log{
		UserId:    alice.Id,
		Username:  alice.Username,
		CreatedAt: 3500,
		Type:      LogTypeTopup,
		Quota:     0,
		Content:   "Topped up $5.00 with a redemption code, code ID 1",
		Other:     `{"content_parts":[{"message":"Topped up {{quota}} with a redemption code, code ID {{id}}"}]}`,
	}
	logSubscription := Log{
		UserId:    alice.Id,
		Username:  alice.Username,
		CreatedAt: 3600,
		Type:      LogTypeTopup,
		Quota:     0,
		Content:   "Subscription purchased with balance, plan: Pro",
		Other:     `{"content_parts":[{"message":"Subscription purchased with balance, plan: {{plan}}"}]}`,
	}
	for _, row := range []*Log{&logAdd, &logSub, &logOverride, &logOnlineMirror, &logRedeemMirror, &logSubscription} {
		require.NoError(t, db.Create(row).Error)
	}

	// 2. Canonical TopUps: one epay success ($10 -> 5,000,000 quota), one pending (ignored), one stripe success ($20 -> 10,000,000), one creem success (750,000 direct quota)
	topups := []TopUp{
		{UserId: alice.Id, Amount: 10, Money: 70.0, TradeNo: "EPAY-001", PaymentMethod: "alipay", PaymentProvider: PaymentProviderEpay, CreateTime: 2900, CompleteTime: 3000, Status: common.TopUpStatusSuccess},
		{UserId: alice.Id, Amount: 99, Money: 693.0, TradeNo: "EPAY-PEND", PaymentMethod: "alipay", PaymentProvider: PaymentProviderEpay, CreateTime: 3050, Status: common.TopUpStatusPending},
		{UserId: bob.Id, Amount: 20, Money: 20.0, TradeNo: "STRIPE-001", PaymentMethod: "stripe", PaymentProvider: PaymentProviderStripe, CreateTime: 3100, CompleteTime: 3200, Status: common.TopUpStatusSuccess},
		{UserId: bob.Id, Amount: 750000, Money: 1.5, TradeNo: "CREEM-001", PaymentMethod: "creem", PaymentProvider: PaymentProviderCreem, CreateTime: 3300, CompleteTime: 3400, Status: common.TopUpStatusSuccess},
	}
	for i := range topups {
		require.NoError(t, db.Create(&topups[i]).Error)
	}

	// 3. Canonical Redemptions: one used by alice (and soft-deleted afterwards!), one unused (ignored)
	usedCode := Redemption{UserId: 1, Key: "11111111111111111111111111111111", Status: common.RedemptionCodeStatusUsed, Name: "Promo Gift", Quota: 2500000, CreatedTime: 3400, RedeemedTime: 3500, UsedUserId: alice.Id}
	unusedCode := Redemption{UserId: 1, Key: "22222222222222222222222222222222", Status: common.RedemptionCodeStatusEnabled, Name: "Unused", Quota: 9999999, CreatedTime: 3450}
	require.NoError(t, db.Create(&usedCode).Error)
	require.NoError(t, db.Create(&unusedCode).Error)
	require.NoError(t, db.Delete(&usedCode).Error) // Soft-delete must NOT erase historical recharge!

	t.Run("alice full history merges admin logs, online topup, and soft-deleted redemption without double counting", func(t *testing.T) {
		items, total, summary, err := QueryAdminBalanceHistory(BalanceHistoryQueryFilter{UserId: alice.Id}, &common.PageInfo{Page: 1, PageSize: 20})
		require.NoError(t, err)
		assert.Equal(t, int64(4), total)
		require.Len(t, items, 4)

		// Sorted descending by CreatedAt: redemption(3500), online_topup(3000), admin_subtract(2000), admin_add(1000)
		assert.Equal(t, BalanceHistorySourceRedemption, items[0].Source)
		assert.Equal(t, int64(2500000), items[0].QuotaDelta)
		assert.Equal(t, alice.Username, items[0].Username)

		assert.Equal(t, BalanceHistorySourceOnlineTopUp, items[1].Source)
		assert.Equal(t, int64(5000000), items[1].QuotaDelta)
		assert.Equal(t, "EPAY-001", items[1].TradeNo)

		assert.Equal(t, BalanceHistorySourceAdminSubtract, items[2].Source)
		assert.Equal(t, int64(-7000000000), items[2].QuotaDelta)
		require.NotNil(t, items[2].BalanceBefore)
		require.NotNil(t, items[2].BalanceAfter)
		assert.Equal(t, int64(17203179814), *items[2].BalanceBefore)
		assert.Equal(t, int64(10203179814), *items[2].BalanceAfter)
		assert.Equal(t, "admin@qq.com", items[2].OperatorUsername)

		assert.Equal(t, BalanceHistorySourceAdminAdd, items[3].Source)
		assert.Equal(t, int64(13400000000), items[3].QuotaDelta)

		// Summary invariant: Net = TotalAdded - TotalSubtracted
		expectedAdded := int64(13400000000 + 5000000 + 2500000)
		expectedSub := int64(7000000000)
		assert.Equal(t, expectedAdded, summary.TotalAddedQuota)
		assert.Equal(t, expectedSub, summary.TotalSubtractedQuota)
		assert.Equal(t, expectedAdded-expectedSub, summary.NetRechargedQuota)
		assert.Equal(t, int64(1), summary.AdminAddCount)
		assert.Equal(t, int64(1), summary.AdminSubtractCount)
		assert.Equal(t, int64(1), summary.OnlineTopUpCount)
		assert.Equal(t, int64(1), summary.RedemptionCount)
		assert.InDelta(t, 70.0, summary.OnlineTopUpMoney, 1e-6)
	})

	t.Run("source filter and pagination keep summary across entire matched scope", func(t *testing.T) {
		items, total, summary, err := QueryAdminBalanceHistory(BalanceHistoryQueryFilter{Source: "admin_adjust"}, &common.PageInfo{Page: 1, PageSize: 2})
		require.NoError(t, err)
		assert.Equal(t, int64(3), total)
		require.Len(t, items, 2)
		assert.Equal(t, int64(3), summary.RecordCount)
		// admin_add (13.4B) + admin_override (+1M) - admin_subtract (7B)
		assert.Equal(t, int64(13400000000+1000000-7000000000), summary.NetRechargedQuota)
	})

	t.Run("batch user totals match per-user query summaries exactly", func(t *testing.T) {
		totals := BatchGetUsersNetRechargedQuota([]int{alice.Id, bob.Id})
		assert.Equal(t, int64(13400000000+5000000+2500000-7000000000), totals[alice.Id])
		// bob: override (+1,000,000) + stripe ($20 * 500k = 10,000,000) + creem (750,000) = 11,750,000
		assert.Equal(t, int64(1000000+10000000+750000), totals[bob.Id])
	})
}
