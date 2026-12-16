package model

import (
	"encoding/json"
	"fmt"
	"math"
	"sort"
	"strconv"
	"strings"

	"github.com/QuantumNous/new-api/common"
	"github.com/shopspring/decimal"
	"gorm.io/gorm"
)

const (
	BalanceHistorySourceAdminAdd      = "admin_add"
	BalanceHistorySourceAdminSubtract = "admin_subtract"
	BalanceHistorySourceAdminOverride = "admin_override"
	BalanceHistorySourceOnlineTopUp   = "online_topup"
	BalanceHistorySourceRedemption    = "redemption"
	BalanceHistorySourceOther         = "other"

	balanceHistoryMaxRowsPerSource = 10000
)

// BalanceHistoryEntry represents one historical wallet recharge or admin quota
// adjustment across all authoritative sources (admin quota logs, online top-ups,
// and used redemption codes). Admin-only DTO.
type BalanceHistoryEntry struct {
	Id               string  `json:"id"`
	Source           string  `json:"source"`
	UserId           int     `json:"user_id"`
	Username         string  `json:"username"`
	QuotaDelta       int64   `json:"quota_delta"`
	BalanceBefore    *int64  `json:"balance_before,omitempty"`
	BalanceAfter     *int64  `json:"balance_after,omitempty"`
	Money            float64 `json:"money,omitempty"`
	TradeNo          string  `json:"trade_no,omitempty"`
	PaymentMethod    string  `json:"payment_method,omitempty"`
	OperatorUsername string  `json:"operator_username,omitempty"`
	Content          string  `json:"content,omitempty"`
	CreatedAt        int64   `json:"created_at"`
	sortID           int
}

// BalanceHistorySummary aggregates totals across all matched historical entries
// (not limited to the current page).
type BalanceHistorySummary struct {
	TotalAddedQuota      int64   `json:"total_added_quota"`
	TotalSubtractedQuota int64   `json:"total_subtracted_quota"`
	NetRechargedQuota    int64   `json:"net_recharged_quota"`
	AdminAddQuota        int64   `json:"admin_add_quota"`
	AdminAddCount        int64   `json:"admin_add_count"`
	AdminSubtractQuota   int64   `json:"admin_subtract_quota"`
	AdminSubtractCount   int64   `json:"admin_subtract_count"`
	AdminOverrideDelta   int64   `json:"admin_override_delta"`
	AdminOverrideCount   int64   `json:"admin_override_count"`
	OnlineTopUpQuota     int64   `json:"online_topup_quota"`
	OnlineTopUpCount     int64   `json:"online_topup_count"`
	OnlineTopUpMoney     float64 `json:"online_topup_money"`
	RedemptionQuota      int64   `json:"redemption_quota"`
	RedemptionCount      int64   `json:"redemption_count"`
	RecordCount          int64   `json:"record_count"`
}

// BalanceHistoryQueryFilter describes admin query filters for unified balance history.
type BalanceHistoryQueryFilter struct {
	UserId   int
	Username string
	Source   string
	Keyword  string
}

// TopUpCreditedQuota returns the quota credited by a successful TopUp order,
// matching the provider-specific conversion rules in model/topup.go.
func TopUpCreditedQuota(t *TopUp) int64 {
	if t == nil {
		return 0
	}
	quotaPerUnit := common.QuotaPerUnit
	if quotaPerUnit <= 0 {
		quotaPerUnit = 500000
	}
	switch t.PaymentProvider {
	case PaymentProviderStripe:
		return decimal.NewFromFloat(t.Money).Mul(decimal.NewFromFloat(quotaPerUnit)).Round(0).IntPart()
	case PaymentProviderCreem:
		return t.Amount
	default:
		return decimal.NewFromInt(t.Amount).Mul(decimal.NewFromFloat(quotaPerUnit)).Round(0).IntPart()
	}
}

