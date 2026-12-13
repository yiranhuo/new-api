package helper

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"

	relaycommon "github.com/QuantumNous/new-api/relay/common"

	relayconstant "github.com/QuantumNous/new-api/relay/constant"
	"github.com/QuantumNous/new-api/relaykit/dto"
	"github.com/QuantumNous/new-api/relaykit/types"
	system_setting "github.com/QuantumNous/new-api/setting/system_setting"

	"github.com/gin-gonic/gin"
)

func newAggregateTestContext() *gin.Context {
	gin.SetMode(gin.TestMode)
	c, _ := gin.CreateTestContext(httptest.NewRecorder())
	c.Request = httptest.NewRequest(http.MethodPost, "/v1/chat/completions", nil)
	return c
}

func sseResponse(frames ...string) *http.Response {
	return &http.Response{
		StatusCode: http.StatusOK,
		Header:     http.Header{"Content-Type": []string{"text/event-stream"}},
		Body:       http.NoBody,
	}
}

func sseBody(frames ...string) *strings.Reader {
	return strings.NewReader(strings.Join(frames, "\n\n") + "\n\n")
}

func TestAggregateSSEResponseChatCompletions(t *testing.T) {
	c := newAggregateTestContext()
	resp := sseResponse()
	resp.Body = ioNopCloser(sseBody(
		`data: {"id":"chatcmpl-1","object":"chat.completion.chunk","created":1737000000,"model":"gpt-test","choices":[{"index":0,"delta":{"role":"assistant","content":""},"finish_reason":null}]}`,
		`data: {"id":"chatcmpl-1","object":"chat.completion.chunk","created":1737000000,"model":"gpt-test","choices":[{"index":0,"delta":{"content":"Hello"},"finish_reason":null}]}`,
		`data: {"id":"chatcmpl-1","object":"chat.completion.chunk","created":1737000000,"model":"gpt-test","choices":[{"index":0,"delta":{"content":" world"},"finish_reason":null}]}`,
		`data: {"id":"chatcmpl-1","object":"chat.completion.chunk","created":1737000000,"model":"gpt-test","choices":[{"index":0,"delta":{},"finish_reason":"stop"}]}`,
		`data: {"id":"chatcmpl-1","object":"chat.completion.chunk","created":1737000000,"model":"gpt-test","choices":[],"usage":{"prompt_tokens":11,"completion_tokens":2,"total_tokens":13}}`,
		`data: [DONE]`,
	))

	body, usage, apiErr := aggregateForTest(c, resp)
	if apiErr != nil {
		t.Fatalf("unexpected error: %v", apiErr)
	}
	if usage == nil || usage.PromptTokens != 11 || usage.CompletionTokens != 2 {
		t.Fatalf("usage not captured: %+v", usage)
	}
	if !strings.Contains(string(body), `"content":"Hello world"`) {
		t.Fatalf("content not folded: %s", body)
	}
	if !strings.Contains(string(body), `"object":"chat.completion"`) {
		t.Fatalf("object must be chat.completion: %s", body)
	}
	if !strings.Contains(string(body), `"finish_reason":"stop"`) {
		t.Fatalf("finish reason lost: %s", body)
	}
}

func TestAggregateSSEResponseToolCalls(t *testing.T) {
	c := newAggregateTestContext()
	resp := sseResponse()
	resp.Body = ioNopCloser(sseBody(
		`data: {"id":"c1","object":"chat.completion.chunk","created":1,"model":"m","choices":[{"index":0,"delta":{"role":"assistant","tool_calls":[{"index":0,"id":"call_abc","type":"function","function":{"name":"lookup","arguments":"{\"ci"}}]},"finish_reason":null}]}`,
		`data: {"id":"c1","object":"chat.completion.chunk","created":1,"model":"m","choices":[{"index":0,"delta":{"tool_calls":[{"index":0,"function":{"arguments":"ty\":\"Paris\"}"}}]},"finish_reason":null}]}`,
		`data: {"id":"c1","object":"chat.completion.chunk","created":1,"model":"m","choices":[{"index":0,"delta":{},"finish_reason":"tool_calls"}]}`,
		`data: [DONE]`,
	))

	body, _, apiErr := aggregateForTest(c, resp)
	if apiErr != nil {
		t.Fatalf("unexpected error: %v", apiErr)
	}
	if !strings.Contains(string(body), `"id":"call_abc"`) {
		t.Fatalf("tool call id lost: %s", body)
	}
	if !strings.Contains(string(body), `lookup`) {
		t.Fatalf("tool name lost: %s", body)
	}
	if !strings.Contains(string(body), `{\"city\":\"Paris\"}`) {
		t.Fatalf("arguments not concatenated: %s", body)
	}
}

