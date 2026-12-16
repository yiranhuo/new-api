package helper

import (
	"net/http/httptest"
	"testing"

	"github.com/QuantumNous/new-api/common"
	"github.com/QuantumNous/new-api/model"
	relaycommon "github.com/QuantumNous/new-api/relay/common"
	"github.com/QuantumNous/new-api/setting/ratio_setting"

	"github.com/gin-gonic/gin"
	"github.com/glebarez/sqlite"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"gorm.io/gorm"
)

func setupUserPriceRatioTestDB(t *testing.T) *gorm.DB {
	t.Helper()
	db, err := gorm.Open(sqlite.Open(":memory:"), &gorm.Config{})
	require.NoError(t, err)
	sqlDB, err := db.DB()
	require.NoError(t, err)
	sqlDB.SetMaxOpenConns(1)
	t.Cleanup(func() { _ = sqlDB.Close() })

	oldDB := model.DB
	oldMemCache := common.MemoryCacheEnabled
	model.DB = db
	common.MemoryCacheEnabled = true
	model.ClearUserPriceRatioCache()
	t.Cleanup(func() {
		model.DB = oldDB
		common.MemoryCacheEnabled = oldMemCache
		model.ClearUserPriceRatioCache()
	})

	require.NoError(t, db.AutoMigrate(&model.User{}))
	return db
}

func TestHandleGroupRatioUserPriceRatioOverride(t *testing.T) {
	gin.SetMode(gin.TestMode)
	db := setupUserPriceRatioTestDB(t)

	prevRatios := ratio_setting.GetGroupRatioCopy()
	prevRatiosJSON, err := common.Marshal(prevRatios)
	require.NoError(t, err)
	require.NoError(t, ratio_setting.UpdateGroupRatioByJSONString(`{"default":1,"pro":1.7}`))
	t.Cleanup(func() {
		_ = ratio_setting.UpdateGroupRatioByJSONString(string(prevRatiosJSON))
	})

	defaultUser := model.User{Username: "normal_user", Password: "hashedpassword", Group: "pro", PriceRatio: 0, AffCode: "aff_normal"}
	overrideUser := model.User{Username: "vip_user", Password: "hashedpassword", Group: "pro", PriceRatio: 1.35, AffCode: "aff_vip"}
	require.NoError(t, db.Create(&defaultUser).Error)
	require.NoError(t, db.Create(&overrideUser).Error)

	t.Run("unset user price_ratio keeps group ratio", func(t *testing.T) {
		c, _ := gin.CreateTestContext(httptest.NewRecorder())
		info := &relaycommon.RelayInfo{UserId: defaultUser.Id, UserGroup: "pro", UsingGroup: "pro"}
		got := HandleGroupRatio(c, info)
		assert.InDelta(t, 1.7, got.GroupRatio, 1e-9)
		assert.InDelta(t, 1.7, got.BaseGroupRatio, 1e-9)
		assert.Equal(t, 0.0, got.UserPriceRatio)
		assert.InDelta(t, 1.7, got.LogGroupRatio(), 1e-9)
	})

	t.Run("configured user price_ratio overrides group ratio and preserves base ratio", func(t *testing.T) {
		c, _ := gin.CreateTestContext(httptest.NewRecorder())
		info := &relaycommon.RelayInfo{UserId: overrideUser.Id, UserGroup: "pro", UsingGroup: "pro"}
		got := HandleGroupRatio(c, info)
		assert.InDelta(t, 1.35, got.GroupRatio, 1e-9)
		assert.InDelta(t, 1.7, got.BaseGroupRatio, 1e-9)
		assert.InDelta(t, 1.35, got.UserPriceRatio, 1e-9)
		assert.InDelta(t, 1.7, got.LogGroupRatio(), 1e-9)
	})

	t.Run("channel test skips user price_ratio even when UserId is populated", func(t *testing.T) {
		c, _ := gin.CreateTestContext(httptest.NewRecorder())
		info := &relaycommon.RelayInfo{
			UserId:        overrideUser.Id,
			UserGroup:     "pro",
			UsingGroup:    "pro",
			IsChannelTest: true,
		}
		got := HandleGroupRatio(c, info)
		assert.InDelta(t, 1.7, got.GroupRatio, 1e-9)
		assert.Equal(t, 0.0, got.UserPriceRatio)
	})

	t.Run("updating user price_ratio invalidates cache immediately", func(t *testing.T) {
		overrideUser.PriceRatio = 1.2
		require.NoError(t, db.Transaction(func(tx *gorm.DB) error {
			return overrideUser.EditWithTx(tx, false)
		}))
		model.InvalidateUserPriceRatioCache(overrideUser.Id)

		c, _ := gin.CreateTestContext(httptest.NewRecorder())
		info := &relaycommon.RelayInfo{UserId: overrideUser.Id, UserGroup: "pro", UsingGroup: "pro"}
		got := HandleGroupRatio(c, info)
		assert.InDelta(t, 1.2, got.GroupRatio, 1e-9)
		assert.InDelta(t, 1.7, got.BaseGroupRatio, 1e-9)
		assert.InDelta(t, 1.2, got.UserPriceRatio, 1e-9)
	})
}
