package service

import (
	"net/http/httptest"
	"testing"

	"github.com/QuantumNous/new-api/common"
	"github.com/QuantumNous/new-api/constant"
	"github.com/QuantumNous/new-api/model"
	"github.com/QuantumNous/new-api/setting"
	"github.com/QuantumNous/new-api/setting/ratio_setting"
	"github.com/QuantumNous/new-api/setting/system_setting"

	"github.com/gin-gonic/gin"
	"github.com/glebarez/sqlite"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"gorm.io/gorm"
)

func setupUserChannelRouteTestDB(t *testing.T) *gorm.DB {
	t.Helper()
	db, err := gorm.Open(sqlite.Open(":memory:"), &gorm.Config{})
	require.NoError(t, err)
	sqlDB, err := db.DB()
	require.NoError(t, err)
	sqlDB.SetMaxOpenConns(1)
	t.Cleanup(func() { _ = sqlDB.Close() })

	oldDB := model.DB
	oldMemCache := common.MemoryCacheEnabled
	oldFallback := system_setting.GetUserChannelRoutingSettings().FallbackToDefault

	model.DB = db
	common.MemoryCacheEnabled = true
	system_setting.GetUserChannelRoutingSettings().FallbackToDefault = false
	model.ClearUserChannelRouteCache()

	t.Cleanup(func() {
		model.DB = oldDB
		common.MemoryCacheEnabled = oldMemCache
		system_setting.GetUserChannelRoutingSettings().FallbackToDefault = oldFallback
		model.ClearUserChannelRouteCache()
		if oldDB != nil {
			model.InitChannelCache()
		}
	})

	require.NoError(t, db.AutoMigrate(&model.User{}, &model.Channel{}, &model.Ability{}, &model.UserChannelRoute{}))
	return db
}

