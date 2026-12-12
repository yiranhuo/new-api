package helper

import (
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"sort"
	"strings"

	relaycommon "github.com/QuantumNous/new-api/relay/common"
	"github.com/QuantumNous/new-api/relaykit/dto"
	"github.com/QuantumNous/new-api/relaykit/types"
)

// anthropicAggregator folds an Anthropic Messages event stream back into one
// dto.ClaudeResponse so the non-stream handler can serve it untouched.
//
// The events this has to understand:
//
//	message_start            opens the message and carries the initial usage
//	content_block_start      opens block N (text, thinking, tool_use, server_tool_use)
//	content_block_delta      appends text_delta / thinking_delta / input_json_delta
//	content_block_stop       closes block N
//	message_delta            carries stop_reason and the final output token count
//	message_stop             ends the stream
//	ping / error             ignored, or turned into a failed request
//
// Blocks are keyed by index because thinking and tool_use blocks interleave, and
// input_json_delta fragments must be concatenated before they parse.
type anthropicAggregator struct {
	messageID  string
	model      string
	role       string
	stopReason string
	usage      *dto.ClaudeUsage
	blocks     map[int]*anthropicBlock
	order      []int
	lastEvent  string
}

type anthropicBlock struct {
	blockType string
	// text and thinking accumulate their deltas in a builder-free way: the
	// fragments are small and few, so plain concatenation is cheaper to read.
	text       strings.Builder
	thinking   strings.Builder
	signature  strings.Builder
	partial    strings.Builder
	toolID     string
	serverName string
	caller     json.RawMessage
	citations  json.RawMessage
	closed     bool
}

func newAnthropicAggregator() *anthropicAggregator {
	return &anthropicAggregator{blocks: make(map[int]*anthropicBlock)}
}

