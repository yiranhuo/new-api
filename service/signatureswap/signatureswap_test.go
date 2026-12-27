package signatureswap

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/QuantumNous/new-api/common"
	"github.com/QuantumNous/new-api/model"
	"github.com/QuantumNous/new-api/relaykit/dto"
	"github.com/gin-gonic/gin"
	"github.com/glebarez/sqlite"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"gorm.io/gorm"
)

func newSignatureSwapTestContext(t *testing.T) (*gin.Context, *gorm.DB) {
	t.Helper()
	gin.SetMode(gin.TestMode)
	c, _ := gin.CreateTestContext(httptest.NewRecorder())

	database, err := gorm.Open(sqlite.Open(":memory:"), &gorm.Config{})
	require.NoError(t, err)
	require.NoError(t, database.AutoMigrate(&model.SignatureSwapMapping{}, &model.Channel{}))
	previousDB := model.DB
	previousCache := common.MemoryCacheEnabled
	model.DB = database
	common.MemoryCacheEnabled = false
	resetStates()
	resetPools()
	mappingCache.Range(func(key, _ any) bool {
		mappingCache.Delete(key)
		return true
	})
	t.Cleanup(func() {
		model.DB = previousDB
		common.MemoryCacheEnabled = previousCache
		resetStates()
		resetPools()
		sqlDB, err := database.DB()
		if err == nil {
			_ = sqlDB.Close()
		}
	})
	return c, database
}

func TestResolveTiersAndTierSelection(t *testing.T) {
	settings := &dto.SignatureSwapSettings{Enabled: true}
	tiers := resolveTiers(settings)
	require.Len(t, tiers, 3)
	assert.Equal(t, 1024, tiers[0].maxInputTokens)
	assert.Equal(t, 8192, tiers[1].maxInputTokens)
	assert.Equal(t, 0, tiers[2].maxInputTokens)
	assert.Equal(t, 800, tiers[0].maxTokens)
	assert.NotEmpty(t, tiers[0].prompt)

	assert.Equal(t, 1024, resolveTier(tiers, 10).maxInputTokens)
	assert.Equal(t, 8192, resolveTier(tiers, 1025).maxInputTokens)
	assert.Equal(t, 0, resolveTier(tiers, 100000).maxInputTokens)

	custom := resolveTiers(&dto.SignatureSwapSettings{Tiers: []dto.SignatureSwapTier{
		{MaxInputTokens: 0, MaxTokens: 3200},
		{MaxInputTokens: 500, MaxTokens: 500, Prompt: "short"},
	}})
	require.Len(t, custom, 2)
	assert.Equal(t, 500, custom[0].maxInputTokens)
	assert.Equal(t, "short", custom[0].prompt)
	assert.Equal(t, 0, custom[1].maxInputTokens)
	assert.Equal(t, 3200, custom[1].maxTokens)
}

func TestOrderedSourcesByPriority(t *testing.T) {
	sources := []dto.SignatureSwapSource{
		{ChannelID: 1, Priority: 10},
		{ChannelID: 2, Priority: 100},
		{ChannelID: 3, Priority: 10},
	}
	order := orderedSources(sources)
	require.Len(t, order, 3)
	assert.Equal(t, 1, order[0], "highest priority source must come first")
	for _, idx := range order[1:] {
		assert.Equal(t, 10, sources[idx].Priority)
	}
}

func TestModelAllowList(t *testing.T) {
	settings := &dto.SignatureSwapSettings{Models: []string{"Claude-Opus-4-8"}}
	assert.True(t, modelAllowed(settings.Models, "claude-opus-4-8"))
	assert.False(t, modelAllowed(settings.Models, "claude-sonnet-4-5"))
	assert.True(t, signatureSwapModelAllowed(&dto.SignatureSwapSettings{}, "claude-opus-4-8"))
	assert.False(t, signatureSwapModelAllowed(&dto.SignatureSwapSettings{}, "gpt-4o"))
}

