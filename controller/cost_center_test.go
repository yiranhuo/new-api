package controller

import (
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/QuantumNous/new-api/common"
	"github.com/QuantumNous/new-api/model"
	"github.com/gin-gonic/gin"
	"github.com/glebarez/sqlite"
	"github.com/stretchr/testify/require"
	"gorm.io/gorm"
)

func setupCostCenterOverviewTest(t *testing.T) {
	t.Helper()
	prev := model.DB
	db, err := gorm.Open(sqlite.Open(":memory:"), &gorm.Config{})
	require.NoError(t, err)
	sqlDB, err := db.DB()
	require.NoError(t, err)
	sqlDB.SetMaxOpenConns(1)
	require.NoError(t, db.AutoMigrate(&model.CostCenterDaily{}, &model.CostCenterSyncState{}))
	model.DB = db
	t.Cleanup(func() {
		model.DB = prev
		require.NoError(t, sqlDB.Close())
	})
}

func getCostCenterOverviewForTest(t *testing.T, query string) map[string]any {
	t.Helper()
	gin.SetMode(gin.TestMode)
	router := gin.New()
	router.GET("/cost-center/overview", GetCostCenterOverview)
	req := httptest.NewRequest(http.MethodGet, "/cost-center/overview?"+query, nil)
	rec := httptest.NewRecorder()
	router.ServeHTTP(rec, req)
	require.Equal(t, http.StatusOK, rec.Code)
	var body map[string]any
	require.NoError(t, common.Unmarshal(rec.Body.Bytes(), &body))
	require.Equal(t, true, body["success"])
	data, ok := body["data"].(map[string]any)
	require.True(t, ok)
	return data
}

// TestCostCenterOverviewKeepsUsersFromDifferentSourcesSeparate makes sure two
// accounts that happen to share the same numeric id in different source
// databases are reported as separate users with their own revenue and profit.
func TestCostCenterOverviewKeepsUsersFromDifferentSourcesSeparate(t *testing.T) {
	setupCostCenterOverviewTest(t)
	require.NoError(t, model.DB.Create(&[]model.CostCenterDaily{
		{Source: model.CostCenterSourceIkun2API, Day: "2026-12-12", UserId: 2, Username: "legacy@example.com", Revenue: 100, Cost: 60, Requests: 10},
		{Source: model.CostCenterSourceNewAPI, Day: "2026-12-12", UserId: 2, Username: "new@example.com", Revenue: 40, Cost: 25, Requests: 5},
		{Source: model.CostCenterSourceIkun2API, Day: "2026-12-13", UserId: 2, Username: "legacy@example.com", Revenue: 50, Cost: 30, Requests: 3},
	}).Error)

	data := getCostCenterOverviewForTest(t, "start=2026-12-12&end=2026-12-13")

	users, ok := data["users"].([]any)
	require.True(t, ok)
	require.Len(t, users, 2)
	first := users[0].(map[string]any)
	second := users[1].(map[string]any)
	require.Equal(t, model.CostCenterSourceIkun2API, first["source"])
	require.Equal(t, "legacy@example.com", first["username"])
	// The legacy row after the first overlapping day is ignored.
	require.InDelta(t, 100.0, first["revenue"], 1e-6)
	require.InDelta(t, 60.0, first["cost"], 1e-6)
	require.InDelta(t, 40.0, first["profit"], 1e-6)
	require.Equal(t, float64(10), first["requests"])
	require.Equal(t, model.CostCenterSourceNewAPI, second["source"])
	require.Equal(t, "new@example.com", second["username"])
	require.InDelta(t, 40.0, second["revenue"], 1e-6)
	require.InDelta(t, 15.0, second["profit"], 1e-6)
	require.Equal(t, float64(5), second["requests"])

	// Day totals still merge both sources.
	totals := data["totals"].(map[string]any)
	require.InDelta(t, 140.0, totals["revenue"], 1e-6)
	require.InDelta(t, 85.0, totals["cost"], 1e-6)
	require.InDelta(t, 55.0, totals["profit"], 1e-6)
	require.Equal(t, float64(15), totals["requests"])

	// Days without data are still present as zero rows.
	days := data["days"].([]any)
	require.Len(t, days, 2)
}

// TestCostCenterOverviewFillsEmptyRange checks the zero-filled axis and the
// first-day-of-month default range.
func TestCostCenterOverviewFillsEmptyRange(t *testing.T) {
	setupCostCenterOverviewTest(t)

	data := getCostCenterOverviewForTest(t, "start=2026-11-29&end=2026-12-02")
	days, ok := data["days"].([]any)
	require.True(t, ok)
	require.Len(t, days, 4)
	last := days[3].(map[string]any)
	require.Equal(t, "2026-12-02", last["day"])
	require.InDelta(t, 0.0, last["revenue"], 1e-9)
	require.Empty(t, last["sources"])

	totals := data["totals"].(map[string]any)
	require.Equal(t, float64(0), totals["requests"])
	require.Equal(t, float64(0), totals["days"])
}

