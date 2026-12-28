package controller

import (
	"errors"
	"math"
	"net/http"
	"sort"
	"strconv"
	"strings"
	"time"

	"github.com/QuantumNous/new-api/common"
	"github.com/QuantumNous/new-api/model"
	"github.com/gin-gonic/gin"
	"gorm.io/gorm"
)

type costCenterDayPoint struct {
	Day         string  `json:"day"`
	Revenue     float64 `json:"revenue"`
	Cost        float64 `json:"cost"`
	Profit      float64 `json:"profit"`
	GrossProfit float64 `json:"gross_profit"`
	Expenses    float64 `json:"expenses"`
	Margin      float64 `json:"margin"`
	Requests    int64   `json:"requests"`
}

type costCenterSourcePoint struct {
	Source   string  `json:"source"`
	Revenue  float64 `json:"revenue"`
	Cost     float64 `json:"cost"`
	Profit   float64 `json:"profit"`
	Requests int64   `json:"requests"`
}

type costCenterDayRow struct {
	Day         string                  `json:"day"`
	Revenue     float64                 `json:"revenue"`
	Cost        float64                 `json:"cost"`
	Profit      float64                 `json:"profit"`
	GrossProfit float64                 `json:"gross_profit"`
	Expenses    float64                 `json:"expenses"`
	Margin      float64                 `json:"margin"`
	Requests    int64                   `json:"requests"`
	Sources     []costCenterSourcePoint `json:"sources"`
}

type costCenterTotals struct {
	GrossProfit float64 `json:"gross_profit"`
	Expenses    float64 `json:"expenses"`
	Revenue     float64 `json:"revenue"`
	Cost        float64 `json:"cost"`
	Profit      float64 `json:"profit"`
	Margin      float64 `json:"margin"`
	Requests    int64   `json:"requests"`
	Days        int     `json:"days"`
}

type costCenterMonthPoint struct {
	Month    string  `json:"month"`
	Revenue  float64 `json:"revenue"`
	Cost     float64 `json:"cost"`
	Expenses float64 `json:"expenses"`
	Profit   float64 `json:"profit"`
	Margin   float64 `json:"margin"`
	Requests int64   `json:"requests"`
	Days     int     `json:"days"`
}

type costCenterUserPoint struct {
	UserId   int     `json:"user_id"`
	Source   string  `json:"source"`
	Username string  `json:"username"`
	Revenue  float64 `json:"revenue"`
	Cost     float64 `json:"cost"`
	Profit   float64 `json:"profit"`
	Margin   float64 `json:"margin"`
	Requests int64   `json:"requests"`
}

type costCenterSourceMeta struct {
	Source   string `json:"source"`
	FirstDay string `json:"first_day"`
	LastDay  string `json:"last_day"`
	Users    int    `json:"users"`
	Days     int    `json:"days"`
}

type costCenterMeta struct {
	LegacyStart           string                 `json:"legacy_start"`
	LegacyEnd             string                 `json:"legacy_end"`
	LegacyUserDetailStart string                 `json:"legacy_user_detail_start"`
	LastSyncAt            int64                  `json:"last_sync_at"`
	BackfillDone          bool                   `json:"backfill_done"`
	LastError             string                 `json:"last_error"`
	Sources               []costCenterSourceMeta `json:"sources"`
}

func costCenterLocation() *time.Location {
	loc, err := time.LoadLocation("Asia/Shanghai")
	if err != nil {
		return time.FixedZone("CST", 8*3600)
	}
	return loc
}

func costCenterMargin(profit float64, revenue float64) float64 {
	if revenue <= 0 {
		return 0
	}
	return round2(profit / revenue * 100)
}

func round2(v float64) float64 {
	return float64(int64(v*100+sign(v)*0.5)) / 100
}

func sign(v float64) float64 {
	if v > 0 {
		return 1
	}
	if v < 0 {
		return -1
	}
	return 0
}

func roundUSD(v float64) float64 {
	return float64(int64(v*1e6+sign(v)*0.5)) / 1e6
}