// consume applies one SSE data frame. Frames that are not JSON (heartbeats,
// keep-alive comments already stripped by the scanner) are skipped.
func (a *anthropicAggregator) consume(data string) error {
	trimmed := strings.TrimSpace(data)
	if trimmed == "" || trimmed == "[DONE]" {
		return nil
	}
	var event struct {
		Type    string             `json:"type"`
		Index   *int               `json:"index"`
		Message json.RawMessage    `json:"message"`
		Content json.RawMessage    `json:"content_block"`
		Delta   json.RawMessage    `json:"delta"`
		Usage   *dto.ClaudeUsage   `json:"usage"`
		Error   *types.ClaudeError `json:"error"`
	}
	if err := json.Unmarshal([]byte(trimmed), &event); err != nil {
		// A malformed frame in an otherwise healthy stream is not fatal: the
		// previous event already opened the message, and the next one continues.
		a.lastEvent = trimmed
		return nil
	}
	a.lastEvent = trimmed

	switch event.Type {
	case "error":
		if event.Error != nil && event.Error.Type != "" {
			return fmt.Errorf("upstream stream error (%s): %s", event.Error.Type, event.Error.Message)
		}
		return fmt.Errorf("upstream stream reported an error")
	case "message_start":
		if len(event.Message) > 0 {
			var start struct {
				Id      string            `json:"id"`
				Model   string            `json:"model"`
				Role    string            `json:"role"`
				Usage   *dto.ClaudeUsage  `json:"usage"`
				Content []json.RawMessage `json:"content"`
			}
			if err := json.Unmarshal(event.Message, &start); err == nil {
				a.messageID = start.Id
				a.model = start.Model
				a.role = start.Role
				if start.Usage != nil {
					a.usage = start.Usage
				}
				// Anthropic may open with pre-filled blocks; keep their index
				// order so the assembled message matches the wire order.
				for i := range start.Content {
					block := a.block(i)
					block.closed = false
				}
			}
		}
	case "content_block_start":
		if event.Index != nil && len(event.Content) > 0 {
			block := a.block(*event.Index)
			var start struct {
				Type       string          `json:"type"`
				Id         string          `json:"id"`
				Name       string          `json:"name"`
				Text       string          `json:"text"`
				Thinking   string          `json:"thinking"`
				Data       string          `json:"data"`
				Caller     json.RawMessage `json:"caller"`
				ServerName string          `json:"server_name"`
				Citations  json.RawMessage `json:"citations"`
				Input      json.RawMessage `json:"input"`
			}
			if err := json.Unmarshal(event.Content, &start); err == nil {
				block.blockType = start.Type
				block.toolID = start.Id
				block.serverName = start.Name
				block.caller = start.Caller
				block.citations = start.Citations
				block.text.WriteString(start.Text)
				block.thinking.WriteString(start.Thinking)
				if start.Type == "tool_use" && len(start.Input) > 0 {
					block.partial.Write(start.Input)
				}
			}
		}
	case "content_block_delta":
		if event.Index != nil && len(event.Delta) > 0 {
			block := a.block(*event.Index)
			var delta struct {
				Type        string `json:"type"`
				Text        string `json:"text"`
				Thinking    string `json:"thinking"`
				Signature   string `json:"signature"`
				PartialJson string `json:"partial_json"`
			}
			if err := json.Unmarshal(event.Delta, &delta); err == nil {
				switch delta.Type {
				case "text_delta":
					block.text.WriteString(delta.Text)
				case "thinking_delta":
					block.thinking.WriteString(delta.Thinking)
				case "signature_delta":
					block.signature.WriteString(delta.Signature)
				case "input_json_delta":
					block.partial.WriteString(delta.PartialJson)
				default:
					block.text.WriteString(delta.Text)
				}
			}
		}
	case "content_block_stop":
		if event.Index != nil {
			a.block(*event.Index).closed = true
		}
	case "message_delta":
		if len(event.Delta) > 0 {
			var delta struct {
				StopReason string `json:"stop_reason"`
			}
			if err := json.Unmarshal(event.Delta, &delta); err == nil && delta.StopReason != "" {
				a.stopReason = delta.StopReason
			}
		}
		if event.Usage != nil {
			// message_delta carries the authoritative output count. The start
			// event reports what the prompt cost, this one what the answer did.
			if a.usage == nil {
				a.usage = event.Usage
			} else {
				a.usage.OutputTokens = event.Usage.OutputTokens
				if event.Usage.InputTokens > 0 {
					a.usage.InputTokens = event.Usage.InputTokens
				}
				if event.Usage.CacheReadInputTokens > 0 {
					a.usage.CacheReadInputTokens = event.Usage.CacheReadInputTokens
				}
				if event.Usage.CacheCreationInputTokens > 0 {
					a.usage.CacheCreationInputTokens = event.Usage.CacheCreationInputTokens
				}
				if event.Usage.OutputTokensDetails != nil {
					a.usage.OutputTokensDetails = event.Usage.OutputTokensDetails
				}
				if event.Usage.CacheCreation != nil {
					a.usage.CacheCreation = event.Usage.CacheCreation
				}
				if event.Usage.ClaudeCacheCreation5mTokens > 0 {
					a.usage.ClaudeCacheCreation5mTokens = event.Usage.ClaudeCacheCreation5mTokens
				}
				if event.Usage.ClaudeCacheCreation1hTokens > 0 {
					a.usage.ClaudeCacheCreation1hTokens = event.Usage.ClaudeCacheCreation1hTokens
				}
				if event.Usage.ServerToolUse != nil {
					a.usage.ServerToolUse = event.Usage.ServerToolUse
				}
				if event.Usage.BillingUsage != nil {
					a.usage.BillingUsage = event.Usage.BillingUsage
				}
			}
		}
	case "message_stop":
		// Nothing to record: stopping is implied by the end of the body.
	case "ping":
	default:
		// Unknown event types are ignorable by the SSE contract.
	}
	return nil
}

func (a *anthropicAggregator) block(index int) *anthropicBlock {
	if existing, ok := a.blocks[index]; ok {
		return existing
	}
	block := &anthropicBlock{}
	a.blocks[index] = block
	a.order = append(a.order, index)
	sort.Ints(a.order)
	return block
}

// build renders the assembled message. It returns an error when the stream
// carried no content at all, because a silent empty answer would be billed as a
// success.
func (a *anthropicAggregator) build() (*dto.ClaudeResponse, error) {
	response := &dto.ClaudeResponse{
		Id:         a.messageID,
		Type:       "message",
		Role:       a.role,
		Model:      a.model,
		StopReason: a.stopReason,
		Usage:      a.usage,
	}
	if response.Role == "" {
		response.Role = "assistant"
	}

	for _, index := range a.order {
		block := a.blocks[index]
		rendered, ok := block.render()
		if !ok {
			continue
		}
		response.Content = append(response.Content, rendered)
	}

	if len(response.Content) == 0 {
		return nil, fmt.Errorf("upstream stream produced no content, last event: %.512s", a.lastEvent)
	}
	if response.StopReason == "" {
		response.StopReason = "end_turn"
	}
	return response, nil
}