type parsedTopupLogOther struct {
	Op *struct {
		Action string         `json:"action"`
		Params map[string]any `json:"params"`
	} `json:"op"`
	AdminInfo *struct {
		AdminUsername         string `json:"admin_username"`
		CallbackPaymentMethod string `json:"callback_payment_method"`
	} `json:"admin_info"`
	ContentParts []struct {
		Message string         `json:"message"`
		Params  map[string]any `json:"params"`
	} `json:"content_parts"`
}

func extractInt64Param(params map[string]any, key string) (int64, bool) {
	if params == nil {
		return 0, false
	}
	raw, exists := params[key]
	if !exists || raw == nil {
		return 0, false
	}
	switch v := raw.(type) {
	case float64:
		if math.IsNaN(v) || math.IsInf(v, 0) {
			return 0, false
		}
		return int64(math.Round(v)), true
	case int64:
		return v, true
	case int:
		return int64(v), true
	case json.Number:
		if i, err := v.Int64(); err == nil {
			return i, true
		}
		if f, err := v.Float64(); err == nil && !math.IsNaN(f) && !math.IsInf(f, 0) {
			return int64(math.Round(f)), true
		}
	case string:
		if i, err := strconv.ParseInt(strings.TrimSpace(v), 10, 64); err == nil {
			return i, true
		}
	}
	return 0, false
}

// parseTopupLogEntry classifies one logs row with type == LogTypeTopup.
// Returns (entry, true) if this log represents a recharge/adjustment that is NOT
// already canonically stored in top_ups or redemptions (or subscription purchases).
func parseTopupLogEntry(row *Log) (BalanceHistoryEntry, bool) {
	if row == nil {
		return BalanceHistoryEntry{}, false
	}

	var parsed parsedTopupLogOther
	if strings.TrimSpace(row.Other) != "" {
		dec := json.NewDecoder(strings.NewReader(row.Other))
		dec.UseNumber()
		_ = dec.Decode(&parsed)
	}

	// 1. Admin manual quota adjustments written by controller/user_quota.go.
	if parsed.Op != nil {
		action := parsed.Op.Action
		switch action {
		case "user.quota_add", "user.quota_subtract", "user.quota_override":
			fromVal, hasFrom := extractInt64Param(parsed.Op.Params, "from")
			toVal, hasTo := extractInt64Param(parsed.Op.Params, "to")
			var delta int64
			switch {
			case hasFrom && hasTo:
				delta = toVal - fromVal
			case action == "user.quota_add":
				if q, ok := extractInt64Param(parsed.Op.Params, "quota"); ok {
					delta = q
				} else if q, ok := extractInt64Param(parsed.Op.Params, "requested_quota"); ok {
					delta = q
				}
			case action == "user.quota_subtract":
				if q, ok := extractInt64Param(parsed.Op.Params, "quota"); ok {
					delta = -q
				} else if q, ok := extractInt64Param(parsed.Op.Params, "requested_quota"); ok {
					delta = -q
				}
			}
			source := BalanceHistorySourceAdminOverride
			switch action {
			case "user.quota_add":
				source = BalanceHistorySourceAdminAdd
			case "user.quota_subtract":
				source = BalanceHistorySourceAdminSubtract
			}
			entry := BalanceHistoryEntry{
				Id:         fmt.Sprintf("log:%d", row.Id),
				Source:     source,
				UserId:     row.UserId,
				Username:   row.Username,
				QuotaDelta: delta,
				Content:    row.Content,
				CreatedAt:  row.CreatedAt,
				sortID:     row.Id,
			}
			if hasFrom {
				v := fromVal
				entry.BalanceBefore = &v
			}
			if hasTo {
				v := toVal
				entry.BalanceAfter = &v
			}
			if parsed.AdminInfo != nil {
				entry.OperatorUsername = parsed.AdminInfo.AdminUsername
			}
			return entry, true
		}
	}

	// 2. Skip logs that mirror canonical rows in top_ups / redemptions or non-wallet subscription purchases.
	if parsed.AdminInfo != nil && parsed.AdminInfo.CallbackPaymentMethod != "" {
		return BalanceHistoryEntry{}, false
	}
	for _, part := range parsed.ContentParts {
		msg := part.Message
		if strings.Contains(msg, "top-up succeeded") ||
			strings.Contains(msg, "Administrator completed the order") ||
			strings.Contains(msg, "with a redemption code") ||
			strings.Contains(msg, "Subscription purchased") {
			return BalanceHistoryEntry{}, false
		}
	}
	lowerContent := strings.ToLower(row.Content)
	if strings.Contains(lowerContent, "top-up succeeded") ||
		strings.Contains(lowerContent, "administrator completed the order") ||
		strings.Contains(lowerContent, "with a redemption code") ||
		strings.Contains(lowerContent, "subscription purchased") {
		return BalanceHistoryEntry{}, false
	}

	// 3. Fallback for legacy or direct LogTypeTopup rows carrying non-zero logs.quota.
	if row.Quota != 0 {
		entry := BalanceHistoryEntry{
			Id:         fmt.Sprintf("log:%d", row.Id),
			Source:     BalanceHistorySourceOther,
			UserId:     row.UserId,
			Username:   row.Username,
			QuotaDelta: int64(row.Quota),
			Content:    row.Content,
			CreatedAt:  row.CreatedAt,
			sortID:     row.Id,
		}
		if parsed.AdminInfo != nil {
			entry.OperatorUsername = parsed.AdminInfo.AdminUsername
		}
		return entry, true
	}

	return BalanceHistoryEntry{}, false
}

