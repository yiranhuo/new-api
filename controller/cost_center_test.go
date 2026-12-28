package controller

import (
	"net/http"
	"net/http/httptest"
	"strings"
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
	prev, prevLog := model.DB, model.LOG_DB
	db, err := gorm.Open(sqlite.Open(":memory:"), &gorm.Config{})
	require.NoError(t, err)
	sqlDB, err := db.DB()
	require.NoError(t, err)
	sqlDB.SetMaxOpenConns(1)
	require.NoError(t, db.AutoMigrate(&model.CostCenterDaily{}, &model.CostCenterSyncState{}, &model.CostCenterExpense{}, &model.AuditLog{}))
	require.NoError(t, db.Create(&model.CostCenterSyncState{Key: "ikun2api_snapshot_v1", Value: "1"}).Error)
	model.DB, model.LOG_DB = db, db
	t.Cleanup(func() {
		model.DB, model.LOG_DB = prev, prevLog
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
	// Legacy figures remain included through December 14.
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

// TestCostCenterOverviewIncludesLegacyThroughDecemberFourteenth verifies the fixed legacy cutoff and continued NewAPI totals.
func TestCostCenterOverviewIncludesLegacyThroughDecemberFourteenth(t *testing.T) {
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
	require.InDelta(t, 10.0+20.0+30.0+5.0+400.0+7.0, totals["revenue"], 1e-6)
	require.InDelta(t, 5.0+8.0+12.0+2.0+100.0+3.0, totals["cost"], 1e-6)
	require.Equal(t, float64(2+3+4+1+40+2), totals["requests"])

	// Both sources remain visible through December 14.
	days := data["days"].([]any)
	last := days[3].(map[string]any)
	require.InDelta(t, 407.0, last["revenue"], 1e-6)
	sources := last["sources"].([]any)
	require.Len(t, sources, 2)

	// Monthly stats follow the selected date range.
	monthly := data["monthly"].([]any)
	require.Len(t, monthly, 1)
	m := monthly[0].(map[string]any)
	require.InDelta(t, 10.0+20.0+30.0+5.0+400.0+7.0, m["revenue"], 1e-6)

	// Source metadata reports the fixed legacy range present in the selected dates.
	meta := data["meta"].(map[string]any)
	metaSources := meta["sources"].([]any)
	require.Equal(t, "2026-12-13", metaSources[0].(map[string]any)["last_day"])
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

func TestCostCenterOverviewAppliesDailyExpensesAndRanksByDay(t *testing.T) {
	setupCostCenterOverviewTest(t)
	require.NoError(t, model.DB.Create(&[]model.CostCenterDaily{
		{Source: model.CostCenterSourceNewAPI, Day: "2026-12-15", UserId: 8, Username: "alice", Revenue: 100, Cost: 55, Requests: 5},
		{Source: model.CostCenterSourceNewAPI, Day: "2026-12-15", UserId: 9, Username: "bob", Revenue: 50, Cost: 15, Requests: 2},
		{Source: model.CostCenterSourceIkun2API, Day: "2026-12-15", UserId: 7, Username: "legacy", Revenue: 500, Cost: 100, Requests: 25},
	}).Error)
	require.NoError(t, model.CreateCostCenterExpense(&model.CostCenterExpense{Name: "Cloud GPU", Day: "2026-12-15", Amount: 20, CreatedAt: 1}))
	gin.SetMode(gin.TestMode)
	router := gin.New()
	router.GET("/cost-center/overview", GetCostCenterOverview)
	recorder := httptest.NewRecorder()
	router.ServeHTTP(recorder, httptest.NewRequest(http.MethodGet, "/cost-center/overview?start=2026-12-15&end=2026-12-16&user_day=2026-12-15", nil))
	var body map[string]any
	require.NoError(t, common.Unmarshal(recorder.Body.Bytes(), &body))
	require.Equal(t, true, body["success"])
	data := body["data"].(map[string]any)
	totals := data["totals"].(map[string]any)
	require.InDelta(t, 150, totals["revenue"], 1e-6)
	require.InDelta(t, 70, totals["cost"], 1e-6)
	require.InDelta(t, 80, totals["gross_profit"], 1e-6)
	require.InDelta(t, 20, totals["expenses"], 1e-6)
	require.InDelta(t, 60, totals["profit"], 1e-6)
	users := data["selected_day_users"].([]any)
	require.Len(t, users, 2)
	require.Equal(t, "alice", users[0].(map[string]any)["username"])
	days := data["days"].([]any)
	day := days[0].(map[string]any)
	require.InDelta(t, 80, day["gross_profit"], 1e-6)
	require.InDelta(t, 20, day["expenses"], 1e-6)
	require.InDelta(t, 60, day["profit"], 1e-6)
}

func TestCostCenterExpenseRejectsInvalidInputs(t *testing.T) {
	setupCostCenterOverviewTest(t)
	for _, body := range []string{
		`{"name":"","day":"2026-12-15","amount":1}`,
		`{"name":"GPU","day":"2026-02-30","amount":1}`,
		`{"name":"GPU","day":"2026-12-15","amount":-1}`,
		`{"name":"GPU","day":"2026-12-15","amount":1.0000001}`,
		`{"name":"GPU","day":"2026-12-15","time":"25:00:00","amount":1}`,
	} {
		recorder := httptest.NewRecorder()
		context, _ := gin.CreateTestContext(recorder)
		context.Request = httptest.NewRequest(http.MethodPost, "/cost-center/expenses", strings.NewReader(body))
		context.Request.Header.Set("Content-Type", "application/json")
		CreateCostCenterExpense(context)
		require.Equal(t, http.StatusBadRequest, recorder.Code)
	}
}

func TestCostCenterExpenseCreateAndDeleteAudit(t *testing.T) {
	setupCostCenterOverviewTest(t)
	call := func(method, path, body string) *httptest.ResponseRecorder {
		recorder := httptest.NewRecorder()
		context, _ := gin.CreateTestContext(recorder)
		context.Request = httptest.NewRequest(method, path, strings.NewReader(body))
		context.Request.Header.Set("Content-Type", "application/json")
		context.Set("id", 1)
		context.Set("role", common.RoleRootUser)
		context.Set("username", "root")
		if method == http.MethodDelete {
			context.Params = gin.Params{{Key: "id", Value: "1"}}
		}
		if method == http.MethodPost {
			CreateCostCenterExpense(context)
		} else {
			DeleteCostCenterExpense(context)
		}
		return recorder
	}
	created := call(http.MethodPost, "/cost-center/expenses", `{"name":"GPU","day":"2026-12-15","time":"14:05:09","amount":12.5}`)
	require.Equal(t, http.StatusOK, created.Code)
	expenses, err := model.ListCostCenterExpenses("2026-12-15", "2026-12-15")
	require.NoError(t, err)
	require.Len(t, expenses, 1)
	require.Equal(t, "14:05:09", expenses[0].Time)
	deleted := call(http.MethodDelete, "/cost-center/expenses/1", "")
	require.Equal(t, http.StatusOK, deleted.Code)
	var actions []model.AuditLog
	require.NoError(t, model.LOG_DB.Order("id").Find(&actions).Error)
	require.Len(t, actions, 2)
	require.Equal(t, "cost_center.expense.create", actions[0].Action)
	require.Equal(t, "cost_center.expense.delete", actions[1].Action)
}

func TestCostCenterOverviewKeepsLegacyDailyAdjustmentsOutOfUserRankings(t *testing.T) {
	setupCostCenterOverviewTest(t)
	require.NoError(t, model.DB.Where("key = ?", "ikun2api_snapshot_v1").Delete(&model.CostCenterSyncState{}).Error)
	require.NoError(t, model.InstallCostCenterIkunSnapshot(model.CostCenterIkunSnapshot(), 1))
	data := getCostCenterOverviewForTest(t, "start=2026-09-01&end=2026-12-14")
	totals := data["totals"].(map[string]any)
	require.InDelta(t, 276462.010415058, totals["revenue"], 1e-6)
	require.InDelta(t, 153814.1857377071, totals["cost"], 1e-6)
	require.Equal(t, float64(2110539), totals["requests"])
	require.Empty(t, data["users"])
}

func TestCostCenterAllTimeKeepsAllNewAPIAndBoundsOnlyLegacy(t *testing.T) {
	setupCostCenterOverviewTest(t)
	require.NoError(t, model.DB.Create(&[]model.CostCenterDaily{
		{Source: model.CostCenterSourceNewAPI, Day: "2026-08-20", UserId: 1, Revenue: 10, Cost: 4, Requests: 1},
		{Source: model.CostCenterSourceIkun2API, Day: "2026-08-31", UserId: 2, Revenue: 900, Cost: 10, Requests: 50},
		{Source: model.CostCenterSourceIkun2API, Day: "2026-09-01", UserId: 2, Revenue: 20, Cost: 8, Requests: 2},
		{Source: model.CostCenterSourceIkun2API, Day: "2026-12-14", UserId: 2, Revenue: 30, Cost: 12, Requests: 3},
		{Source: model.CostCenterSourceIkun2API, Day: "2026-12-15", UserId: 2, Revenue: 900, Cost: 10, Requests: 50},
		{Source: model.CostCenterSourceNewAPI, Day: "2026-12-15", UserId: 1, Revenue: 40, Cost: 16, Requests: 4},
		{Source: model.CostCenterSourceNewAPI, Day: "2027-01-02", UserId: 1, Revenue: 50, Cost: 20, Requests: 5},
	}).Error)
	require.NoError(t, model.CreateCostCenterExpense(&model.CostCenterExpense{Name: "Hosting", Day: "2026-08-19", Amount: 3, CreatedAt: 1}))
	data := getCostCenterOverviewForTest(t, "all=true&start=2026-12-01&end=2027-01-02&user_day=2027-01-02")
	require.Equal(t, "2026-08-19", data["start"])
	totals := data["totals"].(map[string]any)
	require.InDelta(t, 150, totals["revenue"], 1e-6)
	require.InDelta(t, 60, totals["cost"], 1e-6)
	require.InDelta(t, 87, totals["profit"], 1e-6)
	require.Equal(t, float64(15), totals["requests"])
	users := data["users"].([]any)
	require.Len(t, users, 2)
	require.Equal(t, model.CostCenterSourceNewAPI, users[0].(map[string]any)["source"])
	require.InDelta(t, 100, users[0].(map[string]any)["revenue"], 1e-6)
	dailyUsers := data["selected_day_users"].([]any)
	require.Len(t, dailyUsers, 1)
	require.InDelta(t, 50, dailyUsers[0].(map[string]any)["revenue"], 1e-6)
}
