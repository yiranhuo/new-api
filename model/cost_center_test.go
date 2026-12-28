package model

import (
	"fmt"
	"os"
	"testing"
	"time"

	"github.com/glebarez/sqlite"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"gorm.io/driver/mysql"
	"gorm.io/driver/postgres"
	"gorm.io/gorm"
	"gorm.io/gorm/clause"
)

// newCostCenterTestDB opens an in-memory SQLite database with the cost center
// tables and restores the package level handles when the test finishes.
func newCostCenterTestDB(t *testing.T) *gorm.DB {
	t.Helper()
	db, err := gorm.Open(sqlite.Open(":memory:"), &gorm.Config{})
	require.NoError(t, err)
	sqlDB, err := db.DB()
	require.NoError(t, err)
	sqlDB.SetMaxOpenConns(1)
	require.NoError(t, db.AutoMigrate(&CostCenterDaily{}, &CostCenterSyncState{}, &CostCenterExpense{}))

	prevDB, prevLogDB := DB, LOG_DB
	DB, LOG_DB = db, db
	t.Cleanup(func() {
		DB, LOG_DB = prevDB, prevLogDB
		require.NoError(t, sqlDB.Close())
	})
	return db
}

// TestCostCenterIncrementApplyUpserts verifies that increments accumulate onto
// existing rows (the ON CONFLICT DO UPDATE path) and that the sync cursor is
// advanced in the same transaction.
func TestCostCenterIncrementApplyUpserts(t *testing.T) {
	db := newCostCenterTestDB(t)

	rows := []CostCenterDaily{
		{Source: CostCenterSourceNewAPI, Day: "2026-12-12", UserId: 1, Username: "alice", Revenue: 1.5, Cost: 0.75, Requests: 10},
		{Source: CostCenterSourceNewAPI, Day: "2026-12-12", UserId: 2, Username: "", Revenue: 2.0, Cost: 1.0, Requests: 4},
	}
	require.NoError(t, CostCenterIncrementApply(rows, 100, 1000))

	states, err := GetCostCenterSyncStates()
	require.NoError(t, err)
	require.Equal(t, "100", states["newapi_last_id"])
	require.Equal(t, "1000", states["newapi_synced_at"])

	more := []CostCenterDaily{
		{Source: CostCenterSourceNewAPI, Day: "2026-12-12", UserId: 1, Username: "alice", Revenue: 0.5, Cost: 0.25, Requests: 2},
		{Source: CostCenterSourceNewAPI, Day: "2026-12-12", UserId: 2, Username: "bob", Revenue: 1.0, Cost: 0.5, Requests: 1},
	}
	require.NoError(t, CostCenterIncrementApply(more, 200, 2000))

	var all []CostCenterDaily
	require.NoError(t, db.Order("user_id").Find(&all).Error)
	require.Len(t, all, 2)
	require.InDelta(t, 2.0, all[0].Revenue, 1e-9)
	require.InDelta(t, 1.0, all[0].Cost, 1e-9)
	require.Equal(t, int64(12), all[0].Requests)
	require.Equal(t, "alice", all[0].Username)
	require.InDelta(t, 3.0, all[1].Revenue, 1e-9)
	require.InDelta(t, 1.5, all[1].Cost, 1e-9)
	require.Equal(t, int64(5), all[1].Requests)
	// A non-empty username replaces the placeholder one.
	require.Equal(t, "bob", all[1].Username)

	states, err = GetCostCenterSyncStates()
	require.NoError(t, err)
	require.Equal(t, "200", states["newapi_last_id"])

	// An empty username (stored as the generic placeholder) never clears an
	// existing real name.
	require.NoError(t, CostCenterIncrementApply([]CostCenterDaily{
		{Source: CostCenterSourceNewAPI, Day: "2026-12-12", UserId: 2, Username: "", Revenue: 0, Cost: 0, Requests: 0},
		{Source: CostCenterSourceNewAPI, Day: "2026-12-12", UserId: 2, Username: "user-2", Revenue: 0, Cost: 0, Requests: 0},
	}, 300, 3000))
	var got CostCenterDaily
	require.NoError(t, db.Where("user_id = ?", 2).First(&got).Error)
	require.Equal(t, "bob", got.Username)
}

// TestCostCenterImportKeepsNewAPIDaySeparate makes sure an imported legacy row
// with the same day and user id does not collide with the newapi aggregation.
func TestCostCenterImportKeepsNewAPIDaySeparate(t *testing.T) {
	newCostCenterTestDB(t)

	require.NoError(t, CostCenterIncrementApply([]CostCenterDaily{
		{Source: CostCenterSourceNewAPI, Day: "2026-12-12", UserId: 1, Username: "alice", Revenue: 1, Cost: 0.5, Requests: 1},
	}, 1, 1))
	require.NoError(t, DB.Create(&CostCenterDaily{
		Source: CostCenterSourceIkun2API, Day: "2026-12-12", UserId: 1, Username: "legacy", Revenue: 10, Cost: 6, Requests: 7,
	}).Error)

	var all []CostCenterDaily
	require.NoError(t, DB.Order("source").Find(&all).Error)
	require.Len(t, all, 2)
	require.Equal(t, CostCenterSourceIkun2API, all[0].Source)
	require.InDelta(t, 10.0, all[0].Revenue, 1e-9)
	require.Equal(t, "legacy", all[0].Username)
	require.Equal(t, CostCenterSourceNewAPI, all[1].Source)
	require.InDelta(t, 1.0, all[1].Revenue, 1e-9)
}