func resolveBalanceHistoryUserIDs(db *gorm.DB, filter BalanceHistoryQueryFilter) ([]int, bool, error) {
	if filter.UserId > 0 {
		return []int{filter.UserId}, true, nil
	}
	username := strings.TrimSpace(filter.Username)
	if username == "" {
		return nil, false, nil
	}
	var userIDs []int
	if err := db.Unscoped().Model(&User{}).Where("username = ?", username).Pluck("id", &userIDs).Error; err != nil {
		return nil, true, err
	}
	if len(userIDs) == 0 {
		escaped := strings.ReplaceAll(username, "!", "!!")
		escaped = strings.ReplaceAll(escaped, "%", "!%")
		escaped = strings.ReplaceAll(escaped, "_", "!_")
		pattern := "%" + escaped + "%"
		if err := db.Unscoped().Model(&User{}).
			Where("username LIKE ? ESCAPE '!' OR display_name LIKE ? ESCAPE '!'", pattern, pattern).
			Limit(200).
			Pluck("id", &userIDs).Error; err != nil {
			return nil, true, err
		}
	}
	return userIDs, true, nil
}

func matchesBalanceHistorySource(entrySource, filterSource string) bool {
	switch strings.ToLower(strings.TrimSpace(filterSource)) {
	case "", "all":
		return true
	case "admin_adjust":
		return entrySource == BalanceHistorySourceAdminAdd ||
			entrySource == BalanceHistorySourceAdminSubtract ||
			entrySource == BalanceHistorySourceAdminOverride
	default:
		return entrySource == strings.ToLower(strings.TrimSpace(filterSource))
	}
}

func matchesBalanceHistoryKeyword(entry BalanceHistoryEntry, keywordLower string) bool {
	if keywordLower == "" {
		return true
	}
	return strings.Contains(strings.ToLower(entry.Username), keywordLower) ||
		strings.Contains(strings.ToLower(entry.TradeNo), keywordLower) ||
		strings.Contains(strings.ToLower(entry.Content), keywordLower) ||
		strings.Contains(strings.ToLower(entry.OperatorUsername), keywordLower) ||
		strings.Contains(strings.ToLower(entry.PaymentMethod), keywordLower)
}

