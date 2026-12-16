package controller

import (
	"bytes"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strconv"
	"testing"

	"github.com/QuantumNous/new-api/common"
	"github.com/QuantumNous/new-api/model"
	"github.com/QuantumNous/new-api/service/authz"

	"github.com/gin-gonic/gin"
	"github.com/glebarez/sqlite"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"gorm.io/gorm"
)

func setupUserRouteControllerTestDB(t *testing.T) *gorm.DB {
	t.Helper()
	db, err := gorm.Open(sqlite.Open(":memory:"), &gorm.Config{})
	require.NoError(t, err)
	sqlDB, err := db.DB()
	require.NoError(t, err)
	sqlDB.SetMaxOpenConns(1)
	t.Cleanup(func() { _ = sqlDB.Close() })

	oldDB := model.DB
	oldLogDB := model.LOG_DB
	oldMemCache := common.MemoryCacheEnabled
	oldRedis := common.RedisEnabled
	model.DB = db
	model.LOG_DB = db
	common.MemoryCacheEnabled = true
	common.RedisEnabled = false
	model.ClearUserChannelRouteCache()
	model.ClearUserPriceRatioCache()

	t.Cleanup(func() {
		model.DB = oldDB
		model.LOG_DB = oldLogDB
		common.MemoryCacheEnabled = oldMemCache
		common.RedisEnabled = oldRedis
		model.ClearUserChannelRouteCache()
		model.ClearUserPriceRatioCache()
	})

	require.NoError(t, db.AutoMigrate(&model.User{}, &model.Channel{}, &model.Ability{}, &model.UserChannelRoute{}, &model.Log{}, &model.AuditLog{}, &model.CasbinRule{}, &model.SystemTask{}))
	require.NoError(t, authz.Init(db))
	return db
}

func TestUserChannelRoutesRoleAuthorization(t *testing.T) {
	gin.SetMode(gin.TestMode)
	db := setupUserRouteControllerTestDB(t)

	root := model.User{Username: "root_user", Password: "hashedpassword", Role: common.RoleRootUser, Status: common.UserStatusEnabled, Group: "default", AffCode: "aff_r"}
	admin := model.User{Username: "admin_user", Password: "hashedpassword", Role: common.RoleAdminUser, Status: common.UserStatusEnabled, Group: "default", AffCode: "aff_a"}
	normal := model.User{Username: "normal_user", Password: "hashedpassword", Role: common.RoleCommonUser, Status: common.UserStatusEnabled, Group: "default", AffCode: "aff_n"}
	require.NoError(t, db.Create(&root).Error)
	require.NoError(t, db.Create(&admin).Error)
	require.NoError(t, db.Create(&normal).Error)

	ch := model.Channel{Name: "ch-1", Type: 1, Key: "k1", Status: common.ChannelStatusEnabled, Group: "default", Models: "gpt-4"}
	require.NoError(t, db.Create(&ch).Error)
	require.NoError(t, model.ReplaceUserChannelRoutes(admin.Id, []int{ch.Id}))
	require.NoError(t, model.ReplaceUserChannelRoutes(root.Id, []int{ch.Id}))

	callJSON := func(handler gin.HandlerFunc, actor model.User, paramID int, method, body string) map[string]any {
		w := httptest.NewRecorder()
		c, _ := gin.CreateTestContext(w)
		req := httptest.NewRequest(method, "/", bytes.NewBufferString(body))
		req.Header.Set("Content-Type", "application/json")
		c.Request = req
		c.Params = gin.Params{{Key: "id", Value: strconv.Itoa(paramID)}}
		c.Set("id", actor.Id)
		c.Set("role", actor.Role)
		c.Set("username", actor.Username)
		handler(c)
		var resp map[string]any
		require.NoError(t, json.Unmarshal(w.Body.Bytes(), &resp))
		return resp
	}

	t.Run("non-root admin cannot read root channel routes", func(t *testing.T) {
		resp := callJSON(GetUserChannelRoutes, admin, root.Id, http.MethodGet, "")
		assert.Equal(t, false, resp["success"])
	})

	t.Run("non-root admin cannot clear own channel routes", func(t *testing.T) {
		resp := callJSON(UpdateUserChannelRoutes, admin, admin.Id, http.MethodPut, `{"channel_ids":[]}`)
		assert.Equal(t, false, resp["success"])
		assert.Equal(t, []int{ch.Id}, model.CacheGetUserAllowedChannelIDs(admin.Id))
	})

	t.Run("non-root admin cannot bypass restriction via UpdateChannelUserRoutes", func(t *testing.T) {
		// Trying to remove self (admin) from ch while keeping root must fail.
		resp := callJSON(UpdateChannelUserRoutes, admin, ch.Id, http.MethodPut, `{"user_ids":[`+strconv.Itoa(root.Id)+`]}`)
		assert.Equal(t, false, resp["success"])
		assert.Contains(t, model.CacheGetChannelAssignedUserIDs(ch.Id), admin.Id)

		// Adding a normal user while keeping root & admin intact succeeds.
		respOK := callJSON(UpdateChannelUserRoutes, admin, ch.Id, http.MethodPut,
			`{"user_ids":[`+strconv.Itoa(root.Id)+`,`+strconv.Itoa(admin.Id)+`,`+strconv.Itoa(normal.Id)+`]}`)
		assert.Equal(t, true, respOK["success"])
		assert.Contains(t, model.CacheGetChannelAssignedUserIDs(ch.Id), normal.Id)
	})

	t.Run("root can read and update own and admin channel routes", func(t *testing.T) {
		respGet := callJSON(GetUserChannelRoutes, root, admin.Id, http.MethodGet, "")
		assert.Equal(t, true, respGet["success"])

		respPut := callJSON(UpdateUserChannelRoutes, root, admin.Id, http.MethodPut, `{"channel_ids":[]}`)
		assert.Equal(t, true, respPut["success"])
		assert.Empty(t, model.CacheGetUserAllowedChannelIDs(admin.Id))
	})
}

