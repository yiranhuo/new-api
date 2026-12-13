package model

import (
	"testing"

	"github.com/glebarez/sqlite"
	"github.com/stretchr/testify/require"
	"gorm.io/gorm"
)

// upstreamCostLogOther builds a consume-log metadata blob carrying a cost
// snapshot, the way the settlement path writes it.
func upstreamCostLogOther(cost int64) string {
	if cost <= 0 {
		return `{"model_ratio":1.25,"group_ratio":1.8}`
	}
	return `{"model_ratio":1.25,"group_ratio":1.8,"upstream_cost_quota":` +
		itoa(cost) + `,"upstream_price_ratio":1.25,"upstream_cost_quota_per_unit":500000}`
}

func itoa(v int64) string {
	if v == 0 {
		return "0"
	}
	var buf [20]byte
	i := len(buf)
	neg := v < 0
	if neg {
		v = -v
	}
	for v > 0 {
		i--
		buf[i] = byte('0' + v%10)
		v /= 10
	}
	if neg {
		i--
		buf[i] = '-'
	}
	return string(buf[i:])
}

func openStatTestDB(t *testing.T) *gorm.DB {
	t.Helper()
	db, err := gorm.Open(sqlite.Open("file::memory:"), &gorm.Config{})
	require.NoError(t, err)
	require.NoError(t, db.AutoMigrate(&Log{}))
	return db
}

// TestSumUsedQuotaAddsUpstreamCostScopedToTheSameFilters pins both halves of
// the contract: the cost total follows the same filters as the quota total
// (username, token, window, model, channel, group) and it only counts rows that
// actually carry a snapshot.
func TestSumUsedQuotaAddsUpstreamCostScopedToTheSameFilters(t *testing.T) {
	prev := LOG_DB
	LOG_DB = openStatTestDB(t)
	t.Cleanup(func() { LOG_DB = prev })

	rows := []Log{
		{UserId: 1, Username: "alice", Type: LogTypeConsume, Quota: 100, ModelName: "m1", TokenName: "t1", ChannelId: 1, Group: "g1", CreatedAt: 1000, Other: upstreamCostLogOther(80)},
		{UserId: 1, Username: "alice", Type: LogTypeConsume, Quota: 50, ModelName: "m1", TokenName: "t1", ChannelId: 1, Group: "g1", CreatedAt: 2000, Other: upstreamCostLogOther(40)},
		// same user, no multiplier configured -> counted in quota, not in cost
		{UserId: 1, Username: "alice", Type: LogTypeConsume, Quota: 30, ModelName: "m2", TokenName: "t1", ChannelId: 1, Group: "g1", CreatedAt: 3000, Other: upstreamCostLogOther(0)},
		// another user's cost must never leak into alice's total
		{UserId: 2, Username: "bob", Type: LogTypeConsume, Quota: 70, ModelName: "m1", TokenName: "t2", ChannelId: 1, Group: "g1", CreatedAt: 4000, Other: upstreamCostLogOther(56)},
	}
	require.NoError(t, LOG_DB.Create(&rows).Error)

	stat, err := SumUsedQuota(LogTypeConsume, 0, 0, "", "alice", "", 0, "")
	require.NoError(t, err)
	require.Equal(t, 180, stat.Quota)
	require.Equal(t, int64(120), stat.UpstreamCostQuota, "only alice's two snapshot rows")
	require.Equal(t, 2, stat.UpstreamCostRequests)

	// A time window narrows both aggregates identically.
	stat, err = SumUsedQuota(LogTypeConsume, 1500, 2500, "", "alice", "", 0, "")
	require.NoError(t, err)
	require.Equal(t, 50, stat.Quota)
	require.Equal(t, int64(40), stat.UpstreamCostQuota)

	// Model filter narrows both aggregates identically.
	stat, err = SumUsedQuota(LogTypeConsume, 0, 0, "m2", "alice", "", 0, "")
	require.NoError(t, err)
	require.Equal(t, 30, stat.Quota)
	require.Equal(t, int64(0), stat.UpstreamCostQuota)
	require.Equal(t, 0, stat.UpstreamCostRequests)
}

// TestSumUsedQuotaToleratesAMalformedSnapshotRow keeps a corrupt row from
// breaking the quota total the console already depends on.
func TestSumUsedQuotaToleratesAMalformedSnapshotRow(t *testing.T) {
	prev := LOG_DB
	LOG_DB = openStatTestDB(t)
	t.Cleanup(func() { LOG_DB = prev })

	rows := []Log{
		{UserId: 1, Username: "alice", Type: LogTypeConsume, Quota: 10, CreatedAt: 1000, Other: upstreamCostLogOther(8)},
		{UserId: 1, Username: "alice", Type: LogTypeConsume, Quota: 10, CreatedAt: 2000, Other: `{"upstream_cost_quota":"not-a-number"}`},
		{UserId: 1, Username: "alice", Type: LogTypeConsume, Quota: 10, CreatedAt: 3000, Other: `not json at all upstream_cost_quota`},
	}
	require.NoError(t, LOG_DB.Create(&rows).Error)

	stat, err := SumUsedQuota(LogTypeConsume, 0, 0, "", "alice", "", 0, "")
	require.NoError(t, err)
	require.Equal(t, 30, stat.Quota)
	require.Equal(t, int64(8), stat.UpstreamCostQuota)
	require.Equal(t, 1, stat.UpstreamCostRequests)
}
