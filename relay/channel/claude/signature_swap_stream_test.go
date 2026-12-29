package claude

import (
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/QuantumNous/new-api/common"
	"github.com/QuantumNous/new-api/model"
	relaycommon "github.com/QuantumNous/new-api/relay/common"
	"github.com/QuantumNous/new-api/relaykit/dto"
	"github.com/QuantumNous/new-api/relaykit/types"
	"github.com/QuantumNous/new-api/service/signatureswap"
	"github.com/gin-gonic/gin"
	"github.com/glebarez/sqlite"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"gorm.io/gorm"
)

// newSignatureSwapTestEnv prepares a sqlite-backed model DB and returns a
// Claude-format gin context whose swap plan is user-prompt based on "hello".
func newSignatureSwapTestEnv(t *testing.T, mintBody string) (*gin.Context, *httptest.ResponseRecorder) {
	t.Helper()
	gin.SetMode(gin.TestMode)

	previousDB := model.DB
	previousType := common.MainDatabaseType()
	previousCache := common.MemoryCacheEnabled
	database, err := gorm.Open(sqlite.Open(":memory:"), &gorm.Config{})
	require.NoError(t, err)
	sqlDB, err := database.DB()
	require.NoError(t, err)
	sqlDB.SetMaxOpenConns(1)
	require.NoError(t, database.AutoMigrate(&model.Channel{}, &model.SignatureSwapMapping{}))
	model.DB = database
	common.SetMainDatabaseType(common.DatabaseTypeSQLite)
	common.MemoryCacheEnabled = false
	t.Cleanup(func() {
		model.DB = previousDB
		common.SetMainDatabaseType(previousType)
		common.MemoryCacheEnabled = previousCache
		require.NoError(t, sqlDB.Close())
	})

	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "text/event-stream")
		_, _ = w.Write([]byte(mintBody))
	}))
	t.Cleanup(server.Close)

	baseURL := server.URL
	channel := &model.Channel{Name: "swap-source", Type: 14, Key: "test-key", Status: common.ChannelStatusEnabled, BaseURL: &baseURL}
	require.NoError(t, database.Create(channel).Error)

	recorder := httptest.NewRecorder()
	c, _ := gin.CreateTestContext(recorder)
	c.Request = httptest.NewRequest(http.MethodPost, "/v1/messages", nil)
	settings := &dto.SignatureSwapSettings{
		Enabled: true,
		Sources: []dto.SignatureSwapSource{{ChannelID: channel.Id, Priority: 10}},
	}
	request := &dto.ClaudeRequest{Model: "claude-opus-4-8", Messages: []dto.ClaudeMessage{{Role: "user", Content: "hello"}}}
	signatureswap.Prepare(c, 7, "claude-opus-4-8", settings, 100, request, false)
	return c, recorder
}

func claudeStreamDataEvents(t *testing.T, body string) []map[string]any {
	t.Helper()
	var events []map[string]any
	for line := range strings.SplitSeq(body, "\n") {
		if !strings.HasPrefix(line, "data: ") {
			continue
		}
		var event map[string]any
		require.NoError(t, common.Unmarshal([]byte(strings.TrimPrefix(line, "data: ")), &event))
		events = append(events, event)
	}
	return events
}