func TestAggregateSSEResponseReasoningContent(t *testing.T) {
	c := newAggregateTestContext()
	resp := sseResponse()
	resp.Body = ioNopCloser(sseBody(
		`data: {"id":"c2","object":"chat.completion.chunk","created":1,"model":"m","choices":[{"index":0,"delta":{"role":"assistant","reasoning_content":"think "},"finish_reason":null}]}`,
		`data: {"id":"c2","object":"chat.completion.chunk","created":1,"model":"m","choices":[{"index":0,"delta":{"reasoning_content":"hard"},"finish_reason":null}]}`,
		`data: {"id":"c2","object":"chat.completion.chunk","created":1,"model":"m","choices":[{"index":0,"delta":{"content":"answer"},"finish_reason":"stop"}]}`,
		`data: [DONE]`,
	))
	body, _, apiErr := aggregateForTest(c, resp)
	if apiErr != nil {
		t.Fatalf("unexpected error: %v", apiErr)
	}
	if !strings.Contains(string(body), `"reasoning_content":"think hard"`) {
		t.Fatalf("reasoning not folded: %s", body)
	}
	if !strings.Contains(string(body), `"content":"answer"`) {
		t.Fatalf("content not folded: %s", body)
	}
}

func TestAggregateSSEResponseEmptyStreamFails(t *testing.T) {
	c := newAggregateTestContext()
	resp := sseResponse()
	resp.Body = ioNopCloser(sseBody(`data: [DONE]`))
	if _, _, apiErr := aggregateForTest(c, resp); apiErr == nil {
		t.Fatal("a stream without choices must be an error")
	}
}

func TestForceStreamBody(t *testing.T) {
	rewritten, changed, err := ForceStreamBody([]byte(`{"model":"m","messages":[],"stream":false}`), true)
	if err != nil || !changed {
		t.Fatalf("expected rewrite, got changed=%v err=%v", changed, err)
	}
	text := string(rewritten)
	if !strings.Contains(text, `"stream":true`) {
		t.Fatalf("stream not enabled: %s", text)
	}
	if !strings.Contains(text, `"include_usage":true`) {
		t.Fatalf("include_usage missing: %s", text)
	}

	_, changed, err = ForceStreamBody([]byte(`{"model":"m","stream":true}`), true)
	if err != nil || changed {
		t.Fatalf("an already streaming body must be left alone")
	}

	// stream_options must be preserved when the upstream already set one.
	rewritten, changed, err = ForceStreamBody([]byte(`{"model":"m","stream_options":{"foo":"bar"}}`), true)
	if err != nil || !changed {
		t.Fatalf("expected rewrite")
	}
	if !strings.Contains(string(rewritten), `"foo":"bar"`) || !strings.Contains(string(rewritten), `"include_usage":true`) {
		t.Fatalf("stream_options lost: %s", rewritten)
	}
}

func TestWildcardMatch(t *testing.T) {
	cases := []struct {
		pattern string
		name    string
		want    bool
	}{
		{"*", "claude-opus-4-8", true},
		{"claude*", "claude-opus-4-8", true},
		{"claude*", "gpt-4o", false},
		{"*-thinking", "gpt-5-thinking", true},
		{"gpt-4o", "gpt-4o", true},
		{"gpt-4o", "gpt-4o-mini", false},
	}
	for _, tc := range cases {
		if got := wildcardMatch(tc.pattern, tc.name); got != tc.want {
			t.Fatalf("wildcardMatch(%q,%q)=%v want %v", tc.pattern, tc.name, got, tc.want)
		}
	}
}

// ioNopCloser adapts a reader for http.Response.Body without pulling io into
// every call site.
func ioNopCloser(r *strings.Reader) *readCloser { return &readCloser{r: r} }

type readCloser struct{ r *strings.Reader }

func (rc *readCloser) Read(p []byte) (int, error) { return rc.r.Read(p) }
func (rc *readCloser) Close() error               { return nil }

