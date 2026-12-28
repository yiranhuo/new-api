package model

import (
	"errors"
	"math"
	"strconv"
	"time"

	"github.com/QuantumNous/new-api/common"
	"gorm.io/gorm"
	"gorm.io/gorm/clause"
)

// Cost center data sources. newapi rows are computed from the consume logs,
// ikun2api rows are imported as static figures from the legacy platform.
const (
	CostCenterSourceNewAPI   = "newapi"
	CostCenterSourceIkun2API = "ikun2api"
)

// CostCenterDaily stores one aggregated row per (source, day, user).
// Revenue and Cost are both in USD; Requests is the request count.
type CostCenterDaily struct {
	Id       int     `json:"id" gorm:"primaryKey"`
	Source   string  `json:"source" gorm:"type:varchar(32);uniqueIndex:idx_cost_center_daily_key,priority:1"`
	Day      string  `json:"day" gorm:"type:varchar(10);uniqueIndex:idx_cost_center_daily_key,priority:2;index"`
	UserId   int     `json:"user_id" gorm:"uniqueIndex:idx_cost_center_daily_key,priority:3"`
	Username string  `json:"username" gorm:"type:varchar(255)"`
	Revenue  float64 `json:"revenue"`
	Cost     float64 `json:"cost"`
	Requests int64   `json:"requests"`
}

func (CostCenterDaily) TableName() string { return "cost_center_daily" }

// CostCenterSyncState is a tiny key/value store for sync progress markers.
type CostCenterSyncState struct {
	Key       string `json:"key" gorm:"primaryKey;type:varchar(64)"`
	Value     string `json:"value" gorm:"type:text"`
	UpdatedAt int64  `json:"updated_at"`
}

func (CostCenterSyncState) TableName() string { return "cost_center_sync_states" }

// CostCenterLogRow is the projection of a consume log needed to rebuild costs.
type CostCenterLogRow struct {
	Id        int
	UserId    int
	CreatedAt int64
	Username  string
	Quota     int
	ChannelId int
	Other     string
}

// ScanCostCenterLogs reads one batch of consume logs in id order.
func ScanCostCenterLogs(afterId int, limit int) ([]CostCenterLogRow, error) {
	rows := make([]CostCenterLogRow, 0, limit)
	err := LOG_DB.Table("logs").
		Select("id, user_id, created_at, username, quota, channel_id, other").
		Where("type = ? AND id > ?", LogTypeConsume, afterId).
		Order("id asc").
		Limit(limit).
		Find(&rows).Error
	return rows, err
}

// CostCenterChannelUpstreamRatios loads the current upstream price ratio of
// every channel. It is used only as the fallback for legacy logs that predate
// the per-request upstream cost snapshot.
func CostCenterChannelUpstreamRatios() (map[int]float64, error) {
	type channelRow struct {
		Id       int
		Settings string
	}
	var rows []channelRow
	if err := DB.Table("channels").Select("id, settings").Find(&rows).Error; err != nil {
		return nil, err
	}
	ratios := make(map[int]float64, len(rows))
	for _, row := range rows {
		if row.Settings == "" {
			continue
		}
		var settings struct {
			UpstreamPriceRatio float64 `json:"upstream_price_ratio"`
		}
		if err := common.UnmarshalJsonStr(row.Settings, &settings); err == nil && settings.UpstreamPriceRatio > 0 {
			ratios[row.Id] = settings.UpstreamPriceRatio
		}
	}
	return ratios, nil
}

// GetCostCenterSyncStates returns all sync state markers.
func GetCostCenterSyncStates() (map[string]string, error) {
	var rows []CostCenterSyncState
	if err := DB.Find(&rows).Error; err != nil {
		return nil, err
	}
	states := make(map[string]string, len(rows))
	for _, row := range rows {
		states[row.Key] = row.Value
	}
	return states, nil
}

// SetCostCenterSyncState upserts one sync state marker.
func SetCostCenterSyncState(tx *gorm.DB, key string, value string, now int64) error {
	row := CostCenterSyncState{Key: key, Value: value, UpdatedAt: now}
	return tx.Clauses(clause.OnConflict{
		Columns:   []clause.Column{{Name: "key"}},
		DoUpdates: clause.Assignments(map[string]any{"value": value, "updated_at": now}),
	}).Create(&row).Error
}

