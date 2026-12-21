package model

import (
	"testing"

	"github.com/glebarez/sqlite"
	"github.com/stretchr/testify/require"
	"gorm.io/gorm"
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
	require.NoError(t, db.AutoMigrate(&CostCenterDaily{}, &CostCenterSyncState{}))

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
	require.NoError(t, ImportCostCenterRows([]CostCenterDaily{
		{Source: CostCenterSourceIkun2API, Day: "2026-12-12", UserId: 1, Username: "legacy", Revenue: 10, Cost: 6, Requests: 7},
	}))
	// Importing the same key again is ignored.
	require.NoError(t, ImportCostCenterRows([]CostCenterDaily{
		{Source: CostCenterSourceIkun2API, Day: "2026-12-12", UserId: 1, Username: "changed", Revenue: 99, Cost: 99, Requests: 99},
	}))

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
	require.NoError(t, ImportCostCenterRows([]CostCenterDaily{
		{Source: CostCenterSourceIkun2API, Day: "2026-09-23", UserId: 1, Username: "legacy", Revenue: 10, Cost: 6, Requests: 7},
	}))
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