// GetCostCenterOverview returns daily, monthly, per-user and per-source cost
// center statistics for the requested day range (inclusive, YYYY-MM-DD).
func GetCostCenterOverview(c *gin.Context) {
	loc := costCenterLocation()
	now := time.Now().In(loc)
	end := strings.TrimSpace(c.Query("end"))
	start := strings.TrimSpace(c.Query("start"))
	if end == "" {
		end = now.Format("2006-01-02")
	}
	if start == "" {
		start = time.Date(now.Year(), now.Month(), 1, 0, 0, 0, 0, loc).Format("2006-01-02")
	}
	if _, err := time.ParseInLocation("2006-01-02", start, loc); err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"success": false, "message": "invalid start date"})
		return
	}
	if _, err := time.ParseInLocation("2006-01-02", end, loc); err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"success": false, "message": "invalid end date"})
		return
	}
	if start > end {
		start, end = end, start
	}
	allTime := c.Query("all") == "true"
	allRows, err := model.GetAllCostCenterDaily()
	if err != nil {
		common.ApiError(c, err)
		return
	}
	// Only legacy rows are bounded by the fixed historical import window.
	allRows = filterCostCenterLegacyRange(allRows)
	expenseStart := start
	if allTime {
		expenseStart = "0001-01-01"
	}
	expenses, err := model.ListCostCenterExpenses(expenseStart, end)
	if err != nil {
		common.ApiError(c, err)
		return
	}
	if allTime {
		start = end
		for _, row := range allRows {
			if row.Day <= end && row.Day < start {
				start = row.Day
			}
		}
		for _, expense := range expenses {
			if expense.Day < start {
				start = expense.Day
			}
		}
	}
	startDate, _ := time.ParseInLocation("2006-01-02", start, loc)
	endDate, _ := time.ParseInLocation("2006-01-02", end, loc)
	if !allTime && endDate.After(startDate.AddDate(10, 0, 0)) {
		c.JSON(http.StatusBadRequest, gin.H{"success": false, "message": "date range cannot exceed 10 years"})
		return
	}
	rows := make([]model.CostCenterDaily, 0, len(allRows))
	for _, row := range allRows {
		if row.Day >= start && row.Day <= end {
			rows = append(rows, row)
		}
	}
	states, err := model.GetCostCenterSyncStates()
	if err != nil {
		common.ApiError(c, err)
		return
	}

	selectedUserDay := strings.TrimSpace(c.Query("user_day"))
	selectedDayUsers := make(map[string]*costCenterUserPoint)

	// Daily buckets
	type dayAgg struct {
		expenses float64
		revenue  float64
		cost     float64
		requests int64
		sources  map[string]*costCenterSourcePoint
	}
	dayMap := make(map[string]*dayAgg)
	// User ids are only meaningful inside one source database: the two
	// platforms share ids such as 1 and 2 but they are different accounts, so
	// the per-user aggregation must be keyed by source as well.
	userMap := make(map[string]*costCenterUserPoint)
	var totalRevenue, totalCost, totalExpenses float64
	var totalRequests int64
	for _, row := range rows {
		d, ok := dayMap[row.Day]
		if !ok {
			d = &dayAgg{sources: make(map[string]*costCenterSourcePoint)}
			dayMap[row.Day] = d
		}
		d.revenue += row.Revenue
		d.cost += row.Cost
		d.requests += row.Requests
		src, ok := d.sources[row.Source]
		if !ok {
			src = &costCenterSourcePoint{Source: row.Source}
			d.sources[row.Source] = src
		}
		src.Revenue += row.Revenue
		src.Cost += row.Cost
		src.Requests += row.Requests

		totalRevenue += row.Revenue
		totalCost += row.Cost
		totalRequests += row.Requests

		if row.UserId < 0 {
			continue
		}
		userKey := row.Source + "|" + strconv.Itoa(row.UserId)
		u, ok := userMap[userKey]
		if !ok {
			u = &costCenterUserPoint{UserId: row.UserId, Source: row.Source, Username: row.Username}
			userMap[userKey] = u
		}
		if row.Username != "" {
			u.Username = row.Username
		}
		u.Revenue += row.Revenue
		u.Cost += row.Cost
		u.Requests += row.Requests
		if row.Day == selectedUserDay {
			dayUser, exists := selectedDayUsers[userKey]
			if !exists {
				dayUser = &costCenterUserPoint{UserId: row.UserId, Source: row.Source, Username: row.Username}
				selectedDayUsers[userKey] = dayUser
			}
			dayUser.Revenue += row.Revenue
			dayUser.Cost += row.Cost
			dayUser.Requests += row.Requests
		}
	}

	for _, expense := range expenses {
		d := dayMap[expense.Day]
		if d == nil {
			d = &dayAgg{sources: make(map[string]*costCenterSourcePoint)}
			dayMap[expense.Day] = d
		}
		d.expenses += expense.Amount
	}

	// Fill every day in range so the calendar and charts have a continuous axis.
	startT, _ := time.ParseInLocation("2006-01-02", start, loc)
	endT, _ := time.ParseInLocation("2006-01-02", end, loc)
	dayRows := make([]costCenterDayRow, 0, 366)
	for d := startT; !d.After(endT); d = d.AddDate(0, 0, 1) {
		key := d.Format("2006-01-02")
		agg := dayMap[key]
		row := costCenterDayRow{Day: key}
		if agg != nil {
			row.Revenue = roundUSD(agg.revenue)
			row.Cost = roundUSD(agg.cost)
			row.GrossProfit = roundUSD(agg.revenue - agg.cost)
			row.Expenses = roundUSD(agg.expenses)
			row.Profit = roundUSD(agg.revenue - agg.cost - agg.expenses)
			row.Margin = costCenterMargin(agg.revenue-agg.cost-agg.expenses, agg.revenue)
			row.Requests = agg.requests
			totalExpenses += agg.expenses
			row.Sources = make([]costCenterSourcePoint, 0, len(agg.sources))
			for _, s := range agg.sources {
				row.Sources = append(row.Sources, costCenterSourcePoint{
					Source:   s.Source,
					Revenue:  roundUSD(s.Revenue),
					Cost:     roundUSD(s.Cost),
					Profit:   roundUSD(s.Revenue - s.Cost),
					Requests: s.Requests,
				})
			}
			sort.Slice(row.Sources, func(i, j int) bool { return row.Sources[i].Source < row.Sources[j].Source })
		} else {
			row.Sources = []costCenterSourcePoint{}
		}
		dayRows = append(dayRows, row)
	}

	profit := totalRevenue - totalCost
	totals := costCenterTotals{
		GrossProfit: roundUSD(totalRevenue - totalCost),
		Expenses:    roundUSD(totalExpenses),
		Revenue:     roundUSD(totalRevenue),
		Cost:        roundUSD(totalCost),
		Profit:      roundUSD(profit - totalExpenses),
		Margin:      costCenterMargin(profit-totalExpenses, totalRevenue),
		Requests:    totalRequests,
		Days:        countActiveDays(dayRows),
	}

	users := make([]costCenterUserPoint, 0, len(userMap))
	for _, u := range userMap {
		users = append(users, costCenterUserPoint{
			UserId:   u.UserId,
			Source:   u.Source,
			Username: u.Username,
			Revenue:  roundUSD(u.Revenue),
			Cost:     roundUSD(u.Cost),
			Profit:   roundUSD(u.Revenue - u.Cost),
			Margin:   costCenterMargin(u.Revenue-u.Cost, u.Revenue),
			Requests: u.Requests,
		})
	}
	sort.Slice(users, func(i, j int) bool {
		if users[i].Revenue != users[j].Revenue {
			return users[i].Revenue > users[j].Revenue
		}
		if users[i].Cost != users[j].Cost {
			return users[i].Cost > users[j].Cost
		}
		if users[i].Source != users[j].Source {
			return users[i].Source < users[j].Source
		}
		return users[i].UserId < users[j].UserId
	})

	// Monthly stats follow the currently selected range.
	type monthAgg struct {
		revenue  float64
		cost     float64
		expenses float64
		requests int64
		days     map[string]struct{}
	}
	monthMap := make(map[string]*monthAgg)
	for _, row := range rows {
		if len(row.Day) < 7 {
			continue
		}
		month := row.Day[:7]
		m, ok := monthMap[month]
		if !ok {
			m = &monthAgg{days: make(map[string]struct{})}
			monthMap[month] = m
		}
		m.revenue += row.Revenue
		m.cost += row.Cost
		m.requests += row.Requests
		m.days[row.Day] = struct{}{}
	}
	for _, expense := range expenses {
		if len(expense.Day) >= 7 {
			month := expense.Day[:7]
			m := monthMap[month]
			if m == nil {
				m = &monthAgg{days: make(map[string]struct{})}
				monthMap[month] = m
			}
			m.expenses += expense.Amount
			m.days[expense.Day] = struct{}{}
		}
	}
	months := make([]string, 0, len(monthMap))
	for month := range monthMap {
		months = append(months, month)
	}
	sort.Strings(months)
	monthly := make([]costCenterMonthPoint, 0, len(months))
	for _, month := range months {
		m := monthMap[month]
		p := m.revenue - m.cost - m.expenses
		monthly = append(monthly, costCenterMonthPoint{
			Month:    month,
			Revenue:  roundUSD(m.revenue),
			Cost:     roundUSD(m.cost),
			Expenses: roundUSD(m.expenses),
			Profit:   roundUSD(p),
			Margin:   costCenterMargin(p, m.revenue),
			Requests: m.requests,
			Days:     len(m.days),
		})
	}

	// Source metadata over all data.
	type sourceAgg struct {
		first string
		last  string
		days  map[string]struct{}
		users map[int]struct{}
	}
	srcMap := make(map[string]*sourceAgg)
	for _, row := range allRows {
		s, ok := srcMap[row.Source]
		if !ok {
			s = &sourceAgg{days: make(map[string]struct{}), users: make(map[int]struct{})}
			srcMap[row.Source] = s
		}
		if s.first == "" || row.Day < s.first {
			s.first = row.Day
		}
		if s.last == "" || row.Day > s.last {
			s.last = row.Day
		}
		s.days[row.Day] = struct{}{}
		if row.UserId >= 0 {
			s.users[row.UserId] = struct{}{}
		}
	}
	names := []string{model.CostCenterSourceIkun2API, model.CostCenterSourceNewAPI}
	sources := make([]costCenterSourceMeta, 0, len(srcMap))
	for _, name := range names {
		s, ok := srcMap[name]
		if !ok {
			sources = append(sources, costCenterSourceMeta{Source: name})
			continue
		}
		sources = append(sources, costCenterSourceMeta{Source: name, FirstDay: s.first, LastDay: s.last, Days: len(s.days), Users: len(s.users)})
	}

	var lastSync int64
	if raw := states["newapi_synced_at"]; raw != "" {
		for _, ch := range raw {
			if ch < '0' || ch > '9' {
				lastSync = 0
				break
			}
			lastSync = lastSync*10 + int64(ch-'0')
		}
	}
	meta := costCenterMeta{
		LegacyStart:           "2026-09-01",
		LegacyEnd:             "2026-12-14",
		LegacyUserDetailStart: "2026-09-23",
		LastSyncAt:            lastSync,
		BackfillDone:          states["newapi_backfill_done"] == "1",
		LastError:             states["newapi_last_error"],
		Sources:               sources,
	}

	c.JSON(http.StatusOK, gin.H{
		"success": true,
		"message": "",
		"data": gin.H{
			"start":              start,
			"selected_day":       selectedUserDay,
			"end":                end,
			"days":               dayRows,
			"totals":             totals,
			"monthly":            monthly,
			"users":              users,
			"selected_day_users": costCenterUserRows(selectedDayUsers),
			"expenses":           expenses,
			"meta":               meta,
		},
	})
}