func accumulateBalanceHistorySummary(summary *BalanceHistorySummary, entry BalanceHistoryEntry) {
	summary.RecordCount++
	switch entry.Source {
	case BalanceHistorySourceAdminAdd:
		if entry.QuotaDelta >= 0 {
			summary.TotalAddedQuota += entry.QuotaDelta
			summary.AdminAddQuota += entry.QuotaDelta
		} else {
			summary.TotalSubtractedQuota += -entry.QuotaDelta
		}
		summary.AdminAddCount++
	case BalanceHistorySourceAdminSubtract:
		if entry.QuotaDelta < 0 {
			mag := -entry.QuotaDelta
			summary.TotalSubtractedQuota += mag
			summary.AdminSubtractQuota += mag
		} else {
			summary.TotalAddedQuota += entry.QuotaDelta
		}
		summary.AdminSubtractCount++
	case BalanceHistorySourceAdminOverride:
		if entry.QuotaDelta >= 0 {
			summary.TotalAddedQuota += entry.QuotaDelta
		} else {
			summary.TotalSubtractedQuota += -entry.QuotaDelta
		}
		summary.AdminOverrideDelta += entry.QuotaDelta
		summary.AdminOverrideCount++
	case BalanceHistorySourceOnlineTopUp:
		if entry.QuotaDelta >= 0 {
			summary.TotalAddedQuota += entry.QuotaDelta
			summary.OnlineTopUpQuota += entry.QuotaDelta
		} else {
			summary.TotalSubtractedQuota += -entry.QuotaDelta
		}
		summary.OnlineTopUpMoney += entry.Money
		summary.OnlineTopUpCount++
	case BalanceHistorySourceRedemption:
		if entry.QuotaDelta >= 0 {
			summary.TotalAddedQuota += entry.QuotaDelta
			summary.RedemptionQuota += entry.QuotaDelta
		} else {
			summary.TotalSubtractedQuota += -entry.QuotaDelta
		}
		summary.RedemptionCount++
	default:
		if entry.QuotaDelta >= 0 {
			summary.TotalAddedQuota += entry.QuotaDelta
		} else {
			summary.TotalSubtractedQuota += -entry.QuotaDelta
		}
	}
}

func balanceHistoryLogDB() *gorm.DB {
	if LOG_DB != nil {
		return LOG_DB
	}
	return DB
}

