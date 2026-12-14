package middleware

import (
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/QuantumNous/new-api/common"
	"github.com/gin-gonic/gin"
	"github.com/stretchr/testify/assert"
)

func runVersionMiddleware(t *testing.T) *httptest.ResponseRecorder {
	t.Helper()
	gin.SetMode(gin.TestMode)
	router := gin.New()
	router.Use(Version())
	router.GET("/probe", func(c *gin.Context) { c.String(http.StatusOK, "ok") })
	recorder := httptest.NewRecorder()
	router.ServeHTTP(recorder, httptest.NewRequest(http.MethodGet, "/probe", nil))
	return recorder
}

func TestVersionHeaderIsServedByDefault(t *testing.T) {
	previous := common.SuppressGatewayFingerprint
	common.SuppressGatewayFingerprint = false
	t.Cleanup(func() { common.SuppressGatewayFingerprint = previous })

	recorder := runVersionMiddleware(t)
	assert.NotEmpty(t, recorder.Header().Get("X-New-Api-Version"))
}

func TestVersionHeaderCanBeHidden(t *testing.T) {
	previous := common.SuppressGatewayFingerprint
	common.SuppressGatewayFingerprint = true
	t.Cleanup(func() { common.SuppressGatewayFingerprint = previous })

	recorder := runVersionMiddleware(t)
	assert.Empty(t, recorder.Header().Get("X-New-Api-Version"))
}

func runRequestIdMiddleware(t *testing.T) (*httptest.ResponseRecorder, string) {
	t.Helper()
	gin.SetMode(gin.TestMode)
	var seen string
	router := gin.New()
	router.Use(RequestId())
	router.GET("/probe", func(c *gin.Context) {
		seen = c.GetString(common.RequestIdKey)
		c.String(http.StatusOK, "ok")
	})
	recorder := httptest.NewRecorder()
	router.ServeHTTP(recorder, httptest.NewRequest(http.MethodGet, "/probe", nil))
	return recorder, seen
}

func TestRequestIdHeaderIsServedByDefault(t *testing.T) {
	previous := common.SuppressGatewayFingerprint
	common.SuppressGatewayFingerprint = false
	t.Cleanup(func() { common.SuppressGatewayFingerprint = previous })

	recorder, seen := runRequestIdMiddleware(t)
	assert.NotEmpty(t, seen)
	assert.Equal(t, seen, recorder.Header().Get(common.RequestIdKey))
}

func TestRequestIdHeaderCanBeHidden(t *testing.T) {
	previous := common.SuppressGatewayFingerprint
	common.SuppressGatewayFingerprint = true
	t.Cleanup(func() { common.SuppressGatewayFingerprint = previous })

	recorder, seen := runRequestIdMiddleware(t)
	assert.NotEmpty(t, seen, "the request id must still exist in the context")
	assert.Empty(t, recorder.Header().Get(common.RequestIdKey))
}