func filterCostCenterLegacyRange(rows []model.CostCenterDaily) []model.CostCenterDaily {
	kept := make([]model.CostCenterDaily, 0, len(rows))
	for _, row := range rows {
		if row.Source == model.CostCenterSourceIkun2API && (row.Day < "2026-09-01" || row.Day > "2026-12-14") {
			continue
		}
		kept = append(kept, row)
	}
	return kept
}

func costCenterUserRows(userMap map[string]*costCenterUserPoint) []costCenterUserPoint {
	users := make([]costCenterUserPoint, 0, len(userMap))
	for _, u := range userMap {
		users = append(users, costCenterUserPoint{UserId: u.UserId, Source: u.Source, Username: u.Username, Revenue: roundUSD(u.Revenue), Cost: roundUSD(u.Cost), Profit: roundUSD(u.Revenue - u.Cost), Margin: costCenterMargin(u.Revenue-u.Cost, u.Revenue), Requests: u.Requests})
	}
	sort.Slice(users, func(i, j int) bool {
		if users[i].Revenue != users[j].Revenue {
			return users[i].Revenue > users[j].Revenue
		}
		if users[i].Profit != users[j].Profit {
			return users[i].Profit > users[j].Profit
		}
		return users[i].UserId < users[j].UserId
	})
	return users
}