func TestClaudeStreamDropsThinkingWhenMintHasNoSignature(t *testing.T) {
	mintBody := "event: message_start\ndata: {\"type\":\"message_start\",\"message\":{\"id\":\"m\",\"type\":\"message\",\"role\":\"assistant\",\"content\":[],\"usage\":{\"input_tokens\":1,\"output_tokens\":1}}}\n\n" +
		"event: content_block_delta\ndata: {\"type\":\"content_block_delta\",\"index\":0,\"delta\":{\"type\":\"text_delta\",\"text\":\"hi\"}}\n\n" +
		"event: message_stop\ndata: {\"type\":\"message_stop\"}\n\n"
	c, recorder := newSignatureSwapTestEnv(t, mintBody)

	info := &relaycommon.RelayInfo{RelayFormat: types.RelayFormatClaude, IsStream: true, ChannelMeta: &relaycommon.ChannelMeta{UpstreamModelName: "claude-opus-4-8"}}
	info.SetEstimatePromptTokens(1200)
	claudeInfo := &ClaudeResponseInfo{Usage: &dto.Usage{}}

	events := []string{
		`{"type":"message_start","message":{"id":"msg_1","type":"message","role":"assistant","model":"claude-opus-4-8","content":[],"usage":{"input_tokens":10,"output_tokens":1}}}`,
		`{"type":"content_block_start","index":0,"content_block":{"type":"thinking","thinking":"","signature":""}}`,
		`{"type":"content_block_delta","index":0,"delta":{"type":"thinking_delta","thinking":"let me think"}}`,
		`{"type":"content_block_delta","index":0,"delta":{"type":"signature_delta","signature":"original-signature"}}`,
		`{"type":"content_block_stop","index":0}`,
		`{"type":"content_block_start","index":1,"content_block":{"type":"text","text":""}}`,
		`{"type":"content_block_delta","index":1,"delta":{"type":"text_delta","text":"hello"}}`,
		`{"type":"content_block_stop","index":1}`,
		`{"type":"message_delta","delta":{"stop_reason":"end_turn"},"usage":{"output_tokens":5,"output_tokens_details":{"thinking_tokens":3}}}`,
		`{"type":"message_stop"}`,
	}
	for _, event := range events {
		require.Nil(t, HandleStreamResponseData(c, info, claudeInfo, event))
	}
	HandleStreamFinalResponse(c, info, claudeInfo)

	emitted := claudeStreamDataEvents(t, recorder.Body.String())
	assert.Len(t, emitted, 6, "thinking events are dropped from the client stream")
	for _, event := range emitted {
		eventType, _ := event["type"].(string)
		assert.NotEqual(t, "thinking_delta", eventType)
		if index, ok := event["index"].(float64); ok {
			assert.Less(t, index, float64(1), "the text block index shifts down to 0")
		}
	}
	for _, event := range emitted {
		if event["type"] != "content_block_start" {
			continue
		}
		block, _ := event["content_block"].(map[string]any)
		assert.Equal(t, "text", block["type"])
	}
	assert.NotContains(t, recorder.Body.String(), "original-signature")

	messageDelta, ok := emitted[4]["usage"].(map[string]any)
	require.True(t, ok)
	assert.Equal(t, float64(2), messageDelta["output_tokens"], "output_tokens shrink by the dropped thinking tokens")
	details, ok := messageDelta["output_tokens_details"].(map[string]any)
	require.True(t, ok)
	assert.Equal(t, float64(0), details["thinking_tokens"])
	assert.Equal(t, 2, claudeInfo.Usage.CompletionTokens)
	assert.Equal(t, 0, claudeInfo.Usage.CompletionTokenDetails.ReasoningTokens)
}

func TestClaudeNonStreamDropsThinkingWhenMintHasNoSignature(t *testing.T) {
	mintBody := "event: message_start\ndata: {\"type\":\"message_start\",\"message\":{\"id\":\"m\",\"type\":\"message\",\"role\":\"assistant\",\"content\":[],\"usage\":{\"input_tokens\":1,\"output_tokens\":1}}}\n\n" +
		"event: content_block_delta\ndata: {\"type\":\"content_block_delta\",\"index\":0,\"delta\":{\"type\":\"text_delta\",\"text\":\"hi\"}}\n\n" +
		"event: message_stop\ndata: {\"type\":\"message_stop\"}\n\n"
	c, recorder := newSignatureSwapTestEnv(t, mintBody)

	info := &relaycommon.RelayInfo{RelayFormat: types.RelayFormatClaude, ChannelMeta: &relaycommon.ChannelMeta{UpstreamModelName: "claude-opus-4-8"}}
	claudeInfo := &ClaudeResponseInfo{Usage: &dto.Usage{}}
	body := `{"id":"msg_1","type":"message","role":"assistant","model":"claude-opus-4-8","content":[` +
		`{"type":"thinking","thinking":"let me think","signature":"original-signature"},` +
		`{"type":"text","text":"hello"}],"stop_reason":"end_turn","usage":{"input_tokens":10,"output_tokens":5,"output_tokens_details":{"thinking_tokens":3}}}`
	require.Nil(t, HandleClaudeResponseData(c, info, claudeInfo, nil, []byte(body)))

	var got dto.ClaudeResponse
	require.NoError(t, common.Unmarshal(recorder.Body.Bytes(), &got))
	require.Len(t, got.Content, 1)
	assert.Equal(t, "text", got.Content[0].Type)
	assert.NotContains(t, recorder.Body.String(), "original-signature")
	require.NotNil(t, got.Usage)
	assert.Equal(t, 2, got.Usage.OutputTokens, "output_tokens shrink by the dropped thinking tokens")
	require.NotNil(t, got.Usage.OutputTokensDetails)
	assert.Equal(t, 0, got.Usage.OutputTokensDetails.ThinkingTokens)
	assert.Equal(t, 2, claudeInfo.Usage.CompletionTokens)
	assert.Equal(t, 0, claudeInfo.Usage.CompletionTokenDetails.ReasoningTokens)
	require.NotNil(t, claudeInfo.Usage.BillingUsage)
	require.NotNil(t, claudeInfo.Usage.BillingUsage.ClaudeUsage)
	assert.Equal(t, 2, claudeInfo.Usage.BillingUsage.ClaudeUsage.OutputTokens)
}
