package controller

import (
	"net/http"
	"sort"
	"strconv"
	"strings"
	"time"

	"github.com/QuantumNous/new-api/common"
	"github.com/QuantumNous/new-api/model"
	"github.com/QuantumNous/new-api/service"
	"github.com/gin-gonic/gin"
)

type costCenterDayPoint struct {
	Day      string  `json:"day"`
	Revenue  float64 `json:"revenue"`
	Cost     float64 `json:"cost"`
	Profit   float64 `json:"profit"`
	Margin   float64 `json:"margin"`
	Requests int64   `json:"requests"`
}

type costCenterSourcePoint struct {
	Source   string  `json:"source"`
	Revenue  float64 `json:"revenue"`
	Cost     float64 `json:"cost"`
	Profit   float64 `json:"profit"`
	Requests int64   `json:"requests"`
}

type costCenterDayRow struct {
	Day      string                  `json:"day"`
	Revenue  float64                 `json:"revenue"`
	Cost     float64                 `json:"cost"`
	Profit   float64                 `json:"profit"`
	Margin   float64                 `json:"margin"`
	Requests int64                   `json:"requests"`
	Sources  []costCenterSourcePoint `json:"sources"`
}

type costCenterTotals struct {
	Revenue  float64 `json:"revenue"`
	Cost     float64 `json:"cost"`
	Profit   float64 `json:"profit"`
	Margin   float64 `json:"margin"`
	Requests int64   `json:"requests"`
	Days     int     `json:"days"`
}

type costCenterMonthPoint struct {
	Month    string  `json:"month"`
	Revenue  float64 `json:"revenue"`
	Cost     float64 `json:"cost"`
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
	LastSyncAt   int64                  `json:"last_sync_at"`
	BackfillDone bool                   `json:"backfill_done"`
	LastError    string                 `json:"last_error"`
	Sources      []costCenterSourceMeta `json:"sources"`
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
	rows, err := model.GetCostCenterDailyBetween(start, end)
	if err != nil {
		common.ApiError(c, err)
		return
	}
	allRows, err := model.GetAllCostCenterDaily()
	if err != nil {
		common.ApiError(c, err)
		return
	}
	states, _ := model.GetCostCenterSyncStates()

	// Daily buckets
	type dayAgg struct {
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
	var totalRevenue, totalCost float64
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
			row.Profit = roundUSD(agg.revenue - agg.cost)
			row.Margin = costCenterMargin(agg.revenue-agg.cost, agg.revenue)
			row.Requests = agg.requests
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
	margin := 0.0
	if totalRevenue > 0 {
		margin = profit / totalRevenue * 100
	}
	totals := costCenterTotals{
		Revenue:  roundUSD(totalRevenue),
		Cost:     roundUSD(totalCost),
		Profit:   roundUSD(profit),
		Margin:   round2(margin),
		Requests: totalRequests,
		Days:     countActiveDays(dayRows),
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

	// Monthly stats over the full history.
	type monthAgg struct {
		revenue  float64
		cost     float64
		requests int64
		days     map[string]struct{}
	}
	monthMap := make(map[string]*monthAgg)
	for _, row := range allRows {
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
	months := make([]string, 0, len(monthMap))
	for month := range monthMap {
		months = append(months, month)
	}
	sort.Strings(months)
	monthly := make([]costCenterMonthPoint, 0, len(months))
	for _, month := range months {
		m := monthMap[month]
		p := m.revenue - m.cost
		monthly = append(monthly, costCenterMonthPoint{
			Month:    month,
			Revenue:  roundUSD(m.revenue),
			Cost:     roundUSD(m.cost),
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
		s.users[row.UserId] = struct{}{}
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
		LastSyncAt:   lastSync,
		BackfillDone: states["newapi_backfill_done"] == "1",
		LastError:    states["newapi_last_error"],
		Sources:      sources,
	}

	c.JSON(http.StatusOK, gin.H{
		"success": true,
		"message": "",
		"data": gin.H{
			"start":   start,
			"end":     end,
			"days":    dayRows,
			"totals":  totals,
			"monthly": monthly,
			"users":   users,
			"meta":    meta,
		},
	})
}

func countActiveDays(rows []costCenterDayRow) int {
	n := 0
	for _, row := range rows {
		if row.Requests > 0 || row.Revenue != 0 || row.Cost != 0 {
			n++
		}
	}
	return n
}

type costCenterImportPoint struct {
	Day      string  `json:"day"`
	UserId   int     `json:"user_id"`
	Username string  `json:"username"`
	Revenue  float64 `json:"revenue"`
	Cost     float64 `json:"cost"`
	Requests int64   `json:"requests"`
}

type costCenterImportRequest struct {
	Source string                  `json:"source"`
	Rows   []costCenterImportPoint `json:"rows"`
}

// ImportCostCenterHistory stores static daily figures from the legacy
// ikun2api platform. Only the "ikun2api" source id is accepted.
func ImportCostCenterHistory(c *gin.Context) {
	var req costCenterImportRequest
	if err := c.ShouldBindJSON(&req); err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"success": false, "message": err.Error()})
		return
	}
	if req.Source != model.CostCenterSourceIkun2API {
		c.JSON(http.StatusBadRequest, gin.H{"success": false, "message": "unsupported source"})
		return
	}
	if len(req.Rows) == 0 {
		c.JSON(http.StatusOK, gin.H{"success": true, "message": "", "data": gin.H{"imported": 0}})
		return
	}
	rows := make([]model.CostCenterDaily, 0, len(req.Rows))
	for _, r := range req.Rows {
		if _, err := time.Parse("2006-01-02", r.Day); err != nil {
			c.JSON(http.StatusBadRequest, gin.H{"success": false, "message": "invalid day: " + r.Day})
			return
		}
		username := r.Username
		if username == "" {
			username = "user-" + strconv.Itoa(r.UserId)
		}
		rows = append(rows, model.CostCenterDaily{
			Source:   model.CostCenterSourceIkun2API,
			Day:      r.Day,
			UserId:   r.UserId,
			Username: username,
			Revenue:  r.Revenue,
			Cost:     r.Cost,
			Requests: r.Requests,
		})
	}
	if err := service.ImportCostCenterRows(rows); err != nil {
		common.ApiError(c, err)
		return
	}
	c.JSON(http.StatusOK, gin.H{"success": true, "message": "", "data": gin.H{"imported": len(rows)}})
}
