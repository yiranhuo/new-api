package service

import (
	"testing"

	"github.com/QuantumNous/new-api/setting"
	"github.com/QuantumNous/new-api/setting/ratio_setting"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestUserGroupGrantsAddAccessWithoutChangingGlobalGroups(t *testing.T) {
	oldUserGroups := setting.UserUsableGroups2JSONString()
	oldRatios := ratio_setting.GroupRatio2JSONString()
	t.Cleanup(func() {
		require.NoError(t, setting.UpdateUserUsableGroupsByJSONString(oldUserGroups))
		require.NoError(t, ratio_setting.UpdateGroupRatioByJSONString(oldRatios))
	})
	require.NoError(t, setting.UpdateUserUsableGroupsByJSONString(`{"default":"Default"}`))
	require.NoError(t, ratio_setting.UpdateGroupRatioByJSONString(`{"default":1,"private-models":2}`))

	groups := GetUserUsableGroupsWithUserGrants("default", []string{"private-models", "removed-group", "auto"})
	assert.Contains(t, groups, "default")
	assert.Contains(t, groups, "private-models")
	assert.NotContains(t, groups, "removed-group")
	assert.NotContains(t, groups, "auto")
	assert.False(t, IsUserSelectableGroupWithUserGrants("default", "removed-group", []string{"removed-group"}))
	assert.False(t, IsUserSelectableGroupWithUserGrants("default", "auto", []string{"auto"}))
}