// TestCostCenterOverviewDropsLegacyAfterFirstOverlapDay checks that only the
// legacy rows up to the first overlapping day (inclusive) count, while the
// stored rows themselves stay untouched for the record.
func TestCostCenterOverviewDropsLegacyAfterFirstOverlapDay(t *testing.T) {
	setupCostCenterOverviewTest(t)
	require.NoError(t, model.DB.Create(&[]model.CostCenterDaily{
		{Source: model.CostCenterSourceIkun2API, Day: "2026-12-10", UserId: 1, Username: "legacy", Revenue: 10, Cost: 5, Requests: 2},
		{Source: model.CostCenterSourceIkun2API, Day: "2026-12-11", UserId: 1, Username: "legacy", Revenue: 20, Cost: 8, Requests: 3},
		{Source: model.CostCenterSourceIkun2API, Day: "2026-12-12", UserId: 1, Username: "legacy", Revenue: 30, Cost: 12, Requests: 4},
		{Source: model.CostCenterSourceNewAPI, Day: "2026-12-12", UserId: 1, Username: "new", Revenue: 5, Cost: 2, Requests: 1},
		{Source: model.CostCenterSourceIkun2API, Day: "2026-12-13", UserId: 1, Username: "legacy", Revenue: 400, Cost: 100, Requests: 40},
		{Source: model.CostCenterSourceNewAPI, Day: "2026-12-13", UserId: 1, Username: "new", Revenue: 7, Cost: 3, Requests: 2},
	}).Error)

	data := getCostCenterOverviewForTest(t, "start=2026-12-10&end=2026-12-13")

	totals := data["totals"].(map[string]any)
	require.InDelta(t, 10.0+20.0+30.0+5.0+7.0, totals["revenue"], 1e-6)
	require.InDelta(t, 5.0+8.0+12.0+2.0+3.0, totals["cost"], 1e-6)
	require.Equal(t, float64(2+3+4+1+2), totals["requests"])

	// The day after the cutoff shows newapi figures only.
	days := data["days"].([]any)
	last := days[3].(map[string]any)
	require.InDelta(t, 7.0, last["revenue"], 1e-6)
	sources := last["sources"].([]any)
	require.Len(t, sources, 1)
	require.Equal(t, model.CostCenterSourceNewAPI, sources[0].(map[string]any)["source"])

	// Monthly stats follow the same cutoff.
	monthly := data["monthly"].([]any)
	require.Len(t, monthly, 1)
	m := monthly[0].(map[string]any)
	require.InDelta(t, 10.0+20.0+30.0+5.0+7.0, m["revenue"], 1e-6)

	// Source metadata reflects the effective range only.
	meta := data["meta"].(map[string]any)
	metaSources := meta["sources"].([]any)
	require.Equal(t, "2026-12-12", metaSources[0].(map[string]any)["last_day"])
	require.Equal(t, "2026-12-10", metaSources[0].(map[string]any)["first_day"])

	// Rows remain in the database untouched.
	var stored int64
	require.NoError(t, model.DB.Model(&model.CostCenterDaily{}).Count(&stored).Error)
	require.Equal(t, int64(6), stored)
}

// TestCostCenterOverviewKeepsLegacyWithoutOverlap checks that legacy history is
// all counted when newapi never overlaps it.
func TestCostCenterOverviewKeepsLegacyWithoutOverlap(t *testing.T) {
	setupCostCenterOverviewTest(t)
	require.NoError(t, model.DB.Create(&[]model.CostCenterDaily{
		{Source: model.CostCenterSourceIkun2API, Day: "2026-12-10", UserId: 1, Username: "legacy", Revenue: 10, Cost: 5, Requests: 2},
		{Source: model.CostCenterSourceIkun2API, Day: "2026-12-12", UserId: 1, Username: "legacy", Revenue: 30, Cost: 12, Requests: 4},
		{Source: model.CostCenterSourceNewAPI, Day: "2026-12-20", UserId: 1, Username: "new", Revenue: 5, Cost: 2, Requests: 1},
	}).Error)

	data := getCostCenterOverviewForTest(t, "start=2026-12-10&end=2026-12-20")
	totals := data["totals"].(map[string]any)
	require.InDelta(t, 45.0, totals["revenue"], 1e-6)
	require.InDelta(t, 19.0, totals["cost"], 1e-6)
	require.Equal(t, float64(7), totals["requests"])
}
