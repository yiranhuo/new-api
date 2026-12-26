package service

import (
	"math"
	"testing"

	"github.com/QuantumNous/new-api/setting/ratio_setting"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestUserGroupEffectiveRatioUsesBillingPrecedence(t *testing.T) {
	oldRatios := ratio_setting.GroupRatio2JSONString()
	oldSpecialRatios := ratio_setting.GroupGroupRatio2JSONString()
	t.Cleanup(func() {
		require.NoError(t, ratio_setting.UpdateGroupRatioByJSONString(oldRatios))
		require.NoError(t, ratio_setting.UpdateGroupGroupRatioByJSONString(oldSpecialRatios))
	})
	require.NoError(t, ratio_setting.UpdateGroupRatioByJSONString(`{"default":1,"private-models":2}`))
	require.NoError(t, ratio_setting.UpdateGroupGroupRatioByJSONString(`{"reseller":{"private-models":1.5}}`))

	tests := []struct {
		name           string
		userGroup      string
		userPriceRatio float64
		userGroupRatio float64
		want           float64
	}{
		{name: "per-user group rate overrides all defaults", userGroup: "reseller", userPriceRatio: 0.8, userGroupRatio: 0.5, want: 0.5},
		{name: "user-wide rate overrides special group rule", userGroup: "reseller", userPriceRatio: 0.8, want: 0.8},
		{name: "special primary-group rule overrides base group ratio", userGroup: "reseller", want: 1.5},
		{name: "base group ratio is final fallback", userGroup: "default", want: 2},
		{name: "invalid user-wide rate is ignored", userGroup: "reseller", userPriceRatio: math.Inf(1), want: 1.5},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			assert.InDelta(t, tt.want, GetUserGroupEffectiveRatio(tt.userGroup, "private-models", tt.userPriceRatio, tt.userGroupRatio), 1e-9)
		})
	}
}
