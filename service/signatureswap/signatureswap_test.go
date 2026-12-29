package signatureswap

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/QuantumNous/new-api/common"
	"github.com/QuantumNous/new-api/constant"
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
	require.Len(t, tiers, 1)
	assert.Equal(t, 0, tiers[0].maxInputTokens)
	assert.Equal(t, defaultMintMaxTokens, tiers[0].maxTokens)
	assert.Equal(t, 64000, tiers[0].maxTokens)
	assert.NotEmpty(t, tiers[0].prompt)
	assert.Equal(t, 0, resolveTier(tiers, 10).maxInputTokens)
	assert.Equal(t, defaultMintMaxTokens, resolveTier(tiers, 10).maxTokens)
	assert.Equal(t, defaultMintMaxTokens, resolveTier(tiers, 100000).maxTokens)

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

func TestPromptSourceUser(t *testing.T) {
	c, _ := newSignatureSwapTestContext(t)

	var lastPrompt string
	var mintedRoles []string
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		var body struct {
			Messages []struct {
				Role    string `json:"role"`
				Content string `json:"content"`
			} `json:"messages"`
		}
		require.NoError(t, json.NewDecoder(r.Body).Decode(&body))
		require.NotEmpty(t, body.Messages)
		lastPrompt = body.Messages[len(body.Messages)-1].Content
		mintedRoles = nil
		for _, message := range body.Messages {
			mintedRoles = append(mintedRoles, message.Role)
		}
		_, _ = w.Write([]byte("event: content_block_delta\ndata: {\"type\":\"content_block_delta\",\"index\":0,\"delta\":{\"type\":\"signature_delta\",\"signature\":\"minted-signature\"}}\n\n"))
	}))
	defer server.Close()
	baseURL := server.URL
	channel := &model.Channel{Name: "source", Type: 14, Key: "test-key", Status: common.ChannelStatusEnabled, BaseURL: &baseURL}
	require.NoError(t, model.DB.Create(channel).Error)

	settings := &dto.SignatureSwapSettings{
		Enabled:      true,
		PromptSource: "user",
		Sources:      []dto.SignatureSwapSource{{ChannelID: channel.Id, Priority: 10}},
	}
	longText := strings.Repeat("Explain the Riemann hypothesis in detail and give a proof outline. ", 8)
	request := &dto.ClaudeRequest{Model: "claude-opus-4-8", Messages: []dto.ClaudeMessage{
		{Role: "user", Content: "first"},
		{Role: "assistant", Content: "ok"},
		{Role: "user", Content: longText},
	}}
	Prepare(c, 7, "claude-opus-4-8", settings, 100, request, false)
	assert.Equal(t, "minted-signature", SwapSignature(c, "original"))
	assert.Equal(t, []string{"user"}, mintedRoles, "the mint request is a single user message")
	assert.Contains(t, lastPrompt, "User: first")
	assert.Contains(t, lastPrompt, "Assistant: ok")
	assert.True(t, strings.HasSuffix(lastPrompt, "User: "+longText), "user mode must end with the last user message")

	// The context budget bounds how many earlier messages are replayed.
	settings.ContextTokens = 1
	Prepare(c, 7, "claude-opus-4-8", settings, 100, request, false)
	assert.Equal(t, "minted-signature", SwapSignature(c, "original"))
	assert.Equal(t, longText, lastPrompt, "a tiny context budget leaves only the last user message")
	assert.Equal(t, []string{"user"}, mintedRoles)

	settings.ContextTokens = 0
	Prepare(c, 7, "claude-opus-4-8", settings, 100, request, false)
	assert.Equal(t, "minted-signature", SwapSignature(c, "original"))
	assert.Contains(t, lastPrompt, "Assistant: ok", "zero context uses the 2048 default")

	// A short user message is still sent to the source as-is.
	short := &dto.ClaudeRequest{Model: "claude-opus-4-8", Messages: []dto.ClaudeMessage{{Role: "user", Content: "hi"}}}
	Prepare(c, 7, "claude-opus-4-8", settings, 100, short, false)
	assert.Equal(t, "minted-signature", SwapSignature(c, "original"))
	assert.Equal(t, "hi", lastPrompt, "a short user message must still be sent as the mint prompt")
	assert.Equal(t, []string{"user"}, mintedRoles)

	// Oversized: not eligible, the original signature is returned untouched.
	settings.MaxUserPromptTokens = 10
	big := &dto.ClaudeRequest{Model: "claude-opus-4-8", Messages: []dto.ClaudeMessage{{Role: "user", Content: strings.Repeat("reasoning words ", 100)}}}
	Prepare(c, 7, "claude-opus-4-8", settings, 100, big, false)
	assert.Equal(t, "original", SwapSignature(c, "original"))
	assert.Equal(t, "hi", lastPrompt, "an oversized user message must not be sent to the source")

	settings.MaxUserPromptTokens = 0
	Prepare(c, 7, "claude-opus-4-8", settings, 100, short, false)
	assert.NotNil(t, getPlan(c))
	assert.Equal(t, "minted-signature", SwapSignature(c, "original"), "zero max uses the 100k default")

	// Math mode keeps using the tier prompt and ignores the user message.
	settings.PromptSource = "math"
	Prepare(c, 7, "claude-opus-4-8", settings, 100, short, false)
	assert.Equal(t, "minted-signature", SwapSignature(c, "original"))
	assert.NotEqual(t, "hi", lastPrompt)
	assert.Equal(t, []string{"user"}, mintedRoles)
}