// render turns one accumulated block into a dto.ClaudeMediaMessage, dropping
// blocks that ended up empty.
func (b *anthropicBlock) render() (dto.ClaudeMediaMessage, bool) {
	switch b.blockType {
	case "text":
		text := b.text.String()
		if text == "" {
			return dto.ClaudeMediaMessage{}, false
		}
		rendered := dto.ClaudeMediaMessage{Type: "text", Text: &text}
		if len(b.citations) > 0 {
			rendered.Citations = b.citations
		}
		return rendered, true
	case "thinking":
		thinking := b.thinking.String()
		if thinking == "" && b.signature.Len() == 0 {
			return dto.ClaudeMediaMessage{}, false
		}
		rendered := dto.ClaudeMediaMessage{Type: "thinking"}
		if thinking != "" {
			rendered.Thinking = &thinking
		}
		rendered.Signature = b.signature.String()
		return rendered, true
	case "tool_use":
		rendered := dto.ClaudeMediaMessage{
			Type: "tool_use",
			Id:   b.toolID,
			Name: b.serverName,
		}
		if raw := strings.TrimSpace(b.partial.String()); raw != "" {
			var input any
			if err := json.Unmarshal([]byte(raw), &input); err == nil {
				rendered.Input = input
			} else {
				// A truncated tool payload cannot be repaired; surface the raw
				// string so the caller can log it rather than swallow it.
				rendered.Input = raw
			}
		}
		return rendered, true
	case "server_tool_use":
		rendered := dto.ClaudeMediaMessage{
			Type:       "server_tool_use",
			Id:         b.toolID,
			ServerName: b.serverName,
		}
		if len(b.caller) > 0 {
			rendered.Caller = b.caller
		}
		if raw := strings.TrimSpace(b.partial.String()); raw != "" {
			var input any
			if err := json.Unmarshal([]byte(raw), &input); err == nil {
				rendered.Input = input
			}
		}
		return rendered, true
	default:
		text := b.text.String()
		if text == "" {
			return dto.ClaudeMediaMessage{}, false
		}
		rendered := dto.ClaudeMediaMessage{Type: b.blockType, Text: &text}
		return rendered, true
	}
}

// AggregateAnthropicStream reads an Anthropic SSE body and returns the message
// it describes. The body is consumed; callers replace it before handing the
// response to the non-stream handler.
func AggregateAnthropicStream(body io.Reader) (*dto.ClaudeResponse, error) {
	if body == nil {
		return nil, fmt.Errorf("no upstream body to aggregate")
	}
	aggregator := newAnthropicAggregator()
	err := forEachSSEData(body, func(data string) error {
		return aggregator.consume(data)
	})
	if err != nil {
		return nil, err
	}
	return aggregator.build()
}

// AggregateAnthropicResponse is the relay-facing wrapper: it aggregates the SSE
// body and returns JSON bytes plus the parsed usage, ready to be handed back to
// the non-stream path.
func AggregateAnthropicResponse(resp *http.Response, info *relaycommon.RelayInfo) ([]byte, *dto.Usage, *types.NewAPIError) {
	if resp == nil || resp.Body == nil {
		return nil, nil, types.NewError(fmt.Errorf("no upstream body to aggregate"), types.ErrorCodeBadResponseBody)
	}
	message, err := AggregateAnthropicStream(resp.Body)
	if err != nil {
		return nil, nil, types.NewError(err, types.ErrorCodeBadResponseBody)
	}
	payload, err := json.Marshal(message)
	if err != nil {
		return nil, nil, types.NewError(err, types.ErrorCodeBadResponseBody)
	}
	usage := anthropicUsageToDTO(message.Usage, info)
	return payload, usage, nil
}

// anthropicUsageToDTO mirrors HandleClaudeResponseData's usage mapping so the
// aggregated path bills exactly like the native non-stream path.
func anthropicUsageToDTO(source *dto.ClaudeUsage, info *relaycommon.RelayInfo) *dto.Usage {
	usage := &dto.Usage{}
	if source == nil {
		return usage
	}
	usage.PromptTokens = source.InputTokens
	usage.CompletionTokens = source.OutputTokens
	usage.TotalTokens = source.InputTokens + source.OutputTokens
	usage.UsageSemantic = "anthropic"
	usage.BillingUsage = dto.CloneBillingUsage(source.BillingUsage)
	if usage.BillingUsage == nil {
		usage.BillingUsage = dto.NewClaudeMessagesBillingUsage(source)
	}
	usage.PromptTokensDetails.CachedTokens = source.CacheReadInputTokens
	usage.PromptTokensDetails.CachedCreationTokens = source.CacheCreationInputTokens
	usage.ClaudeCacheCreation5mTokens = source.GetCacheCreation5mTokens()
	usage.ClaudeCacheCreation1hTokens = source.GetCacheCreation1hTokens()
	usage.CompletionTokenDetails.ReasoningTokens = source.GetThinkingTokens()
	return usage
}