// TestCostCenterBackfillReplacesOnlyNewAPIRows ensures a rebuild never wipes
// imported legacy history.
func TestCostCenterBackfillReplacesOnlyNewAPIRows(t *testing.T) {
	newCostCenterTestDB(t)

	require.NoError(t, CostCenterBackfillReplace([]CostCenterDaily{
		{Source: CostCenterSourceNewAPI, Day: "2026-12-12", UserId: 1, Username: "alice", Revenue: 5, Cost: 2, Requests: 3},
	}, 10, 100))
	require.NoError(t, DB.Create(&CostCenterDaily{
		Source: CostCenterSourceIkun2API, Day: "2026-09-23", UserId: 1, Username: "legacy", Revenue: 10, Cost: 6, Requests: 7,
	}).Error)
	require.NoError(t, CostCenterBackfillReplace([]CostCenterDaily{
		{Source: CostCenterSourceNewAPI, Day: "2026-12-13", UserId: 1, Username: "alice", Revenue: 8, Cost: 4, Requests: 6},
	}, 20, 200))

	var all []CostCenterDaily
	require.NoError(t, DB.Order("source, day").Find(&all).Error)
	require.Len(t, all, 2)
	require.Equal(t, "ikun2api", all[0].Source)
	require.Equal(t, "2026-09-23", all[0].Day)
	require.Equal(t, "2026-12-13", all[1].Day)
	require.InDelta(t, 8.0, all[1].Revenue, 1e-9)
}

// TestScanCostCenterLogsPicksOnlyConsumeLogs checks the projection and the id
// cursor used by the sync task.
func TestScanCostCenterLogsPicksOnlyConsumeLogs(t *testing.T) {
	db := newCostCenterTestDB(t)
	require.NoError(t, db.AutoMigrate(&Log{}))
	require.NoError(t, db.Create(&[]Log{
		{Id: 1, Type: LogTypeConsume, UserId: 1, Quota: 100, ChannelId: 2, Other: "{\"group_ratio\":1.8}", CreatedAt: 1797000000},
		{Id: 2, Type: LogTypeError, UserId: 1, Quota: 100, ChannelId: 2, Other: "{}", CreatedAt: 1797000001},
		{Id: 3, Type: LogTypeConsume, UserId: 2, Quota: 0, ChannelId: 2, Other: "{}", CreatedAt: 1797000002},
	}).Error)

	rows, err := ScanCostCenterLogs(0, 10)
	require.NoError(t, err)
	require.Len(t, rows, 2)
	require.Equal(t, 1, rows[0].Id)
	require.Equal(t, "{\"group_ratio\":1.8}", rows[0].Other)
	require.Equal(t, 3, rows[1].Id)

	rows, err = ScanCostCenterLogs(1, 10)
	require.NoError(t, err)
	require.Len(t, rows, 1)
	require.Equal(t, 3, rows[0].Id)
}

func TestCostCenterExpenseCRUDAndFrozenLegacySnapshot(t *testing.T) {
	db := newCostCenterTestDB(t)
	expense := CostCenterExpense{Name: "GPU server", Day: "2026-12-15", Time: "14:05:09", Amount: 125.5, CreatedAt: 1}
	require.NoError(t, CreateCostCenterExpense(&expense))
	require.NotZero(t, expense.Id)
	rows, err := ListCostCenterExpenses("2026-12-15", "2026-12-15")
	require.NoError(t, err)
	require.Len(t, rows, 1)
	require.Equal(t, "GPU server", rows[0].Name)
	require.Equal(t, "14:05:09", rows[0].Time)
	require.NoError(t, DeleteCostCenterExpense(expense.Id))
	require.ErrorIs(t, DeleteCostCenterExpense(expense.Id), gorm.ErrRecordNotFound)

	snapshot := []CostCenterDaily{{Source: CostCenterSourceIkun2API, Day: "2026-09-01", UserId: -1, Username: "daily-summary", Revenue: 10, Cost: 4, Requests: 7}}
	require.NoError(t, db.Create(&CostCenterDaily{Source: CostCenterSourceIkun2API, Day: "2026-12-15", UserId: 4, Username: "stale", Revenue: 90, Cost: 80, Requests: 3}).Error)
	require.NoError(t, InstallCostCenterIkunSnapshot(snapshot, 2))
	require.NoError(t, db.Create(&CostCenterDaily{Source: CostCenterSourceIkun2API, Day: "2026-12-16", UserId: 6, Username: "stale-again", Revenue: 20, Cost: 10, Requests: 2}).Error)
	require.NoError(t, InstallCostCenterIkunSnapshot(snapshot, 3))
	var frozen []CostCenterDaily
	require.NoError(t, db.Order("day").Find(&frozen).Error)
	require.Len(t, frozen, 1)
	require.Equal(t, "2026-09-01", frozen[0].Day)
}