func TestPromptSourceValidation(t *testing.T) {
	assert.NoError(t, (&dto.SignatureSwapSettings{PromptSource: "user", Enabled: true, Sources: []dto.SignatureSwapSource{{ChannelID: 1}}}).Validate())
	assert.NoError(t, (&dto.SignatureSwapSettings{PromptSource: "MATH"}).Validate())
	assert.Error(t, (&dto.SignatureSwapSettings{PromptSource: "other"}).Validate())
	assert.Error(t, (&dto.SignatureSwapSettings{MaxUserPromptTokens: -1}).Validate())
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

func TestNoSignatureKeepsOriginalSignature(t *testing.T) {
	gin.SetMode(gin.TestMode)
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "text/event-stream")
		_, _ = w.Write([]byte("event: content_block_delta\ndata: {\"type\":\"content_block_delta\",\"index\":0,\"delta\":{\"type\":\"text_delta\",\"text\":\"ok\"}}\n\n"))
		_, _ = w.Write([]byte("event: message_stop\ndata: {\"type\":\"message_stop\"}\n\n"))
	}))
	defer server.Close()

	newSource := func(t *testing.T) *model.Channel {
		baseURL := server.URL
		channel := &model.Channel{Name: "no-signature-source", Type: 14, Key: "test-key", Status: common.ChannelStatusEnabled, BaseURL: &baseURL}
		require.NoError(t, model.DB.Create(channel).Error)
		return channel
	}

	t.Run("a source without a signature drops the thinking block", func(t *testing.T) {
		c, _ := newSignatureSwapTestContext(t)
		channel := newSource(t)
		settings := &dto.SignatureSwapSettings{Enabled: true, PromptSource: "user", Sources: []dto.SignatureSwapSource{{ChannelID: channel.Id}}}
		request := &dto.ClaudeRequest{Model: "claude-opus-4-8", Messages: []dto.ClaudeMessage{{Role: "user", Content: "hi"}}}
		Prepare(c, 7, "claude-opus-4-8", settings, 100, request, false)

		signature, outcome := SwapSignatureOutcome(c, "original-signature")
		assert.Equal(t, "original-signature", signature)
		assert.Equal(t, SwapOutcomeDropThinking, outcome, "a user-prompt mint without a signature must remove the thinking block")
		assert.True(t, ShouldDropThinkingOnMissingSignature(c))
		assert.False(t, states.isCircuitOpen(7), "a source that answers without a signature is not a failure")
	})

	t.Run("real failures keep the original signature", func(t *testing.T) {
		c, _ := newSignatureSwapTestContext(t)
		baseURL := "http://127.0.0.1:1"
		channel := &model.Channel{Name: "failing-source", Type: 14, Key: "test-key", Status: common.ChannelStatusEnabled, BaseURL: &baseURL}
		require.NoError(t, model.DB.Create(channel).Error)
		settings := &dto.SignatureSwapSettings{Enabled: true, PromptSource: "user", Sources: []dto.SignatureSwapSource{{ChannelID: channel.Id}}}
		request := &dto.ClaudeRequest{Model: "claude-opus-4-8", Messages: []dto.ClaudeMessage{{Role: "user", Content: "hi"}}}
		Prepare(c, 7, "claude-opus-4-8", settings, 100, request, false)

		signature, outcome := SwapSignatureOutcome(c, "original-signature")
		assert.Equal(t, "original-signature", signature)
		assert.Equal(t, SwapOutcomeOriginal, outcome, "a failed mint keeps the original signature and thinking block")
	})
}

