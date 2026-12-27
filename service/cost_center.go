package service

import (
	"fmt"
	"math"
	"sync"
	"time"

	"github.com/QuantumNous/new-api/common"
	"github.com/QuantumNous/new-api/model"
	"github.com/tidwall/gjson"
)

const costCenterScanBatch = 5000

var (
	costCenterSyncMu       sync.Mutex
	costCenterStopCh       chan struct{}
	costCenterStopOnce     sync.Once
	costCenterSyncInterval = 60 * time.Second
)

func costCenterLocation() *time.Location {
	loc, err := time.LoadLocation("Asia/Shanghai")
	if err != nil {
		return time.FixedZone("CST", 8*3600)
	}
	return loc
}

// CostCenterDayString formats a unix timestamp into the business day used by
// the cost center (Asia/Shanghai).
func CostCenterDayString(unix int64) string {
	return time.Unix(unix, 0).In(costCenterLocation()).Format("2006-01-02")
}

// costCenterCostUSD resolves the upstream purchase cost of one consume log in
// USD. It prefers the per-request snapshot recorded at settlement time; legacy
// rows without a snapshot fall back to the channel's current multiplier.
func costCenterCostUSD(row model.CostCenterLogRow, channelRatios map[int]float64) float64 {
	if row.Other == "" || row.Quota <= 0 {
		return 0
	}
	other := gjson.Parse(row.Other)
	if snapshot := other.Get("admin_info.upstream_cost_quota"); snapshot.Exists() && snapshot.Type == gjson.Number {
		return snapshot.Float() / common.QuotaPerUnit
	}
	if snapshot := other.Get("upstream_cost_quota"); snapshot.Exists() && snapshot.Type == gjson.Number {
		return snapshot.Float() / common.QuotaPerUnit
	}
	ratio := channelRatios[row.ChannelId]
	if ratio <= 0 {
		return 0
	}
	groupRatio := other.Get("group_ratio").Float()
	// The top-level group_ratio preserves the base group ratio when a user
	// level price override was applied; the effective ratio is recorded in
	// admin_info.user_price_ratio.
	if userRatio := other.Get("admin_info.user_price_ratio").Float(); userRatio > 0 {
		groupRatio = userRatio
	}
	if groupRatio <= 0 || math.IsNaN(groupRatio) || math.IsInf(groupRatio, 0) {
		groupRatio = 1
	}
	return math.Round(float64(row.Quota)/groupRatio*ratio) / common.QuotaPerUnit
}

func costCenterKey(source string, day string, userId int) string {
	return fmt.Sprintf("%s|%s|%d", source, day, userId)
}

// aggregateCostCenterLogs folds a batch of logs into per (day,user) buckets.
func aggregateCostCenterLogs(rows []model.CostCenterLogRow, channelRatios map[int]float64, loc *time.Location) map[string]*model.CostCenterDaily {
	buckets := make(map[string]*model.CostCenterDaily, len(rows)/4+1)
	quotaPerUnit := common.QuotaPerUnit
	for _, row := range rows {
		day := time.Unix(row.CreatedAt, 0).In(loc).Format("2006-01-02")
		key := costCenterKey(model.CostCenterSourceNewAPI, day, row.UserId)
		bucket, ok := buckets[key]
		if !ok {
			username := row.Username
			if username == "" {
				username = fmt.Sprintf("user-%d", row.UserId)
			}
			bucket = &model.CostCenterDaily{
				Source:   model.CostCenterSourceNewAPI,
				Day:      day,
				UserId:   row.UserId,
				Username: username,
			}
			buckets[key] = bucket
		}
		if row.Quota > 0 {
			bucket.Revenue += float64(row.Quota) / quotaPerUnit
			bucket.Cost += costCenterCostUSD(row, channelRatios)
			bucket.Requests++
		}
	}
	return buckets
}

func costCenterBucketsToRows(buckets map[string]*model.CostCenterDaily) []model.CostCenterDaily {
	rows := make([]model.CostCenterDaily, 0, len(buckets))
	for _, bucket := range buckets {
		rows = append(rows, *bucket)
	}
	return rows
}

