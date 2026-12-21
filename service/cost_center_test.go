package service

import (
	"math"
	"testing"
	"time"

	"github.com/QuantumNous/new-api/common"
	"github.com/QuantumNous/new-api/model"
)

func TestCostCenterCostUSDSnapshotPreferred(t *testing.T) {
	row := model.CostCenterLogRow{
		Quota: 1000000,
		Other: `{"group_ratio":1.8,"admin_info":{"upstream_cost_quota":765000,"upstream_price_ratio":0.9}}`,
	}
	got := costCenterCostUSD(row, map[int]float64{1: 0.5})
	if math.Abs(got-765000/common.QuotaPerUnit) > 1e-12 {
		t.Fatalf("snapshot cost mismatch: got %v", got)
	}
}

func TestCostCenterCostUSDLegacyTopLevelSnapshot(t *testing.T) {
	row := model.CostCenterLogRow{
		Quota: 500000,
		Other: `{"group_ratio":1.8,"upstream_cost_quota":500000}`,
	}
	got := costCenterCostUSD(row, map[int]float64{1: 0.5})
	if math.Abs(got-1.0) > 1e-12 {
		t.Fatalf("legacy snapshot cost mismatch: got %v", got)
	}
}

func TestCostCenterCostUSDFallbackUsesGroupAndChannelRatio(t *testing.T) {
	row := model.CostCenterLogRow{
		Quota:     900000,
		ChannelId: 3,
		Other:     `{"group_ratio":1.8}`,
	}
	got := costCenterCostUSD(row, map[int]float64{3: 0.9})
	// 900000 / 1.8 * 0.9 = 450000 quota => 0.9 USD
	if math.Abs(got-0.9) > 1e-12 {
		t.Fatalf("fallback cost mismatch: got %v", got)
	}
}

func TestCostCenterCostUSDFallbackPrefersUserPriceRatio(t *testing.T) {
	row := model.CostCenterLogRow{
		Quota:     1600000,
		ChannelId: 2,
		Other:     `{"group_ratio":1.8,"admin_info":{"user_price_ratio":1.6}}`,
	}
	got := costCenterCostUSD(row, map[int]float64{2: 0.85})
	// 1600000 / 1.6 * 0.85 = 850000 quota => 1.7 USD
	if math.Abs(got-1.7) > 1e-12 {
		t.Fatalf("user price ratio cost mismatch: got %v", got)
	}
}

func TestCostCenterCostUSDZeroQuotaReturnsZero(t *testing.T) {
	row := model.CostCenterLogRow{Quota: 0, Other: `{"group_ratio":1.8}`}
	if got := costCenterCostUSD(row, map[int]float64{2: 0.85}); got != 0 {
		t.Fatalf("zero quota should cost 0, got %v", got)
	}
}

func TestAggregateCostCenterLogsByBusinessDay(t *testing.T) {
	loc := costCenterLocation()
	// 2026-12-12 23:30 +08:00 => still 12-12; 2026-12-13 00:30 +08:00 => 12-13
	ts1 := time.Date(2026, 12, 12, 23, 30, 0, 0, loc).Unix()
	ts2 := time.Date(2026, 12, 13, 0, 30, 0, 0, loc).Unix()
	rows := []model.CostCenterLogRow{
		{Id: 1, UserId: 6, CreatedAt: ts1, Username: "alice", Quota: 500000, Other: `{"admin_info":{"upstream_cost_quota":250000}}`},
		{Id: 2, UserId: 6, CreatedAt: ts2, Username: "alice", Quota: 0, Other: `{"group_ratio":1.8}`},
		{Id: 3, UserId: 7, ChannelId: 2, CreatedAt: ts2, Username: "", Quota: 900000, Other: `{"group_ratio":1.8}`},
	}
	got := aggregateCostCenterLogs(rows, map[int]float64{2: 0.85}, loc)
	// The zero-quota row still creates an all-zero bucket (revenue 0, cost 0,
	// requests 0) so the day/user appears in the table; it contributes nothing.
	if len(got) != 3 {
		t.Fatalf("expected 3 buckets, got %d", len(got))
	}
	zero := got[costCenterKey(model.CostCenterSourceNewAPI, "2026-12-13", 6)]
	if zero == nil || zero.Requests != 0 || zero.Revenue != 0 || zero.Cost != 0 {
		t.Fatalf("zero quota bucket should be all-zero: %+v", zero)
	}
	// bucket day 12-12 user 6
	b1 := got[costCenterKey(model.CostCenterSourceNewAPI, "2026-12-12", 6)]
	if b1 == nil || b1.Requests != 1 || b1.Revenue != 1.0 || b1.Cost != 0.5 {
		t.Fatalf("bucket 12-12 user 6 wrong: %+v", b1)
	}
	// zero-quota row does not count as a request
	if b1.Username != "alice" {
		t.Fatalf("username lost: %+v", b1)
	}
	// day 12-13: user 6 zero row ignored, user 7 aggregated with cost fallback
	b3 := got[costCenterKey(model.CostCenterSourceNewAPI, "2026-12-13", 7)]
	if b3 == nil || b3.Requests != 1 || math.Abs(b3.Revenue-1.8) > 1e-12 {
		t.Fatalf("bucket 12-13 user 7 wrong: %+v", b3)
	}
	// cost fallback: 900000/1.8*0.85 = 425000 quota = 0.85 USD
	if math.Abs(b3.Cost-0.85) > 1e-12 {
		t.Fatalf("bucket 12-13 user 7 cost wrong: %+v", b3)
	}
	if _, ok := got[costCenterKey(model.CostCenterSourceNewAPI, "2026-12-12", 6)]; !ok {
		t.Fatalf("missing expected key")
	}
}