func TestStartPrefetchGivesSwapSignatureAReadyResult(t *testing.T) {
	c, _ := newSignatureSwapTestContext(t)

	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "text/event-stream")
		_, _ = w.Write([]byte("event: content_block_delta\ndata: {\"type\":\"content_block_delta\",\"index\":0,\"delta\":{\"type\":\"signature_delta\",\"signature\":\"prefetched-signature\"}}\n\n"))
		_, _ = w.Write([]byte("event: message_stop\ndata: {\"type\":\"message_stop\"}\n\n"))
	}))
	defer server.Close()
	baseURL := server.URL
	channel := &model.Channel{Name: "source", Type: 14, Key: "test-key", Status: common.ChannelStatusEnabled, BaseURL: &baseURL}
	require.NoError(t, model.DB.Create(channel).Error)

	settings := &dto.SignatureSwapSettings{Enabled: true, Sources: []dto.SignatureSwapSource{{ChannelID: channel.Id, Priority: 10}}}
	request := &dto.ClaudeRequest{Model: "claude-opus-4-8", Messages: []dto.ClaudeMessage{{Role: "user", Content: "hello"}}}
	Prepare(c, 7, "claude-opus-4-8", settings, 100, request, false)
	StartPrefetch(c)
	plan := getPlan(c)
	require.NotNil(t, plan)
	require.NotNil(t, plan.prefetchCh)
	require.Eventually(t, func() bool { return len(plan.prefetchCh) == 1 }, 5*time.Second, time.Millisecond)

	assert.Equal(t, "prefetched-signature", SwapSignature(c, "original-signature"))
	assert.Equal(t, "original-signature", lookupOriginalSignature("prefetched-signature"))
}

func TestStartPrefetchSkipsIneligiblePlan(t *testing.T) {
	c, _ := newSignatureSwapTestContext(t)
	settings := &dto.SignatureSwapSettings{Enabled: false, Sources: []dto.SignatureSwapSource{{ChannelID: 1}}}
	request := &dto.ClaudeRequest{Model: "claude-opus-4-8", Messages: []dto.ClaudeMessage{{Role: "user", Content: "hello"}}}
	Prepare(c, 7, "claude-opus-4-8", settings, 100, request, false)
	StartPrefetch(c)
	plan := getPlan(c)
	require.NotNil(t, plan)
	assert.Nil(t, plan.prefetchCh)
}

func TestPrefetchFailureCountsWhenTheSignatureArrives(t *testing.T) {
	c, _ := newSignatureSwapTestContext(t)
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		http.Error(w, "boom", http.StatusInternalServerError)
	}))
	defer server.Close()
	baseURL := server.URL
	channel := &model.Channel{Name: "source", Type: 14, Key: "test-key", Status: common.ChannelStatusEnabled, BaseURL: &baseURL}
	require.NoError(t, model.DB.Create(channel).Error)

	settings := &dto.SignatureSwapSettings{Enabled: true, Sources: []dto.SignatureSwapSource{{ChannelID: channel.Id, Priority: 10}}}
	request := &dto.ClaudeRequest{Model: "claude-opus-4-8", Messages: []dto.ClaudeMessage{{Role: "user", Content: "hello"}}}
	Prepare(c, 7, "claude-opus-4-8", settings, 100, request, false)
	StartPrefetch(c)
	plan := getPlan(c)
	require.NotNil(t, plan)
	require.Eventually(t, func() bool { return len(plan.prefetchCh) == 1 }, 5*time.Second, time.Millisecond)

	assert.Equal(t, "original-signature", SwapSignature(c, "original-signature"))
	assert.True(t, plan.failureRecorded, "a prefetched failure is counted once the signature delta consumes it")
	assert.False(t, plan.eligible)
}

