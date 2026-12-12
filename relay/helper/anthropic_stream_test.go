package helper

import (
	"strings"
	"testing"
)

// claudeTextStream is the shape Anthropic sends for a short text answer with
// usage split across message_start and message_delta.
const claudeTextStream = `event: message_start
data: {"type":"message_start","message":{"id":"msg_01ABC","type":"message","role":"assistant","model":"claude-sonnet-4-5-20250929","content":[],"stop_reason":null,"usage":{"input_tokens":25,"cache_creation_input_tokens":100,"cache_read_input_tokens":40,"output_tokens":1}}}

event: content_block_start
data: {"type":"content_block_start","index":0,"content_block":{"type":"text","text":""}}

event: ping
data: {"type":"ping"}

event: content_block_delta
data: {"type":"content_block_delta","index":0,"delta":{"type":"text_delta","text":"你好"}}

event: content_block_delta
data: {"type":"content_block_delta","index":0,"delta":{"type":"text_delta","text":"，世界"}}

event: content_block_stop
data: {"type":"content_block_stop","index":0}

event: message_delta
data: {"type":"message_delta","delta":{"stop_reason":"end_turn"},"usage":{"output_tokens":7}}

event: message_stop
data: {"type":"message_stop"}

`

func TestAggregateAnthropicStreamText(t *testing.T) {
	message, err := AggregateAnthropicStream(strings.NewReader(claudeTextStream))
	if err != nil {
		t.Fatalf("aggregate: %v", err)
	}
	if message.Id != "msg_01ABC" {
		t.Fatalf("id = %q", message.Id)
	}
	if message.Type != "message" || message.Role != "assistant" {
		t.Fatalf("type/role = %q/%q", message.Type, message.Role)
	}
	if message.Model != "claude-sonnet-4-5-20250929" {
		t.Fatalf("model = %q", message.Model)
	}
	if len(message.Content) != 1 {
		t.Fatalf("content blocks = %d", len(message.Content))
	}
	if message.Content[0].Text == nil || *message.Content[0].Text != "你好，世界" {
		t.Fatalf("text = %v", message.Content[0].Text)
	}
	if message.StopReason != "end_turn" {
		t.Fatalf("stop_reason = %q", message.StopReason)
	}
	if message.Usage == nil {
		t.Fatal("usage missing")
	}
	if message.Usage.InputTokens != 25 || message.Usage.OutputTokens != 7 {
		t.Fatalf("usage = %d/%d", message.Usage.InputTokens, message.Usage.OutputTokens)
	}
	if message.Usage.CacheReadInputTokens != 40 || message.Usage.CacheCreationInputTokens != 100 {
		t.Fatalf("cache usage lost: %+v", message.Usage)
	}
}

// claudeToolStream interleaves a thinking block and a tool_use block whose
// input arrives as fragments, which is where a naive concatenation goes wrong.
const claudeToolStream = `data: {"type":"message_start","message":{"id":"msg_02TOOL","type":"message","role":"assistant","model":"claude-sonnet-4-5-20250929","content":[],"usage":{"input_tokens":31,"output_tokens":1}}}

data: {"type":"content_block_start","index":0,"content_block":{"type":"thinking","thinking":""}}
data: {"type":"content_block_delta","index":0,"delta":{"type":"thinking_delta","thinking":"先查天气"}}
data: {"type":"content_block_delta","index":0,"delta":{"type":"signature_delta","signature":"sig-abc"}}
data: {"type":"content_block_stop","index":0}

data: {"type":"content_block_start","index":1,"content_block":{"type":"tool_use","id":"toolu_01","name":"get_weather"}}
data: {"type":"content_block_delta","index":1,"delta":{"type":"input_json_delta","partial_json":"{\"city\":\"北"}}
data: {"type":"content_block_delta","index":1,"delta":{"type":"input_json_delta","partial_json":"京\"}"}}
data: {"type":"content_block_stop","index":1}

data: {"type":"message_delta","delta":{"stop_reason":"tool_use"},"usage":{"output_tokens":19}}
`

func TestAggregateAnthropicStreamThinkingAndToolUse(t *testing.T) {
	message, err := AggregateAnthropicStream(strings.NewReader(claudeToolStream))
	if err != nil {
		t.Fatalf("aggregate: %v", err)
	}
	if len(message.Content) != 2 {
		t.Fatalf("content blocks = %d", len(message.Content))
	}
	thinking := message.Content[0]
	if thinking.Type != "thinking" || thinking.Thinking == nil || *thinking.Thinking != "先查天气" {
		t.Fatalf("thinking block = %+v", thinking)
	}
	if thinking.Signature != "sig-abc" {
		t.Fatalf("signature = %q", thinking.Signature)
	}
	toolUse := message.Content[1]
	if toolUse.Type != "tool_use" || toolUse.Id != "toolu_01" || toolUse.Name != "get_weather" {
		t.Fatalf("tool_use block = %+v", toolUse)
	}
	input, ok := toolUse.Input.(map[string]any)
	if !ok {
		t.Fatalf("tool input type = %T", toolUse.Input)
	}
	if input["city"] != "北京" {
		t.Fatalf("tool input = %+v", input)
	}
	if message.StopReason != "tool_use" {
		t.Fatalf("stop_reason = %q", message.StopReason)
	}
}

func TestAggregateAnthropicStreamErrorEventFails(t *testing.T) {
	stream := "data: {\"type\":\"message_start\",\"message\":{\"id\":\"m\",\"role\":\"assistant\",\"model\":\"c\"}}\n" +
		"data: {\"type\":\"error\",\"error\":{\"type\":\"overloaded_error\",\"message\":\"Overloaded\"}}\n"
	if _, err := AggregateAnthropicStream(strings.NewReader(stream)); err == nil {
		t.Fatal("expected an error for an upstream error event")
	} else if !strings.Contains(err.Error(), "overloaded_error") {
		t.Fatalf("error = %v", err)
	}
}

func TestAggregateAnthropicStreamEmptyFails(t *testing.T) {
	stream := "data: {\"type\":\"message_start\",\"message\":{\"id\":\"m\",\"role\":\"assistant\",\"model\":\"c\"}}\n" +
		"data: {\"type\":\"message_stop\"}\n"
	if _, err := AggregateAnthropicStream(strings.NewReader(stream)); err == nil {
		t.Fatal("expected an error for a stream with no content")
	}
}