func ListCostCenterExpenses(c *gin.Context) {
	start, end := strings.TrimSpace(c.Query("start")), strings.TrimSpace(c.Query("end"))
	loc := costCenterLocation()
	if _, err := time.ParseInLocation("2006-01-02", start, loc); err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"success": false, "message": "invalid start date"})
		return
	}
	if _, err := time.ParseInLocation("2006-01-02", end, loc); err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"success": false, "message": "invalid end date"})
		return
	}
	rows, err := model.ListCostCenterExpenses(start, end)
	if err != nil {
		common.ApiError(c, err)
		return
	}
	common.ApiSuccess(c, rows)
}

type createCostCenterExpenseRequest struct {
	Name   string  `json:"name"`
	Day    string  `json:"day"`
	Time   string  `json:"time"`
	Amount float64 `json:"amount"`
	Note   string  `json:"note"`
}

func CreateCostCenterExpense(c *gin.Context) {
	var req createCostCenterExpenseRequest
	if err := c.ShouldBindJSON(&req); err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"success": false, "message": "invalid expense"})
		return
	}
	req.Name = strings.TrimSpace(req.Name)
	req.Note = strings.TrimSpace(req.Note)
	if req.Name == "" || len([]rune(req.Name)) > 100 || len([]rune(req.Note)) > 500 || req.Amount <= 0 || math.IsNaN(req.Amount) || math.IsInf(req.Amount, 0) || req.Amount > 100000000 || math.Round(req.Amount*1e6) != req.Amount*1e6 {
		c.JSON(http.StatusBadRequest, gin.H{"success": false, "message": "invalid expense"})
		return
	}
	if _, err := time.ParseInLocation("2006-01-02", req.Day, costCenterLocation()); err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"success": false, "message": "invalid expense day"})
		return
	}
	if req.Time != "" {
		if _, err := time.Parse("15:04:05", req.Time); err != nil {
			c.JSON(http.StatusBadRequest, gin.H{"success": false, "message": "invalid expense time"})
			return
		}
	}
	row := model.CostCenterExpense{Name: req.Name, Day: req.Day, Time: req.Time, Amount: req.Amount, Note: req.Note, CreatedBy: c.GetInt("id"), CreatedAt: time.Now().Unix()}
	if err := model.CreateCostCenterExpense(&row); err != nil {
		common.ApiError(c, err)
		return
	}
	model.RecordAuditLog(c, model.AuditLog{
		UserId: c.GetInt("id"), Username: c.GetString("username"), ActorRole: c.GetInt("role"),
		Category: model.AuditCategoryOperation, Action: "cost_center.expense.create", Success: true,
		Content: row.Name,
		Other:   model.AuditOther{Op: &model.AuditOperation{Action: "create", Params: model.AuditFields{"expense_id": row.Id, "day": row.Day, "amount": row.Amount}}},
	})
	common.ApiSuccess(c, row)
}

func DeleteCostCenterExpense(c *gin.Context) {
	id, err := strconv.Atoi(c.Param("id"))
	if err != nil || id <= 0 {
		c.JSON(http.StatusBadRequest, gin.H{"success": false, "message": "invalid expense id"})
		return
	}
	if err := model.DeleteCostCenterExpense(id); err != nil {
		if errors.Is(err, gorm.ErrRecordNotFound) {
			c.JSON(http.StatusNotFound, gin.H{"success": false, "message": "expense not found"})
			return
		}
		common.ApiError(c, err)
		return
	}
	model.RecordAuditLog(c, model.AuditLog{
		UserId: c.GetInt("id"), Username: c.GetString("username"), ActorRole: c.GetInt("role"),
		Category: model.AuditCategoryOperation, Action: "cost_center.expense.delete", Success: true,
		Other: model.AuditOther{Op: &model.AuditOperation{Action: "delete", Params: model.AuditFields{"expense_id": id}}},
	})
	common.ApiSuccess(c, nil)
}

func countActiveDays(rows []costCenterDayRow) int {
	n := 0
	for _, row := range rows {
		if row.Requests > 0 || row.Revenue != 0 || row.Cost != 0 || row.Expenses > 0 {
			n++
		}
	}
	return n
}