// SyncCostCenterNewAPI incrementally folds new consume logs into the cost
// center tables. When the previous run never completed a backfill, or the
// cursor is missing, it performs a full rebuild instead.
func SyncCostCenterNewAPI() error {
	costCenterSyncMu.Lock()
	defer costCenterSyncMu.Unlock()
	if model.DB == nil || model.LOG_DB == nil {
		return fmt.Errorf("database not initialized")
	}
	loc := costCenterLocation()
	states, err := model.GetCostCenterSyncStates()
	if err != nil {
		return err
	}
	ratios, err := model.CostCenterChannelUpstreamRatios()
	if err != nil {
		return err
	}
	now := time.Now().Unix()
	if err := model.InstallCostCenterIkunSnapshot(model.CostCenterIkunSnapshot(), now); err != nil {
		return err
	}
	backfillDone := states["newapi_backfill_done"] == "1"
	cursorText, hasCursor := states["newapi_last_id"]
	if !backfillDone || !hasCursor {
		return fullBackfillCostCenter(loc, ratios, now)
	}
	var cursor int
	if _, err := fmt.Sscanf(cursorText, "%d", &cursor); err != nil {
		return fullBackfillCostCenter(loc, ratios, now)
	}
	lastId := cursor
	for {
		rows, err := model.ScanCostCenterLogs(lastId, costCenterScanBatch)
		if err != nil {
			return err
		}
		if len(rows) == 0 {
			break
		}
		partial := costCenterBucketsToRows(aggregateCostCenterLogs(rows, ratios, loc))
		lastId = rows[len(rows)-1].Id
		if err := model.CostCenterIncrementApply(partial, lastId, now); err != nil {
			return err
		}
		if len(rows) < costCenterScanBatch {
			break
		}
	}
	if err := model.CostCenterTouchSyncState(lastId, now); err != nil {
		return err
	}
	_ = model.SetCostCenterSyncErrorMessage("")
	return nil
}

func fullBackfillCostCenter(loc *time.Location, ratios map[int]float64, now int64) error {
	buckets := make(map[string]*model.CostCenterDaily)
	lastId := 0
	for {
		rows, err := model.ScanCostCenterLogs(lastId, costCenterScanBatch)
		if err != nil {
			return err
		}
		if len(rows) == 0 {
			break
		}
		partial := aggregateCostCenterLogs(rows, ratios, loc)
		for key, bucket := range partial {
			existing, ok := buckets[key]
			if !ok {
				buckets[key] = bucket
				continue
			}
			existing.Revenue += bucket.Revenue
			existing.Cost += bucket.Cost
			existing.Requests += bucket.Requests
		}
		lastId = rows[len(rows)-1].Id
		if len(rows) < costCenterScanBatch {
			break
		}
	}
	if err := model.CostCenterBackfillReplace(costCenterBucketsToRows(buckets), lastId, now); err != nil {
		return err
	}
	_ = model.SetCostCenterSyncErrorMessage("")
	return nil
}

// StartCostCenterSyncTask runs an initial sync and then keeps the cost center
// fresh in the background on the master node.
func StartCostCenterSyncTask() {
	if !common.IsMasterNode {
		return
	}
	costCenterStopCh = make(chan struct{})
	if err := model.InstallCostCenterIkunSnapshot(model.CostCenterIkunSnapshot(), time.Now().Unix()); err != nil {
		common.SysError(common.LogText("cost center snapshot install failed: %v", err))
	}
	go func() {
		runCostCenterSyncOnce()
		ticker := time.NewTicker(costCenterSyncInterval)
		defer ticker.Stop()
		for {
			select {
			case <-costCenterStopCh:
				return
			case <-ticker.C:
				runCostCenterSyncOnce()
			}
		}
	}()
}

// StopCostCenterSyncTask stops the background sync (used on shutdown).
func StopCostCenterSyncTask() {
	costCenterStopOnce.Do(func() {
		if costCenterStopCh != nil {
			close(costCenterStopCh)
		}
	})
}

func runCostCenterSyncOnce() {
	if err := SyncCostCenterNewAPI(); err != nil {
		common.SysError(common.LogText("cost center sync failed: %v", err))
		if stateErr := model.SetCostCenterSyncErrorMessage(err.Error()); stateErr != nil {
			common.SysError(common.LogText("cost center sync state update failed: %v", stateErr))
		}
	}
}
