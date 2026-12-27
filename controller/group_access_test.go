package controller

import (
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/QuantumNous/new-api/common"
	"github.com/QuantumNous/new-api/setting"
	"github.com/QuantumNous/new-api/setting/ratio_setting"
	"github.com/gin-gonic/gin"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestGetGroupsReportsInheritedAccess(t *testing.T) {
	oldUsable := setting.UserUsableGroups2JSONString()
	oldRatios := ratio_setting.GroupRatio2JSONString()
	specialGroups := ratio_setting.GetGroupRatioSetting().GroupSpecialUsableGroup
	oldSpecial := specialGroups.ReadAll()
	t.Cleanup(func() {
		require.NoError(t, setting.UpdateUserUsableGroupsByJSONString(oldUsable))
		require.NoError(t, ratio_setting.UpdateGroupRatioByJSONString(oldRatios))
		specialGroups.Clear()
		specialGroups.AddAll(oldSpecial)
	})
	require.NoError(t, setting.UpdateUserUsableGroupsByJSONString(`{"public":"Public","removed":"Removed","auto":"Auto"}`))
	require.NoError(t, ratio_setting.UpdateGroupRatioByJSONString(`{"default":1,"public":1,"vip":1,"private":2,"auto":1}`))
	specialGroups.Clear()
	specialGroups.AddAll(map[string]map[string]string{"vip": {"-:public": "", "+:private": "Private"}})

	gin.SetMode(gin.TestMode)
	recorder := httptest.NewRecorder()
	context, _ := gin.CreateTestContext(recorder)
	context.Request = httptest.NewRequest(http.MethodGet, "/api/group/", nil)
	GetGroups(context)
	var response struct {
		Success         bool                `json:"success"`
		Data            []string            `json:"data"`
		InheritedGroups map[string][]string `json:"inherited_groups"`
	}
	require.NoError(t, common.Unmarshal(recorder.Body.Bytes(), &response))
	require.True(t, response.Success)
	assert.ElementsMatch(t, []string{"default", "public", "vip", "private", "auto"}, response.Data)
	assert.ElementsMatch(t, []string{"default", "public"}, response.InheritedGroups["default"])
	assert.ElementsMatch(t, []string{"vip", "private"}, response.InheritedGroups["vip"])
	assert.ElementsMatch(t, []string{"public", "private"}, response.InheritedGroups["private"])
	assert.NotContains(t, response.InheritedGroups["default"], "auto")
	assert.NotContains(t, response.InheritedGroups["default"], "removed")
}