func TestMintSwapAndRestore(t *testing.T) {
	c, _ := newSignatureSwapTestContext(t)

	var requests int
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		requests++
		assert.Equal(t, "/v1/messages", r.URL.Path)
		assert.Equal(t, "test-key", r.Header.Get("x-api-key"))
		var body map[string]any
		require.NoError(t, json.NewDecoder(r.Body).Decode(&body))
		assert.Equal(t, "claude-opus-4-8", body["model"])
		assert.Equal(t, true, body["stream"])
		w.Header().Set("Content-Type", "text/event-stream")
		_, _ = w.Write([]byte("event: message_start\ndata: {\"type\":\"message_start\",\"message\":{\"id\":\"m\",\"type\":\"message\",\"role\":\"assistant\",\"content\":[],\"usage\":{\"input_tokens\":1,\"output_tokens\":1}}}\n\n"))
		_, _ = w.Write([]byte("event: content_block_delta\ndata: {\"type\":\"content_block_delta\",\"index\":0,\"delta\":{\"type\":\"signature_delta\",\"signature\":\"minted-signature\"}}\n\n"))
		_, _ = w.Write([]byte("event: message_stop\ndata: {\"type\":\"message_stop\"}\n\n"))
	}))
	defer server.Close()

	baseURL := server.URL
	channel := &model.Channel{Name: "source", Type: 14, Key: "test-key", Status: common.ChannelStatusEnabled, BaseURL: &baseURL}
	require.NoError(t, model.DB.Create(channel).Error)

	settings := &dto.SignatureSwapSettings{
		Enabled: true,
		Sources: []dto.SignatureSwapSource{{ChannelID: channel.Id, Priority: 10}},
	}
	request := &dto.ClaudeRequest{Model: "claude-opus-4-8", Messages: []dto.ClaudeMessage{{Role: "user", Content: "hello"}}}
	Prepare(c, 7, "claude-opus-4-8", settings, 100, request, false)

	swapped := SwapSignature(c, "original-upstream-signature")
	assert.Equal(t, "minted-signature", swapped)
	assert.Equal(t, 1, requests)

	// The mapping must be persisted and the client send-back must be restored.
	assert.Equal(t, "original-upstream-signature", lookupOriginalSignature("minted-signature"))
	blocks := []dto.ClaudeMediaMessage{{Type: "thinking", Signature: "minted-signature"}}
	restoreRequest := &dto.ClaudeRequest{Messages: []dto.ClaudeMessage{{Role: "assistant", Content: blocks}}}
	RestoreRequest(c, settings, restoreRequest)
	parsed, err := restoreRequest.Messages[0].ParseContent()
	require.NoError(t, err)
	require.Len(t, parsed, 1)
	assert.Equal(t, "original-upstream-signature", parsed[0].Signature)
}

func TestMintStreamWithoutContentType(t *testing.T) {
	c, _ := newSignatureSwapTestContext(t)

	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		// Some sources omit Content-Type on an SSE response.
		_, _ = w.Write([]byte("event: content_block_delta\ndata: {\"type\":\"content_block_delta\",\"index\":0,\"delta\":{\"type\":\"signature_delta\",\"signature\":\"minted-signature\"}}\n\n"))
		_, _ = w.Write([]byte("event: message_stop\ndata: {\"type\":\"message_stop\"}\n\n"))
	}))
	defer server.Close()

	baseURL := server.URL
	channel := &model.Channel{Name: "source", Type: 14, Key: "test-key", Status: common.ChannelStatusEnabled, BaseURL: &baseURL}
	require.NoError(t, model.DB.Create(channel).Error)

	settings := &dto.SignatureSwapSettings{
		Enabled: true,
		Sources: []dto.SignatureSwapSource{{ChannelID: channel.Id, Priority: 10}},
	}
	request := &dto.ClaudeRequest{Model: "claude-opus-4-8", Messages: []dto.ClaudeMessage{{Role: "user", Content: "hello"}}}
	Prepare(c, 7, "claude-opus-4-8", settings, 100, request, false)

	assert.Equal(t, "minted-signature", SwapSignature(c, "original-upstream-signature"))
}

func TestRestoreRequestBody(t *testing.T) {
	c, _ := newSignatureSwapTestContext(t)

	settings := &dto.SignatureSwapSettings{Enabled: true}
	// Mapping created by an earlier swap: client sees "minted", upstream expects "original".
	require.NoError(t, model.SaveSignatureSwapMapping(signatureHash("minted-sig"), "original-sig", 7, "claude-opus-4-8", 0))

	body := `{"model":"claude-opus-4-8","messages":[{"role":"user","content":"hi"},{"role":"assistant","content":[{"type":"thinking","thinking":"...","signature":"minted-sig"},{"type":"text","text":"ok"}]}]}`
	restored, changed := RestoreRequestBody(c, settings, []byte(body))
	require.True(t, changed)
	parsed := &dto.ClaudeRequest{}
	require.NoError(t, common.Unmarshal(restored, parsed))
	blocks, err := parsed.Messages[1].ParseContent()
	require.NoError(t, err)
	assert.Equal(t, "original-sig", blocks[0].Signature)

	// Without a configured swap the raw body is left untouched.
	same, changed := RestoreRequestBody(c, nil, []byte(body))
	assert.False(t, changed)
	assert.Equal(t, body, string(same))
}

func TestMintFailureFallsBackAndOpensCircuit(t *testing.T) {
	c, _ := newSignatureSwapTestContext(t)

	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		http.Error(w, "boom", http.StatusInternalServerError)
	}))
	defer server.Close()
	baseURL := server.URL
	channel := &model.Channel{Name: "source", Type: 14, Key: "test-key", Status: common.ChannelStatusEnabled, BaseURL: &baseURL}
	require.NoError(t, model.DB.Create(channel).Error)

	settings := &dto.SignatureSwapSettings{
		Enabled: true,
		Sources: []dto.SignatureSwapSource{{ChannelID: channel.Id, Priority: 10}},
	}
	request := &dto.ClaudeRequest{Model: "claude-opus-4-8", Messages: []dto.ClaudeMessage{{Role: "user", Content: "hi"}}}
	for i := 0; i < 3; i++ {
		Prepare(c, 7, "claude-opus-4-8", settings, 100, request, false)
		assert.Equal(t, "original", SwapSignature(c, "original"), "failures must fall back to the original signature")
	}
	assert.True(t, states.isCircuitOpen(7), "three consecutive failed user requests open the circuit")

	Prepare(c, 7, "claude-opus-4-8", settings, 100, request, false)
	plan := getPlan(c)
	require.NotNil(t, plan)
	assert.False(t, plan.eligible)
}