// CostCenterBackfillReplace replaces the whole newapi data set atomically and
// records the sync cursor so subsequent runs are incremental.
func CostCenterBackfillReplace(rows []CostCenterDaily, lastId int, now int64) error {
	return DB.Transaction(func(tx *gorm.DB) error {
		if err := tx.Where("source = ?", CostCenterSourceNewAPI).Delete(&CostCenterDaily{}).Error; err != nil {
			return err
		}
		if len(rows) > 0 {
			if err := tx.CreateInBatches(rows, 500).Error; err != nil {
				return err
			}
		}
		if err := SetCostCenterSyncState(tx, "newapi_last_id", strconv.Itoa(lastId), now); err != nil {
			return err
		}
		return SetCostCenterSyncState(tx, "newapi_backfill_done", "1", now)
	})
}

// CostCenterIncrementApply adds newly aggregated increments and advances the
// cursor in one transaction, so a crash never double-counts the same logs.
func CostCenterIncrementApply(rows []CostCenterDaily, lastId int, now int64) error {
	return DB.Transaction(func(tx *gorm.DB) error {
		for _, row := range rows {
			r := row
			placeholder := "user-" + strconv.Itoa(r.UserId)
			if r.Username == "" {
				r.Username = placeholder
			}
			// A log row without a username yields the generic placeholder; it
			// must not overwrite a real name that a previous batch recorded.
			hasRealName := r.Username != placeholder
			err := tx.Clauses(clause.OnConflict{
				Columns: []clause.Column{{Name: "source"}, {Name: "day"}, {Name: "user_id"}},
				// Qualify the target table in every expression: PostgreSQL reports
				// "column reference is ambiguous" when ON CONFLICT DO UPDATE SET
				// mixes a bare column name with EXCLUDED. The table name is
				// accepted by MySQL and SQLite too, so one form fits all three.
				DoUpdates: clause.Assignments(map[string]any{
					"revenue":  gorm.Expr("cost_center_daily.revenue + ?", r.Revenue),
					"cost":     gorm.Expr("cost_center_daily.cost + ?", r.Cost),
					"requests": gorm.Expr("cost_center_daily.requests + ?", r.Requests),
					"username": gorm.Expr("CASE WHEN ? THEN ? ELSE cost_center_daily.username END", hasRealName, r.Username),
				}),
			}).Create(&r).Error
			if err != nil {
				return err
			}
		}
		if err := SetCostCenterSyncState(tx, "newapi_last_id", strconv.Itoa(lastId), now); err != nil {
			return err
		}
		return SetCostCenterSyncState(tx, "newapi_synced_at", strconv.FormatInt(now, 10), now)
	})
}

// GetCostCenterDailyBetween returns rows inside [start, end] ordered by day.
func GetCostCenterDailyBetween(start string, end string) ([]CostCenterDaily, error) {
	var rows []CostCenterDaily
	err := DB.Where("day >= ? AND day <= ?", start, end).Order("day asc, source asc, user_id asc").Find(&rows).Error
	return rows, err
}

// GetAllCostCenterDaily returns every row (used for all-time monthly stats).
func GetAllCostCenterDaily() ([]CostCenterDaily, error) {
	var rows []CostCenterDaily
	err := DB.Order("day asc").Find(&rows).Error
	return rows, err
}

// GetCostCenterEarliestDay returns the earliest day present, empty when none.
func GetCostCenterEarliestDay() (string, error) {
	var day string
	err := DB.Model(&CostCenterDaily{}).Select("COALESCE(MIN(day), '')").Scan(&day).Error
	if errors.Is(err, gorm.ErrRecordNotFound) {
		return "", nil
	}
	return day, err
}

// SetCostCenterSyncErrorMessage stores the latest sync failure for the admin
// page without touching the cursor.
func SetCostCenterSyncErrorMessage(message string) error {
	return DB.Transaction(func(tx *gorm.DB) error {
		return SetCostCenterSyncState(tx, "newapi_last_error", message, time.Now().Unix())
	})
}

// CostCenterTouchSyncState refreshes the sync timestamp even when no new logs
// were found, so the admin page can tell the task is alive.
func CostCenterTouchSyncState(lastId int, now int64) error {
	return DB.Transaction(func(tx *gorm.DB) error {
		if err := SetCostCenterSyncState(tx, "newapi_synced_at", strconv.FormatInt(now, 10), now); err != nil {
			return err
		}
		return SetCostCenterSyncState(tx, "newapi_last_id", strconv.Itoa(lastId), now)
	})
}

