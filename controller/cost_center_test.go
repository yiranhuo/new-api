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
	require.InDelta(t, 150.0, first["revenue"], 1e-6)
	require.InDelta(t, 90.0, first["cost"], 1e-6)
	require.InDelta(t, 60.0, first["profit"], 1e-6)
	require.Equal(t, float64(13), first["requests"])
	require.Equal(t, model.CostCenterSourceNewAPI, second["source"])
	require.Equal(t, "new@example.com", second["username"])
	require.InDelta(t, 40.0, second["revenue"], 1e-6)
	require.InDelta(t, 15.0, second["profit"], 1e-6)
	require.Equal(t, float64(5), second["requests"])

	// Day totals still merge both sources.
	totals := data["totals"].(map[string]any)
	require.InDelta(t, 190.0, totals["revenue"], 1e-6)
	require.InDelta(t, 115.0, totals["cost"], 1e-6)
	require.InDelta(t, 75.0, totals["profit"], 1e-6)
	require.Equal(t, float64(18), totals["requests"])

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
