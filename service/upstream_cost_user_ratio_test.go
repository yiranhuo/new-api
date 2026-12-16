package service

import (
	"net/http/httptest"
	"testing"
	"time"

	relaycommon "github.com/QuantumNous/new-api/relay/common"
	hosttypes "github.com/QuantumNous/new-api/types"

	"github.com/gin-gonic/gin"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestUpstreamCostInvariantToUserPriceRatioAndLogPreservesGroupRatio(t *testing.T) {
	gin.SetMode(gin.TestMode)
	c, _ := gin.CreateTestContext(httptest.NewRecorder())

	// Suppose base list price is 500_000 quota ($1.00), channel upstream multiplier is 0.80 ($0.80 cost),
	// group ratio is 1.70, and user has an override price_ratio of 1.20 ($1.20 billed).
	baseQuota := 500_000.0
	groupRatio := 1.7
	userPriceRatio := 1.2
	upstreamMultiplier := 0.8

	relayInfo := &relaycommon.RelayInfo{
		UserId:                            42,
		ChannelMeta:                       &relaycommon.ChannelMeta{},
		StartTime:                         time.Now(),
		FirstResponseTime:                 time.Now(),
		ChannelUpstreamMultiplier:         upstreamMultiplier,
		ChannelUpstreamMultiplierResolved: true,
		PriceData: hosttypes.PriceData{
			ModelRatio: 1.0,
			GroupRatioInfo: hosttypes.GroupRatioInfo{
				GroupRatio:        userPriceRatio,
				BaseGroupRatio:    groupRatio,
				UserPriceRatio:    userPriceRatio,
				GroupSpecialRatio: -1,
			},
		},
	}

	billedWithOverride := int(baseQuota * userPriceRatio) // 600_000
	billedWithoutOverride := int(baseQuota * groupRatio)  // 850_000
	costWithOverride := UpstreamCostQuotaConverted(relayInfo, billedWithOverride, relayInfo.PriceData.GroupRatioInfo.GroupRatio)
	costWithoutOverride := UpstreamCostQuotaConverted(relayInfo, billedWithoutOverride, groupRatio)

	assert.Equal(t, int64(400_000), costWithOverride)
	assert.Equal(t, costWithoutOverride, costWithOverride, "upstream cost must not be polluted by user price_ratio")

	other := GenerateTextOtherInfo(
		c,
		relayInfo,
		1.0,
		relayInfo.PriceData.GroupRatioInfo.LogGroupRatio(),
		1.0,
		0,
		0,
		0,
		relayInfo.PriceData.GroupRatioInfo.GroupSpecialRatio,
	)
	require.NotNil(t, other)
	snap := other.Snapshot()
	assert.InDelta(t, groupRatio, snap["group_ratio"], 1e-9, "log group_ratio should keep original group ratio")
	assert.NotContains(t, snap, "user_price_ratio", "user_price_ratio must NOT be exposed in top-level public log fields")
	adminInfo, ok := snap["admin_info"].(map[string]any)
	require.True(t, ok, "admin_info must be populated")
	assert.InDelta(t, userPriceRatio, adminInfo["user_price_ratio"], 1e-9, "log should record user_price_ratio under admin_info")
}