// CostCenterExpense records an operator-entered expense in USD.
type CostCenterExpense struct {
	Id        int     `json:"id" gorm:"primaryKey"`
	Name      string  `json:"name" gorm:"type:varchar(100);not null"`
	Day       string  `json:"day" gorm:"type:varchar(10);not null;index"`
	Time      string  `json:"time,omitempty" gorm:"type:varchar(8)"`
	Amount    float64 `json:"amount" gorm:"type:decimal(20,6);not null"`
	Note      string  `json:"note" gorm:"type:varchar(500)"`
	CreatedBy int     `json:"created_by" gorm:"not null;default:0"`
	CreatedAt int64   `json:"created_at" gorm:"not null"`
}

func (CostCenterExpense) TableName() string { return "cost_center_expenses" }

func ListCostCenterExpenses(start, end string) ([]CostCenterExpense, error) {
	var rows []CostCenterExpense
	err := DB.Where("day >= ? AND day <= ?", start, end).Order("day desc, time desc, id desc").Find(&rows).Error
	return rows, err
}

func CreateCostCenterExpense(row *CostCenterExpense) error {
	return DB.Create(row).Error
}

func DeleteCostCenterExpense(id int) error {
	result := DB.Delete(&CostCenterExpense{}, id)
	if result.Error != nil {
		return result.Error
	}
	if result.RowsAffected == 0 {
		return gorm.ErrRecordNotFound
	}
	return nil
}

// InstallCostCenterIkunSnapshot freezes the source's daily summaries once.
func InstallCostCenterIkunSnapshot(rows []CostCenterDaily, now int64) error {
	return DB.Transaction(func(tx *gorm.DB) error {
		states := make([]CostCenterSyncState, 0, 1)
		if err := tx.Where(clause.Eq{Column: clause.Column{Name: "key"}, Value: "ikun2api_snapshot_v1"}).Find(&states).Error; err != nil {
			return err
		}
		var expected, existing struct {
			Revenue  float64
			Cost     float64
			Requests int64
		}
		for _, row := range rows {
			expected.Revenue += row.Revenue
			expected.Cost += row.Cost
			expected.Requests += row.Requests
		}
		if len(states) > 0 && states[0].Value == "1" {
			var staleRows int64
			if err := tx.Model(&CostCenterDaily{}).Where("source = ? AND day > ?", CostCenterSourceIkun2API, "2026-12-14").Count(&staleRows).Error; err != nil {
				return err
			}
			if err := tx.Model(&CostCenterDaily{}).Select("COALESCE(SUM(revenue), 0) AS revenue, COALESCE(SUM(cost), 0) AS cost, COALESCE(SUM(requests), 0) AS requests").Where("source = ? AND day >= ? AND day <= ?", CostCenterSourceIkun2API, "2026-09-01", "2026-12-14").Scan(&existing).Error; err != nil {
				return err
			}
			if staleRows == 0 && math.Abs(existing.Revenue-expected.Revenue) <= 0.00001 && math.Abs(existing.Cost-expected.Cost) <= 0.00001 && existing.Requests == expected.Requests {
				return nil
			}
		}
		if err := tx.Where("source = ? AND day > ?", CostCenterSourceIkun2API, "2026-12-14").Delete(&CostCenterDaily{}).Error; err != nil {
			return err
		}
		var userRows []CostCenterDaily
		if err := tx.Where("source = ? AND user_id >= ? AND day >= ? AND day <= ?", CostCenterSourceIkun2API, 0, "2026-09-01", "2026-12-14").Find(&userRows).Error; err != nil {
			return err
		}
		byDay := make(map[string]CostCenterDaily)
		for _, row := range userRows {
			aggregate := byDay[row.Day]
			aggregate.Revenue += row.Revenue
			aggregate.Cost += row.Cost
			aggregate.Requests += row.Requests
			byDay[row.Day] = aggregate
		}
		adjustments := make([]CostCenterDaily, 0, len(rows))
		for _, row := range rows {
			existing := byDay[row.Day]
			row.Id = 0
			row.UserId = -1
			row.Revenue -= existing.Revenue
			row.Cost -= existing.Cost
			row.Requests -= existing.Requests
			adjustments = append(adjustments, row)
		}
		if err := tx.Where("source = ? AND user_id = ? AND day >= ? AND day <= ?", CostCenterSourceIkun2API, -1, "2026-09-01", "2026-12-14").Delete(&CostCenterDaily{}).Error; err != nil {
			return err
		}
		if len(adjustments) > 0 {
			if err := tx.CreateInBatches(adjustments, 100).Error; err != nil {
				return err
			}
		}
		return SetCostCenterSyncState(tx, "ikun2api_snapshot_v1", "1", now)
	})
}