func TestPrefetchWaitPingsWhileWaitingForSlowMint(t *testing.T) {
	_, _ = newSignatureSwapTestContext(t)
	recorder := httptest.NewRecorder()
	c, _ := gin.CreateTestContext(recorder)
	c.Request = httptest.NewRequest(http.MethodPost, "/v1/messages", nil)
	common.SetContextKey(c, constant.ContextKeyIsStream, true)

	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		time.Sleep(500 * time.Millisecond)
		w.Header().Set("Content-Type", "text/event-stream")
		_, _ = w.Write([]byte("event: content_block_delta\ndata: {\"type\":\"content_block_delta\",\"index\":0,\"delta\":{\"type\":\"signature_delta\",\"signature\":\"slow-prefetched-signature\"}}\n\n"))
		_, _ = w.Write([]byte("event: message_stop\ndata: {\"type\":\"message_stop\"}\n\n"))
	}))
	defer server.Close()
	baseURL := server.URL
	channel := &model.Channel{Name: "source", Type: 14, Key: "test-key", Status: common.ChannelStatusEnabled, BaseURL: &baseURL}
	require.NoError(t, model.DB.Create(channel).Error)

	settings := &dto.SignatureSwapSettings{Enabled: true, PrefetchWaitMS: 5000, Sources: []dto.SignatureSwapSource{{ChannelID: channel.Id, Priority: 10}}}
	request := &dto.ClaudeRequest{Model: "claude-opus-4-8", Messages: []dto.ClaudeMessage{{Role: "user", Content: "hello"}}}
	Prepare(c, 7, "claude-opus-4-8", settings, 100, request, false)
	StartPrefetch(c)

	assert.Equal(t, "slow-prefetched-signature", SwapSignature(c, "original-signature"))
	body := recorder.Body.String()
	assert.Contains(t, body, "event: ping")
	assert.Contains(t, body, `"type":"ping"`)
	assert.Equal(t, "original-signature", lookupOriginalSignature("slow-prefetched-signature"))
}

func TestPrefetchWaitDoesNotPingNonStreamClient(t *testing.T) {
	_, _ = newSignatureSwapTestContext(t)
	recorder := httptest.NewRecorder()
	c, _ := gin.CreateTestContext(recorder)
	c.Request = httptest.NewRequest(http.MethodPost, "/v1/messages", nil)

	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		time.Sleep(300 * time.Millisecond)
		w.Header().Set("Content-Type", "text/event-stream")
		_, _ = w.Write([]byte("event: content_block_delta\ndata: {\"type\":\"content_block_delta\",\"index\":0,\"delta\":{\"type\":\"signature_delta\",\"signature\":\"nonstream-prefetched-signature\"}}\n\n"))
	}))
	defer server.Close()
	baseURL := server.URL
	channel := &model.Channel{Name: "source", Type: 14, Key: "test-key", Status: common.ChannelStatusEnabled, BaseURL: &baseURL}
	require.NoError(t, model.DB.Create(channel).Error)

	settings := &dto.SignatureSwapSettings{Enabled: true, PrefetchWaitMS: 5000, Sources: []dto.SignatureSwapSource{{ChannelID: channel.Id, Priority: 10}}}
	request := &dto.ClaudeRequest{Model: "claude-opus-4-8", Messages: []dto.ClaudeMessage{{Role: "user", Content: "hello"}}}
	Prepare(c, 7, "claude-opus-4-8", settings, 100, request, false)
	StartPrefetch(c)

	assert.Equal(t, "nonstream-prefetched-signature", SwapSignature(c, "original-signature"))
	assert.Empty(t, recorder.Body.String(), "a non-stream response must stay one JSON document")
}

func TestPrefetchWaitTimeoutFallsBackToOriginalSignature(t *testing.T) {
	_, _ = newSignatureSwapTestContext(t)
	c, _ := gin.CreateTestContext(httptest.NewRecorder())

	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		time.Sleep(300 * time.Millisecond)
		w.Header().Set("Content-Type", "text/event-stream")
		_, _ = w.Write([]byte("event: content_block_delta\ndata: {\"type\":\"content_block_delta\",\"index\":0,\"delta\":{\"type\":\"signature_delta\",\"signature\":\"late-signature\"}}\n\n"))
	}))
	defer server.Close()
	baseURL := server.URL
	channel := &model.Channel{Name: "source", Type: 14, Key: "test-key", Status: common.ChannelStatusEnabled, BaseURL: &baseURL}
	require.NoError(t, model.DB.Create(channel).Error)

	settings := &dto.SignatureSwapSettings{Enabled: true, PrefetchWaitMS: 30, Sources: []dto.SignatureSwapSource{{ChannelID: channel.Id, Priority: 10}}}
	request := &dto.ClaudeRequest{Model: "claude-opus-4-8", Messages: []dto.ClaudeMessage{{Role: "user", Content: "hello"}}}
	Prepare(c, 7, "claude-opus-4-8", settings, 100, request, false)
	StartPrefetch(c)

	assert.Equal(t, "original-signature", SwapSignature(c, "original-signature"))
}

func TestPrefetchWaitValidationRejectsNegativeValue(t *testing.T) {
	settings := &dto.SignatureSwapSettings{Enabled: true, PrefetchWaitMS: -1, Sources: []dto.SignatureSwapSource{{ChannelID: 1}}}
	assert.ErrorContains(t, settings.Validate(), "prefetch_wait_ms")
}