// QueryAdminBalanceHistory returns a unified, deduplicated, paginated timeline
// of all historical wallet recharges and admin quota adjustments, along with an
// automatically aggregated summary across the full matched filter scope.
func QueryAdminBalanceHistory(filter BalanceHistoryQueryFilter, pageInfo *common.PageInfo) ([]BalanceHistoryEntry, int64, *BalanceHistorySummary, error) {
	summary := &BalanceHistorySummary{}
	if DB == nil {
		return []BalanceHistoryEntry{}, 0, summary, nil
	}

	userIDs, hasUserFilter, err := resolveBalanceHistoryUserIDs(DB, filter)
	if err != nil {
		return nil, 0, nil, err
	}
	if hasUserFilter && len(userIDs) == 0 {
		return []BalanceHistoryEntry{}, 0, summary, nil
	}

	sourceFilter := strings.ToLower(strings.TrimSpace(filter.Source))
	wantLogs := sourceFilter == "" || sourceFilter == "all" || sourceFilter == "admin_adjust" ||
		sourceFilter == BalanceHistorySourceAdminAdd ||
		sourceFilter == BalanceHistorySourceAdminSubtract ||
		sourceFilter == BalanceHistorySourceAdminOverride ||
		sourceFilter == BalanceHistorySourceOther
	wantTopUps := sourceFilter == "" || sourceFilter == "all" || sourceFilter == BalanceHistorySourceOnlineTopUp
	wantRedemptions := sourceFilter == "" || sourceFilter == "all" || sourceFilter == BalanceHistorySourceRedemption

	entries := make([]BalanceHistoryEntry, 0, 64)

	// 1. Admin quota adjustment logs (and legacy type=1 topup logs)
	if wantLogs {
		if logDB := balanceHistoryLogDB(); logDB != nil && logDB.Migrator().HasTable(&Log{}) {
			q := logDB.Model(&Log{}).
				Select("id", "user_id", "username", "created_at", "quota", "content", "other").
				Where("type = ?", LogTypeTopup)
			if hasUserFilter {
				q = q.Where("user_id IN ?", userIDs)
			}
			var logRows []*Log
			if err := q.Order("created_at DESC, id DESC").Limit(balanceHistoryMaxRowsPerSource).Find(&logRows).Error; err != nil {
				return nil, 0, nil, err
			}
			for _, row := range logRows {
				if entry, ok := parseTopupLogEntry(row); ok {
					entries = append(entries, entry)
				}
			}
		}
	}

	// 2. Canonical successful online top-up orders
	if wantTopUps && DB.Migrator().HasTable(&TopUp{}) {
		q := DB.Model(&TopUp{}).Where("status = ?", common.TopUpStatusSuccess)
		if hasUserFilter {
			q = q.Where("user_id IN ?", userIDs)
		}
		var topupRows []*TopUp
		if err := q.Order("id DESC").Limit(balanceHistoryMaxRowsPerSource).Find(&topupRows).Error; err != nil {
			return nil, 0, nil, err
		}
		for _, row := range topupRows {
			if row == nil {
				continue
			}
			ts := row.CompleteTime
			if ts <= 0 {
				ts = row.CreateTime
			}
			pm := row.PaymentMethod
			if pm == "" {
				pm = row.PaymentProvider
			}
			entries = append(entries, BalanceHistoryEntry{
				Id:            fmt.Sprintf("topup:%d", row.Id),
				Source:        BalanceHistorySourceOnlineTopUp,
				UserId:        row.UserId,
				QuotaDelta:    TopUpCreditedQuota(row),
				Money:         row.Money,
				TradeNo:       row.TradeNo,
				PaymentMethod: pm,
				CreatedAt:     ts,
				sortID:        row.Id,
			})
		}
	}

	// 3. Canonical redeemed redemption codes (Unscoped so soft-deleted used codes stay counted)
	if wantRedemptions && DB.Migrator().HasTable(&Redemption{}) {
		q := DB.Unscoped().Model(&Redemption{}).
			Where("status = ? AND used_user_id > 0", common.RedemptionCodeStatusUsed)
		if hasUserFilter {
			q = q.Where("used_user_id IN ?", userIDs)
		}
		var redemptionRows []*Redemption
		if err := q.Order("id DESC").Limit(balanceHistoryMaxRowsPerSource).Find(&redemptionRows).Error; err != nil {
			return nil, 0, nil, err
		}
		for _, row := range redemptionRows {
			if row == nil {
				continue
			}
			ts := row.RedeemedTime
			if ts <= 0 {
				ts = row.CreatedTime
			}
			content := strings.TrimSpace(row.Name)
			if content == "" {
				content = fmt.Sprintf("Redemption #%d", row.Id)
			}
			entries = append(entries, BalanceHistoryEntry{
				Id:         fmt.Sprintf("redemption:%d", row.Id),
				Source:     BalanceHistorySourceRedemption,
				UserId:     row.UsedUserId,
				QuotaDelta: int64(row.Quota),
				Content:    content,
				CreatedAt:  ts,
				sortID:     row.Id,
			})
		}
	}

	// Enrich missing usernames from users table (including soft-deleted users)
	if len(entries) > 0 {
		missingSet := make(map[int]struct{})
		missingIDs := make([]int, 0)
		for i := range entries {
			if entries[i].Username == "" && entries[i].UserId > 0 {
				if _, ok := missingSet[entries[i].UserId]; !ok {
					missingSet[entries[i].UserId] = struct{}{}
					missingIDs = append(missingIDs, entries[i].UserId)
				}
			}
		}
		if len(missingIDs) > 0 {
			var users []struct {
				Id       int    `gorm:"column:id"`
				Username string `gorm:"column:username"`
			}
			if err := DB.Unscoped().Model(&User{}).Select("id", "username").Where("id IN ?", missingIDs).Find(&users).Error; err == nil {
				nameByID := make(map[int]string, len(users))
				for _, u := range users {
					nameByID[u.Id] = u.Username
				}
				for i := range entries {
					if entries[i].Username == "" {
						entries[i].Username = nameByID[entries[i].UserId]
					}
				}
			}
		}
	}

	// Apply source + keyword filters and compute full-scope summary
	keywordLower := strings.ToLower(strings.TrimSpace(filter.Keyword))
	filtered := make([]BalanceHistoryEntry, 0, len(entries))
	for _, entry := range entries {
		if !matchesBalanceHistorySource(entry.Source, sourceFilter) {
			continue
		}
		if !matchesBalanceHistoryKeyword(entry, keywordLower) {
			continue
		}
		accumulateBalanceHistorySummary(summary, entry)
		filtered = append(filtered, entry)
	}
	summary.NetRechargedQuota = summary.TotalAddedQuota - summary.TotalSubtractedQuota

	sort.Slice(filtered, func(i, j int) bool {
		if filtered[i].CreatedAt != filtered[j].CreatedAt {
			return filtered[i].CreatedAt > filtered[j].CreatedAt
		}
		if filtered[i].sortID != filtered[j].sortID {
			return filtered[i].sortID > filtered[j].sortID
		}
		return filtered[i].Id > filtered[j].Id
	})

	total := int64(len(filtered))
	start := 0
	pageSize := 20
	if pageInfo != nil {
		start = pageInfo.GetStartIdx()
		pageSize = pageInfo.GetPageSize()
	}
	if start >= len(filtered) {
		return []BalanceHistoryEntry{}, total, summary, nil
	}
	end := min(start+pageSize, len(filtered))
	return filtered[start:end], total, summary, nil
}