func TestCostCenterExpenseStorageDatabaseMatrix(t *testing.T) {
	for _, dialect := range []string{"sqlite", "mysql", "postgres"} {
		t.Run(dialect, func(t *testing.T) {
			var driver gorm.Dialector
			switch dialect {
			case "sqlite":
				driver = sqlite.Open(":memory:")
			case "mysql":
				dsn := os.Getenv("TEST_MYSQL_DSN")
				if dsn == "" {
					t.Skip("TEST_MYSQL_DSN is not configured")
				}
				driver = mysql.Open(dsn)
			case "postgres":
				dsn := os.Getenv("TEST_POSTGRES_DSN")
				if dsn == "" {
					t.Skip("TEST_POSTGRES_DSN is not configured")
				}
				driver = postgres.Open(dsn)
			}
			db, err := gorm.Open(driver, &gorm.Config{})
			require.NoError(t, err)
			sqlDB, err := db.DB()
			require.NoError(t, err)
			t.Cleanup(func() { require.NoError(t, sqlDB.Close()) })
			// Create the released schema first, then apply the new expenses table
			// as an upgrade, matching production AutoMigrate behavior.
			require.NoError(t, db.AutoMigrate(&CostCenterDaily{}, &CostCenterSyncState{}))
			require.NoError(t, db.AutoMigrate(&CostCenterExpense{}))
			previousDB := DB
			DB = db
			t.Cleanup(func() { DB = previousDB })
			require.NoError(t, db.Where("source = ?", CostCenterSourceIkun2API).Delete(&CostCenterDaily{}).Error)
			require.NoError(t, db.Where(clause.Eq{Column: clause.Column{Name: "key"}, Value: "ikun2api_snapshot_v1"}).Delete(&CostCenterSyncState{}).Error)
			require.NoError(t, db.Create(&CostCenterDaily{Source: CostCenterSourceIkun2API, Day: "2026-09-01", UserId: 5, Revenue: 4, Cost: 2, Requests: 3}).Error)
			snapshot := []CostCenterDaily{{Source: CostCenterSourceIkun2API, Day: "2026-09-01", UserId: -1, Revenue: 10, Cost: 4, Requests: 7}}
			require.NoError(t, InstallCostCenterIkunSnapshot(snapshot, 1))
			require.NoError(t, db.Create(&CostCenterDaily{Source: CostCenterSourceIkun2API, Day: "2026-12-16", UserId: 6, Revenue: 20, Cost: 10, Requests: 2}).Error)
			require.NoError(t, InstallCostCenterIkunSnapshot(snapshot, 2))
			var totals struct {
				Revenue  float64
				Cost     float64
				Requests int64
			}
			require.NoError(t, db.Model(&CostCenterDaily{}).Select("COALESCE(SUM(revenue),0) AS revenue, COALESCE(SUM(cost),0) AS cost, COALESCE(SUM(requests),0) AS requests").Where("source = ? AND day BETWEEN ? AND ?", CostCenterSourceIkun2API, "2026-09-01", "2026-12-14").Scan(&totals).Error)
			assert.InDelta(t, 10, totals.Revenue, 1e-9)
			assert.InDelta(t, 4, totals.Cost, 1e-9)
			require.Equal(t, int64(7), totals.Requests)
			var futureRows int64
			require.NoError(t, db.Model(&CostCenterDaily{}).Where("source = ? AND day > ?", CostCenterSourceIkun2API, "2026-12-14").Count(&futureRows).Error)
			require.Zero(t, futureRows)
			require.NoError(t, db.Where("name LIKE ?", "cc-matrix-%").Delete(&CostCenterExpense{}).Error)
			name := fmt.Sprintf("cc-matrix-%d", time.Now().UnixNano())
			row := CostCenterExpense{Name: name, Day: "2026-12-15", Time: "14:05:09", Amount: 12.345678, CreatedAt: 1}
			require.NoError(t, db.Create(&row).Error)
			var loaded CostCenterExpense
			require.NoError(t, db.First(&loaded, row.Id).Error)
			assert.InDelta(t, row.Amount, loaded.Amount, 1e-9)
			assert.Equal(t, row.Time, loaded.Time)
			require.NoError(t, db.Delete(&loaded).Error)
		})
	}
}

func TestCostCenterIkunSnapshotContainsFrozenDailyTotals(t *testing.T) {
	rows := CostCenterIkunSnapshot()
	require.Len(t, rows, 104)
	var revenue, cost float64
	var requests int64
	for _, row := range rows {
		require.Equal(t, CostCenterSourceIkun2API, row.Source)
		require.Equal(t, -1, row.UserId)
		require.GreaterOrEqual(t, row.Day, "2026-09-01")
		require.LessOrEqual(t, row.Day, "2026-12-14")
		revenue += row.Revenue
		cost += row.Cost
		requests += row.Requests
	}
	assert.InDelta(t, 276462.010415058, revenue, 1e-8)
	assert.InDelta(t, 153814.1857377071, cost, 1e-8)
	assert.Equal(t, int64(2110539), requests)
}