func TestUserChannelRoutingSelectionIsolationAndFallback(t *testing.T) {
	gin.SetMode(gin.TestMode)
	db := setupUserChannelRouteTestDB(t)

	userA := model.User{Username: "user_a", Password: "hashedpassword", Group: "vip", AffCode: "aff_a"}
	userB := model.User{Username: "user_b", Password: "hashedpassword", Group: "vip", AffCode: "aff_b"}
	userC := model.User{Username: "user_c", Password: "hashedpassword", Group: "vip", AffCode: "aff_c"}
	require.NoError(t, db.Create(&userA).Error)
	require.NoError(t, db.Create(&userB).Error)
	require.NoError(t, db.Create(&userC).Error)

	// C1, C2: assigned to A (C1 exclusive); C3: assigned to B (exclusive); C4: shared public in vip; C5: different group "other"
	ch1 := model.Channel{Name: "ch1-a-exclusive", Type: 1, Key: "k1", Status: common.ChannelStatusEnabled, Group: "vip", Models: "claude-sonnet-4", OtherSettings: `{"exclusive_users_only":true}`}
	ch2 := model.Channel{Name: "ch2-a-shared", Type: 1, Key: "k2", Status: common.ChannelStatusEnabled, Group: "vip", Models: "claude-sonnet-4"}
	ch3 := model.Channel{Name: "ch3-b-exclusive", Type: 1, Key: "k3", Status: common.ChannelStatusEnabled, Group: "vip", Models: "claude-sonnet-4", OtherSettings: `{"exclusive_users_only":true}`}
	ch4 := model.Channel{Name: "ch4-public", Type: 1, Key: "k4", Status: common.ChannelStatusEnabled, Group: "vip", Models: "claude-sonnet-4"}
	ch5 := model.Channel{Name: "ch5-other-group", Type: 1, Key: "k5", Status: common.ChannelStatusEnabled, Group: "other", Models: "claude-sonnet-4"}
	for _, ch := range []*model.Channel{&ch1, &ch2, &ch3, &ch4, &ch5} {
		require.NoError(t, db.Create(ch).Error)
		require.NoError(t, ch.AddAbilities(db))
	}
	model.InitChannelCache()

	require.NoError(t, model.ReplaceUserChannelRoutes(userA.Id, []int{ch1.Id, ch2.Id, ch5.Id}))
	require.NoError(t, model.ReplaceUserChannelRoutes(userB.Id, []int{ch3.Id}))

	t.Run("user A only routes to assigned channels in current group", func(t *testing.T) {
		seen := map[int]bool{}
		for range 20 {
			c, _ := gin.CreateTestContext(httptest.NewRecorder())
			c.Set("id", userA.Id)
			retry := 0
			ch, _, selectErr := SelectChannelForRequest(c, "claude-sonnet-4", &RetryParam{
				Ctx:        c,
				TokenGroup: "vip",
				ModelName:  "claude-sonnet-4",
				Retry:      &retry,
			})
			require.Nil(t, selectErr)
			require.NotNil(t, ch)
			assert.Contains(t, []int{ch1.Id, ch2.Id}, ch.Id)
			seen[ch.Id] = true
		}
		assert.False(t, seen[ch3.Id])
		assert.False(t, seen[ch4.Id])
		assert.False(t, seen[ch5.Id])
	})

	t.Run("user B is isolated to ch3 only", func(t *testing.T) {
		for range 10 {
			c, _ := gin.CreateTestContext(httptest.NewRecorder())
			c.Set("id", userB.Id)
			retry := 0
			ch, _, selectErr := SelectChannelForRequest(c, "claude-sonnet-4", &RetryParam{
				Ctx:        c,
				TokenGroup: "vip",
				ModelName:  "claude-sonnet-4",
				Retry:      &retry,
			})
			require.Nil(t, selectErr)
			require.NotNil(t, ch)
			assert.Equal(t, ch3.Id, ch.Id)
		}
	})

	t.Run("unassigned user C skips exclusive channels ch1 and ch3", func(t *testing.T) {
		for range 30 {
			c, _ := gin.CreateTestContext(httptest.NewRecorder())
			c.Set("id", userC.Id)
			retry := 0
			ch, _, selectErr := SelectChannelForRequest(c, "claude-sonnet-4", &RetryParam{
				Ctx:        c,
				TokenGroup: "vip",
				ModelName:  "claude-sonnet-4",
				Retry:      &retry,
			})
			require.Nil(t, selectErr)
			require.NotNil(t, ch)
			assert.Contains(t, []int{ch2.Id, ch4.Id}, ch.Id)
			assert.NotEqual(t, ch1.Id, ch.Id)
			assert.NotEqual(t, ch3.Id, ch.Id)
		}
	})

	t.Run("when user A whitelist channels are all disabled, strict mode returns 503 and fallback mode uses non-exclusive default pool", func(t *testing.T) {
		require.NoError(t, db.Model(&model.Channel{}).Where("id IN ?", []int{ch1.Id, ch2.Id}).Update("status", common.ChannelStatusManuallyDisabled).Error)
		require.NoError(t, db.Model(&model.Ability{}).Where("channel_id IN ?", []int{ch1.Id, ch2.Id}).Update("enabled", false).Error)
		model.InitChannelCache()

		// Strict mode (default)
		system_setting.GetUserChannelRoutingSettings().FallbackToDefault = false
		cStrict, _ := gin.CreateTestContext(httptest.NewRecorder())
		cStrict.Set("id", userA.Id)
		retry := 0
		ch, _, selectErr := SelectChannelForRequest(cStrict, "claude-sonnet-4", &RetryParam{
			Ctx:        cStrict,
			TokenGroup: "vip",
			ModelName:  "claude-sonnet-4",
			Retry:      &retry,
		})
		assert.Nil(t, ch)
		require.NotNil(t, selectErr)
		assert.True(t, selectErr.NoAvailableChannel)

		// Fallback mode: must pick ch4 (public), NEVER ch3 (user B's exclusive channel)
		system_setting.GetUserChannelRoutingSettings().FallbackToDefault = true
		for range 10 {
			cFallback, _ := gin.CreateTestContext(httptest.NewRecorder())
			cFallback.Set("id", userA.Id)
			retryFB := 0
			ch, _, selectErr = SelectChannelForRequest(cFallback, "claude-sonnet-4", &RetryParam{
				Ctx:        cFallback,
				TokenGroup: "vip",
				ModelName:  "claude-sonnet-4",
				Retry:      &retryFB,
			})
			require.Nil(t, selectErr)
			require.NotNil(t, ch)
			assert.Equal(t, ch4.Id, ch.Id)
			assert.True(t, cFallback.GetBool(ginKeyUserChannelFallback))
		}
	})

	t.Run("auto group fallback restores group index and succeeds on default pool", func(t *testing.T) {
		// Disable ch5 too so none of userA's whitelisted channels (ch1, ch2, ch5) are enabled in any auto group.
		require.NoError(t, db.Model(&model.Channel{}).Where("id = ?", ch5.Id).Update("status", common.ChannelStatusManuallyDisabled).Error)
		require.NoError(t, db.Model(&model.Ability{}).Where("channel_id = ?", ch5.Id).Update("enabled", false).Error)
		model.InitChannelCache()

		oldAutoGroups := setting.AutoGroups2JsonString()
		oldUsableGroups := setting.GetUserUsableGroupsCopy()
		oldRatios := ratio_setting.GetGroupRatioCopy()
		t.Cleanup(func() {
			_ = setting.UpdateAutoGroupsByJsonString(oldAutoGroups)
			_ = setting.UpdateUserUsableGroupsByJSONString(mustMarshalJSON(t, oldUsableGroups))
			_ = ratio_setting.UpdateGroupRatioByJSONString(mustMarshalJSON(t, oldRatios))
		})
		require.NoError(t, setting.UpdateAutoGroupsByJsonString(`["vip","other"]`))
		require.NoError(t, setting.UpdateUserUsableGroupsByJSONString(`{"vip":"vip","other":"other"}`))
		require.NoError(t, ratio_setting.UpdateGroupRatioByJSONString(`{"vip":1.0,"other":1.0}`))

		system_setting.GetUserChannelRoutingSettings().FallbackToDefault = true
		cAuto, _ := gin.CreateTestContext(httptest.NewRecorder())
		cAuto.Set("id", userA.Id)
		common.SetContextKey(cAuto, constant.ContextKeyUserGroup, "vip")
		retry := 0
		ch, selectedGroup, selectErr := SelectChannelForRequest(cAuto, "claude-sonnet-4", &RetryParam{
			Ctx:        cAuto,
			TokenGroup: "auto",
			ModelName:  "claude-sonnet-4",
			Retry:      &retry,
		})
		require.Nil(t, selectErr)
		require.NotNil(t, ch)
		assert.Equal(t, ch4.Id, ch.Id)
		assert.Equal(t, "vip", selectedGroup)
		assert.True(t, cAuto.GetBool(ginKeyUserChannelFallback))
	})

	t.Run("deleting channel (single, batch, disabled) cleans up user_channel_routes cache", func(t *testing.T) {
		require.NoError(t, ch3.Delete())
		assert.Empty(t, model.CacheGetUserAllowedChannelIDs(userB.Id))
		assert.Empty(t, model.CacheGetChannelAssignedUserIDs(ch3.Id))

		// BatchDeleteChannels removes routes for deleted channels.
		_, err := model.BatchDeleteChannels([]int{ch1.Id})
		require.NoError(t, err)
		assert.NotContains(t, model.CacheGetUserAllowedChannelIDs(userA.Id), ch1.Id)
		assert.Empty(t, model.CacheGetChannelAssignedUserIDs(ch1.Id))

		// DeleteDisabledChannel prunes routes pointing to ch2 & ch5 (both manually disabled).
		_, err = model.DeleteDisabledChannel()
		require.NoError(t, err)
		assert.Empty(t, model.CacheGetUserAllowedChannelIDs(userA.Id))
		assert.Empty(t, model.CacheGetChannelAssignedUserIDs(ch2.Id))
		assert.Empty(t, model.CacheGetChannelAssignedUserIDs(ch5.Id))
	})
}

func mustMarshalJSON(t *testing.T, v any) string {
	t.Helper()
	b, err := common.Marshal(v)
	require.NoError(t, err)
	return string(b)
}