func TestUpdateUserPreservesOmittedPriceRatioAndSelfHidesPriceRatio(t *testing.T) {
	gin.SetMode(gin.TestMode)
	db := setupUserRouteControllerTestDB(t)

	root := model.User{Username: "root_user", Password: "hashedpassword", Role: common.RoleRootUser, Status: common.UserStatusEnabled, Group: "default", AffCode: "aff_r"}
	target := model.User{Username: "alice", DisplayName: "Alice", Password: "hashedpassword", Role: common.RoleCommonUser, Status: common.UserStatusEnabled, Group: "default", PriceRatio: 1.35, AffCode: "aff_alice"}
	require.NoError(t, db.Create(&root).Error)
	require.NoError(t, db.Create(&target).Error)

	// 1. GetSelfUserById + buildSelfUserData must never expose price_ratio to regular users.
	selfUser, err := model.GetSelfUserById(target.Id)
	require.NoError(t, err)
	assert.Equal(t, 0.0, selfUser.PriceRatio, "GetSelfUserById must not select price_ratio")
	selfDTO := buildSelfUserData(selfUser)
	assert.NotContains(t, selfDTO, "price_ratio")

	// 2. PUT /api/user/ omitting price_ratio must preserve existing 1.35.
	callUpdate := func(payload string) map[string]any {
		w := httptest.NewRecorder()
		c, _ := gin.CreateTestContext(w)
		req := httptest.NewRequest(http.MethodPut, "/api/user/", bytes.NewBufferString(payload))
		req.Header.Set("Content-Type", "application/json")
		c.Request = req
		c.Set("id", root.Id)
		c.Set("role", root.Role)
		c.Set("username", root.Username)
		UpdateUser(c)
		var resp map[string]any
		require.NoError(t, json.Unmarshal(w.Body.Bytes(), &resp))
		return resp
	}

	respOmitted := callUpdate(`{"id":` + strconv.Itoa(target.Id) + `,"username":"alice","display_name":"Alice Updated","group":"default","remark":"vip note"}`)
	assert.Equal(t, true, respOmitted["success"])
	reloaded, err := model.GetUserById(target.Id, false)
	require.NoError(t, err)
	assert.InDelta(t, 1.35, reloaded.PriceRatio, 1e-9, "omitting price_ratio must preserve existing override")

	// 3. Explicitly passing price_ratio: 0 clears the override.
	respZero := callUpdate(`{"id":` + strconv.Itoa(target.Id) + `,"username":"alice","display_name":"Alice Updated","group":"default","price_ratio":0}`)
	assert.Equal(t, true, respZero["success"])
	reloaded, err = model.GetUserById(target.Id, false)
	require.NoError(t, err)
	assert.Equal(t, 0.0, reloaded.PriceRatio, "explicit price_ratio: 0 must reset override")
}