// BatchGetUsersNetRechargedQuota computes each user's cumulative net recharged
// quota across historical admin adjustments, successful online top-ups, and
// redeemed codes. Uses indexed user_id IN (...) lookups for fast admin list rendering.
func BatchGetUsersNetRechargedQuota(userIDs []int) map[int]int64 {
	result := make(map[int]int64, len(userIDs))
	if len(userIDs) == 0 || DB == nil {
		return result
	}

	// 1. Admin quota adjustments & legacy type=1 logs (uses idx_logs_user_id)
	if logDB := balanceHistoryLogDB(); logDB != nil && logDB.Migrator().HasTable(&Log{}) {
		var logRows []*Log
		if err := logDB.Model(&Log{}).
			Select("id", "user_id", "quota", "content", "other").
			Where("user_id IN ? AND type = ?", userIDs, LogTypeTopup).
			Find(&logRows).Error; err == nil {
			for _, row := range logRows {
				if entry, ok := parseTopupLogEntry(row); ok {
					result[entry.UserId] += entry.QuotaDelta
				}
			}
		}
	}

	// 2. Successful online top-ups (uses idx_top_ups_user_id)
	if DB.Migrator().HasTable(&TopUp{}) {
		var topupRows []*TopUp
		if err := DB.Model(&TopUp{}).
			Select("user_id", "amount", "money", "payment_provider").
			Where("user_id IN ? AND status = ?", userIDs, common.TopUpStatusSuccess).
			Find(&topupRows).Error; err == nil {
			for _, row := range topupRows {
				if row != nil {
					result[row.UserId] += TopUpCreditedQuota(row)
				}
			}
		}
	}

	// 3. Redeemed redemption codes (Unscoped to preserve soft-deleted history)
	if DB.Migrator().HasTable(&Redemption{}) {
		var redemptionRows []*Redemption
		if err := DB.Unscoped().Model(&Redemption{}).
			Select("used_user_id", "quota").
			Where("used_user_id IN ? AND status = ?", userIDs, common.RedemptionCodeStatusUsed).
			Find(&redemptionRows).Error; err == nil {
			for _, row := range redemptionRows {
				if row != nil && row.UsedUserId > 0 {
					result[row.UsedUserId] += int64(row.Quota)
				}
			}
		}
	}

	return result
}