func aggregateForTest(c *gin.Context, resp *http.Response) ([]byte, *dto.Usage, *types.NewAPIError) {
	info, infoErr := relaycommon.GenRelayInfo(c, types.RelayFormatOpenAI, &dto.GeneralOpenAIRequest{Model: "gpt-test"}, nil)
	if infoErr != nil {
		panic(infoErr)
	}
	info.RelayMode = relayconstant.RelayModeChatCompletions
	body, usage, err := AggregateSSEResponse(c, resp, info)
	return body, usage, err
}

func TestRequestDumpMergesRequestAndResponseHalves(t *testing.T) {
	dir := t.TempDir()
	settings := &system_setting.RequestDumpSettings{
		Enabled:   true,
		Directory: dir,
	}
	// First write: the request half, no answer yet.
	reqRecord := RequestDumpRecord{
		RequestID: "20260101000000abc",
		Request:   newRequestDumpBody([]byte(`{"model":"gpt-4o","messages":[{"role":"user","content":"hi"}]}`), 1<<20),
	}
	if err := writeRequestDump(settings, reqRecord); err != nil {
		t.Fatal(err)
	}
	// Second write: the answer half, arriving with an empty request body.
	respRecord := RequestDumpRecord{
		RequestID: "20260101000000abc",
		Response:  &RequestDumpBody{},
		Usage:     []byte(`{"total_tokens":3}`),
	}
	respRecord.Response = nil
	body := newRequestDumpBody([]byte(`{"choices":[{"index":0,"message":{"role":"assistant","content":"hello"}}]}`), 1<<20)
	respRecord.Response = &body
	if err := writeRequestDump(settings, respRecord); err != nil {
		t.Fatal(err)
	}

	raw, err := os.ReadFile(filepath.Join(dir, "20260101000000abc.json"))
	if err != nil {
		t.Fatal(err)
	}
	var merged RequestDumpRecord
	if err := json.Unmarshal(raw, &merged); err != nil {
		t.Fatal(err)
	}
	if merged.Request.JSON == nil {
		t.Fatalf("request half was lost: %s", raw)
	}
	if merged.Response == nil || merged.Response.JSON == nil {
		t.Fatalf("response half missing: %s", raw)
	}
	if len(merged.Usage) == 0 {
		t.Fatalf("usage lost: %s", raw)
	}
}

func TestShouldForceUpstreamStreamCoversBothAggregatedModes(t *testing.T) {
	// The gate must answer yes for every mode its aggregator understands, no
	// matter which handler asked: the chat handler and the claude handler both
	// funnel through here.
	base := &relaycommon.RelayInfo{
		ChannelMeta: &relaycommon.ChannelMeta{ChannelId: 7, UpstreamModelName: "claude-sonnet-5-5"},
	}
	for _, mode := range []int{relayconstant.RelayModeChatCompletions, relayconstant.RelayModeCompletions} {
		info := *base
		info.RelayMode = mode
		if !ShouldForceUpstreamStream(&info, []byte(`{"model":"claude-sonnet-5-5","stream":false}`)) {
			t.Fatalf("mode %d must be rewritten", mode)
		}
	}

	// A client that already streams keeps its own shape.
	info := *base
	info.RelayMode = relayconstant.RelayModeChatCompletions
	info.IsStream = true
	if ShouldForceUpstreamStream(&info, []byte(`{"model":"m"}`)) {
		t.Fatal("a streaming client must not be rewritten")
	}
	info.IsStream = false
	if ShouldForceUpstreamStream(&info, []byte(`{"model":"m","stream":true}`)) {
		t.Fatal("a body that already streams must not be rewritten")
	}
}

func TestExplainForceUpstreamStreamTreatsClaudeAsChatCompletions(t *testing.T) {
	// /v1/messages has no relay mode of its own, so Path2RelayMode leaves it
	// Unknown. The gate must recognise the Claude relay format instead of
	// refusing every messages request for having "no aggregator".
	info := &relaycommon.RelayInfo{
		ChannelMeta: &relaycommon.ChannelMeta{ChannelId: 3, UpstreamModelName: "claude-sonnet-5-5"},
		RelayFormat: types.RelayFormatClaude,
		RelayMode:   relayconstant.RelayModeUnknown,
	}
	wanted, reason := ExplainForceUpstreamStream(info, []byte(`{"model":"claude-sonnet-5-5","max_tokens":16}`))
	if !wanted {
		t.Fatalf("claude messages must be rewritten, refused with %q", reason)
	}
	if info.RelayMode != relayconstant.RelayModeUnknown {
		t.Fatalf("the gate must restore the original relay mode, got %d", info.RelayMode)
	}
}
