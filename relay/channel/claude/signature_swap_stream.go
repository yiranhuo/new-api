package claude

import (
	"github.com/QuantumNous/new-api/common"
	"github.com/QuantumNous/new-api/constant"
	"github.com/QuantumNous/new-api/relay/helper"
	"github.com/QuantumNous/new-api/relaykit/dto"
	"github.com/QuantumNous/new-api/service/signatureswap"
	"github.com/gin-gonic/gin"
	"github.com/tidwall/sjson"
)

// signatureSwapStreamContextKey stores the per-response Claude signature-swap
// stream state in the gin context.
const signatureSwapStreamContextKey constant.ContextKey = "signature_swap_claude_stream"

// bufferedClaudeEvent is one client-facing SSE event held back while its
// thinking block waits for the signature decision.
type bufferedClaudeEvent struct {
	eventType string
	data      string
	index     int // original block index, -1 when the event has no index
}

// claudeSignatureSwapStream buffers the events of one thinking block until its
// signature is known: the upstream signature_delta decides whether the block is
// kept (signature swapped or original) or dropped (a user-prompt mint answered
// without any signature). Dropped blocks shift the indexes of the content
// blocks that follow so the client sees a contiguous block list.
type claudeSignatureSwapStream struct {
	buffering     bool
	bufferedBlock int
	buffer        []bufferedClaudeEvent
	// dropping is true after a thinking block was dropped at its
	// signature_delta and before its content_block_stop was consumed.
	dropping     bool
	droppedBlock int
	droppedCount int
}

func getClaudeSignatureSwapStream(c *gin.Context) *claudeSignatureSwapStream {
	state, _ := common.GetContextKeyType[*claudeSignatureSwapStream](c, signatureSwapStreamContextKey)
	return state
}

func clearClaudeSignatureSwapStream(c *gin.Context) {
	common.SetContextKey(c, signatureSwapStreamContextKey, nil)
}

func claudeEventIndex(response *dto.ClaudeResponse) int {
	if response.Index == nil {
		return -1
	}
	return *response.Index
}

func newBufferedClaudeEvent(response *dto.ClaudeResponse, data string) bufferedClaudeEvent {
	return bufferedClaudeEvent{eventType: response.Type, data: data, index: claudeEventIndex(response)}
}

// flushClaudeSignatureSwapBuffer writes the buffered thinking-block events in
// their original order, shifting block indexes for blocks already dropped.
func flushClaudeSignatureSwapBuffer(c *gin.Context, state *claudeSignatureSwapStream) {
	for _, event := range state.buffer {
		data := event.data
		if state.droppedCount > 0 && event.index >= state.droppedCount {
			if patched, err := sjson.Set(data, "index", event.index-state.droppedCount); err == nil {
				data = patched
			} else {
				common.SysError(common.LogText("signature swap: failed to shift buffered event index: %s", err.Error()))
			}
		}
		helper.ClaudeChunkData(c, dto.ClaudeResponse{Type: event.eventType}, data)
	}
	state.buffer = nil
}

// swapClaudeSignatureDelta applies signature swapping to a signature_delta
// event that was not buffered (for example math-prompt swapping).
func swapClaudeSignatureDelta(c *gin.Context, response *dto.ClaudeResponse, data *string) {
	if response.Type != "content_block_delta" || response.Delta == nil || response.Delta.Type != "signature_delta" || response.Delta.Signature == "" {
		return
	}
	original := response.Delta.Signature
	swapped := signatureswap.SwapSignature(c, original)
	if swapped == original {
		return
	}
	if patched, err := sjson.Set(*data, "delta.signature", swapped); err == nil {
		*data = patched
		response.Delta.Signature = swapped
	} else {
		common.SysError(common.LogText("signature swap: failed to patch signature_delta: %s", err.Error()))
	}
}

// handleClaudeSignatureSwapStream applies the signature swap to a Claude-format
// stream event. It returns false when the event must not be written now: it was
// buffered, consumed as part of a dropped block, or already flushed with its
// block.
func handleClaudeSignatureSwapStream(c *gin.Context, response *dto.ClaudeResponse, data *string) bool {
	state := getClaudeSignatureSwapStream(c)

	if state == nil {
		if response.Type == "content_block_start" && response.ContentBlock != nil &&
			response.ContentBlock.Type == "thinking" && signatureswap.ShouldDropThinkingOnMissingSignature(c) {
			state = &claudeSignatureSwapStream{
				buffering:     true,
				bufferedBlock: claudeEventIndex(response),
				buffer:        []bufferedClaudeEvent{newBufferedClaudeEvent(response, *data)},
			}
			common.SetContextKey(c, signatureSwapStreamContextKey, state)
			return false
		}
		swapClaudeSignatureDelta(c, response, data)
		return true
	}

	if state.dropping {
		if response.Index == nil {
			// Index-less events (ping, message_delta, message_stop) do not
			// belong to the dropped block; keep forwarding them.
			swapClaudeSignatureDelta(c, response, data)
			return true
		}
		if response.GetIndex() == state.droppedBlock {
			if response.Type == "content_block_stop" {
				state.dropping = false
			}
			return false
		}
		state.dropping = false
	}

	if state.buffering {
		state.buffer = append(state.buffer, newBufferedClaudeEvent(response, *data))
		if response.Type == "content_block_stop" {
			// The block ended without a signature: keep it as the upstream sent it.
			state.buffering = false
			flushClaudeSignatureSwapBuffer(c, state)
			return false
		}
		if response.Type == "content_block_delta" && response.Delta != nil && response.Delta.Type == "signature_delta" && response.Delta.Signature != "" {
			original := response.Delta.Signature
			swapped, outcome := signatureswap.SwapSignatureOutcome(c, original)
			if outcome == signatureswap.SwapOutcomeDropThinking {
				state.buffering = false
				state.dropping = true
				state.droppedBlock = state.bufferedBlock
				state.droppedCount++
				state.buffer = nil
				return false
			}
			if swapped != original {
				if patched, err := sjson.Set(*data, "delta.signature", swapped); err == nil {
					*data = patched
					state.buffer[len(state.buffer)-1].data = patched
				} else {
					common.SysError(common.LogText("signature swap: failed to patch signature_delta: %s", err.Error()))
				}
			}
			state.buffering = false
			flushClaudeSignatureSwapBuffer(c, state)
			return false
		}
		return false
	}

	if state.droppedCount > 0 && response.Index != nil && response.GetIndex() >= state.droppedCount {
		if patched, err := sjson.Set(*data, "index", response.GetIndex()-state.droppedCount); err == nil {
			*data = patched
		} else {
			common.SysError(common.LogText("signature swap: failed to shift event index: %s", err.Error()))
		}
	}

	if response.Type == "content_block_start" && response.ContentBlock != nil && response.ContentBlock.Type == "thinking" {
		state.buffering = true
		state.bufferedBlock = claudeEventIndex(response)
		state.buffer = []bufferedClaudeEvent{newBufferedClaudeEvent(response, *data)}
		return false
	}

	swapClaudeSignatureDelta(c, response, data)
	return true
}

// flushPendingClaudeSignatureSwap writes a thinking block left buffered when
// the stream ends (or errors) before its terminator.
func flushPendingClaudeSignatureSwap(c *gin.Context) {
	state := getClaudeSignatureSwapStream(c)
	if state == nil || !state.buffering {
		return
	}
	state.buffering = false
	flushClaudeSignatureSwapBuffer(c, state)
}
