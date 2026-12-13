package service

import (
	"math"

	"github.com/QuantumNous/new-api/common"
	"github.com/QuantumNous/new-api/model"
	relaycommon "github.com/QuantumNous/new-api/relay/common"
)

// ChannelUpstreamMultiplier resolves the billing multiplier configured on a
// channel. It never fails hard: a missing channel or unparsable settings object
// simply reports "not configured". The value is cached on the relay info so the
// quota settlement and the log writer agree without re-reading channel settings.
func ChannelUpstreamMultiplier(relayInfo *relaycommon.RelayInfo, channelID int) float64 {
	if relayInfo == nil {
		return 0
	}
	if relayInfo.ChannelUpstreamMultiplierResolved {
		return relayInfo.ChannelUpstreamMultiplier
	}
	relayInfo.ChannelUpstreamMultiplierResolved = true
	if channelID <= 0 {
		return 0
	}
	channel, err := model.CacheGetChannel(channelID)
	if err != nil || channel == nil {
		return 0
	}
	multiplier := channel.GetOtherSettings().UpstreamPriceRatio
	if multiplier <= 0 || math.IsNaN(multiplier) || math.IsInf(multiplier, 0) {
		return 0
	}
	relayInfo.ChannelUpstreamMultiplier = multiplier
	return multiplier
}

// UpstreamCostQuotaConverted is the upstream's own charge for one request in
// this instance's quota unit, before the local group markup. Anchoring on quota
// keeps "cost" on the same $ scale the console already prints, so a multiplier
// of 1 means "the upstream charges what our base price says".
//
// The billed quota already includes the group ratio, so that markup is divided
// out first; the multiplier only ever scales the upstream's base charge.
func UpstreamCostQuotaConverted(relayInfo *relaycommon.RelayInfo, billedQuota int, groupRatio float64) int64 {
	if relayInfo == nil || billedQuota <= 0 {
		return 0
	}
	multiplier := relayInfo.ChannelUpstreamMultiplier
	if multiplier <= 0 || math.IsNaN(multiplier) || math.IsInf(multiplier, 0) {
		return 0
	}
	if groupRatio <= 0 || math.IsNaN(groupRatio) || math.IsInf(groupRatio, 0) {
		groupRatio = 1
	}
	base := float64(billedQuota) / groupRatio
	cost := base * multiplier
	if cost <= 0 {
		return 0
	}
	if cost > math.MaxInt32 {
		cost = math.MaxInt32
	}
	return int64(math.Round(cost))
}

// AttachUpstreamCostQuota writes the cost snapshot onto the consume log as
// admin-scoped metadata. The figure is our purchase price, not the customer's
// bill: publishing it would hand every customer the margin on each request, so
// it lands in admin_info and the user projection strips it automatically.
// Nothing is written when no multiplier is configured, so untouched channels
// keep their existing payloads byte for byte.
func AttachUpstreamCostQuota(other *model.LogOther, relayInfo *relaycommon.RelayInfo, billedQuota int, groupRatio float64) {
	if other == nil || relayInfo == nil {
		return
	}
	multiplier := relayInfo.ChannelUpstreamMultiplier
	if multiplier <= 0 {
		return
	}
	cost := UpstreamCostQuotaConverted(relayInfo, billedQuota, groupRatio)
	other.SetAdmin("upstream_cost_quota", cost)
	other.SetAdmin("upstream_price_ratio", multiplier)
	other.SetAdmin("upstream_cost_quota_per_unit", common.QuotaPerUnit)
}
