package helper

import (
	"fmt"
	"io"
	"net/http"
	"reflect"
	"strings"

	"github.com/QuantumNous/new-api/common"
	"github.com/QuantumNous/new-api/logger"
	relaycommon "github.com/QuantumNous/new-api/relay/common"
	relayconstant "github.com/QuantumNous/new-api/relay/constant"
	"github.com/QuantumNous/new-api/relaykit/dto"
	"github.com/QuantumNous/new-api/relaykit/types"
	"github.com/gin-gonic/gin"
)

// AggregateSSEResponse folds an upstream Server-Sent-Events stream into the
// single JSON document the same request would have produced had it not been
// streamed. It exists for upstreams that refuse to serve non-stream requests
// in one shot: the gateway asks for SSE so the upstream starts emitting
// immediately, then reassembles the chunks before answering a client that
// expects a synchronous body.
//
// The function never touches c.Writer, so it can be rebased independently of
// the streaming handlers, and it is safe to call after the client has already
// disconnected (the caller decides what to do with the result).
//
// It returns the aggregated body plus the usage read from the stream. When the
// upstream sent no usage frame the returned usage is nil and the caller must
// fall back to the same estimation the native stream handler would use.
func AggregateSSEResponse(c *gin.Context, resp *http.Response, info *relaycommon.RelayInfo) ([]byte, *dto.Usage, *types.NewAPIError) {
	if c == nil {
		// logger helpers dereference the gin context for the request id.
		c = &gin.Context{}
	}
	if resp == nil || resp.Body == nil {
		return nil, nil, types.NewOpenAIError(fmt.Errorf("invalid response or response body"), types.ErrorCodeBadResponse, http.StatusInternalServerError)
	}
	if infoIsNil(info) {
		return nil, nil, types.NewOpenAIError(fmt.Errorf("relay info is nil"), types.ErrorCodeBadResponse, http.StatusInternalServerError)
	}

	switch info.RelayMode {
	case relayconstant.RelayModeChatCompletions, relayconstant.RelayModeUnknown:
		return aggregateChatCompletions(c, resp, info)
	case relayconstant.RelayModeCompletions:
		return aggregateCompletions(c, resp, info)
	default:
		// Aggregating other relay modes would silently emit a body in the wrong
		// protocol. Fail loudly so the caller can retry without forcing stream.
		return nil, nil, types.NewOpenAIError(
			fmt.Errorf("forced upstream stream aggregation is not implemented for this relay mode"),
			types.ErrorCodeBadResponseBody,
			http.StatusInternalServerError,
		)
	}
}

// infoIsNil guards against a typed-nil *RelayInfo, which passes an `== nil`
// check but panics on the first field read.
func infoIsNil(info *relaycommon.RelayInfo) bool {
	return info == nil || reflect.ValueOf(info).IsNil()
}

// modelNameOf reads the upstream model defensively: the name lives on the
// per-attempt ChannelMeta pointer, which a caller that did not run
// InitChannelMeta leaves nil.
func modelNameOf(info *relaycommon.RelayInfo) string {
	if infoIsNil(info) {
		return ""
	}
	if cm := info.ChannelMeta; cm != nil {
		return cm.UpstreamModelName
	}
	return info.OriginModelName
}

// aggregateChatCompletions folds chat.completion.chunk frames into one
// chat.completion object.
func aggregateChatCompletions(c *gin.Context, resp *http.Response, info *relaycommon.RelayInfo) ([]byte, *dto.Usage, *types.NewAPIError) {
	if c == nil || infoIsNil(info) {
		return nil, nil, types.NewOpenAIError(fmt.Errorf("aggregate chat completions: nil context or relay info"), types.ErrorCodeBadResponse, http.StatusInternalServerError)
	}
	// UpstreamModelName is set per attempt, but a direct caller (or a channel
	// whose adaptor never mapped a model) may leave it empty; the frames carry
	// the model anyway and newChatAggregator only uses this as a fallback.
	acc := newChatAggregator(modelNameOf(info))
	if acc == nil {
		return nil, nil, types.NewOpenAIError(fmt.Errorf("aggregator init failed"), types.ErrorCodeBadResponseBody, http.StatusInternalServerError)
	}

	var lastData string
	var secondLastData string
	plainErr := forEachSSEData(resp.Body, func(data string) error {
		if lastData != "" {
			secondLastData = lastData
		}
		lastData = data
		return acc.consume(data)
	})
	if plainErr != nil {
		return nil, nil, types.NewOpenAIError(plainErr, types.ErrorCodeReadResponseBodyFailed, http.StatusInternalServerError)
	}

	// Some OpenAI-compatible gateways attach the full usage snapshot to the
	// second-to-last frame and then send an empty terminator, which the chat
	// stream handler already compensates for. Mirror that here so billing keeps
	// the upstream's own numbers instead of falling back to estimation.
	usageFrame := lastData
	if acc.usage == nil && secondLastData != "" {
		var probe struct {
			Usage *dto.Usage `json:"usage"`
		}
		if err := common.Unmarshal(common.StringToByteSlice(secondLastData), &probe); err == nil &&
			probe.Usage != nil &&
			probe.Usage.PromptTokens > 0 &&
			(probe.Usage.CompletionTokens > 0 || probe.Usage.TotalTokens > 0) {
			acc.mergeUsage(probe.Usage)
			usageFrame = secondLastData
		}
	}
	_ = usageFrame

	if acc.choices == 0 {
		// A stream that produced no choice at all is indistinguishable from a
		// protocol failure; surfacing the raw last frame helps operators see the
		// upstream's own error envelope.
		return nil, nil, types.NewOpenAIError(
			fmt.Errorf("upstream stream produced no choices, last frame: %.512s", lastData),
			types.ErrorCodeBadResponseBody,
			http.StatusInternalServerError,
		)
	}

	body, marshalErr := common.Marshal(acc.build())
	if marshalErr != nil {
		return nil, nil, types.NewOpenAIError(marshalErr, types.ErrorCodeBadResponseBody, http.StatusInternalServerError)
	}

	if common.DebugEnabled {
		logger.LogDebug(c, "aggregated forced-stream response: %s", body)
	}
	return body, acc.usage, nil
}

// aggregateCompletions folds text_completion frames into one completion object.
//
// The OpenAI-compatible /v1/completions aggregate is not part of relaykit's DTO
// surface, so the document is assembled from a local frame shape and the same
// usage probe `OpenaiHandler` would parse; the top-level fields the handler
// does not read do not affect billing or the client protocol.
func aggregateCompletions(c *gin.Context, resp *http.Response, info *relaycommon.RelayInfo) ([]byte, *dto.Usage, *types.NewAPIError) {
	if c == nil || infoIsNil(info) {
		return nil, nil, types.NewOpenAIError(fmt.Errorf("aggregate completions: nil context or relay info"), types.ErrorCodeBadResponse, http.StatusInternalServerError)
	}
	type completionsFrame struct {
		Id      string `json:"id"`
		Object  string `json:"object"`
		Created int64  `json:"created"`
		Model   string `json:"model"`
		Choices []struct {
			Index        int    `json:"index"`
			Text         string `json:"text"`
			FinishReason string `json:"finish_reason"`
		} `json:"choices"`
		Usage *dto.Usage `json:"usage"`
	}

	var (
		id      string
		object  = "text_completion"
		model   = modelNameOf(info)
		created int64
		usage   *dto.Usage
		texts   = map[int]*strings.Builder{}
		finish  = map[int]string{}
		order   []int
	)

	plainErr := forEachSSEData(resp.Body, func(data string) error {
		var frame completionsFrame
		if err := common.UnmarshalJsonStr(data, &frame); err != nil {
			return nil
		}
		if frame.Id != "" {
			id = frame.Id
		}
		if frame.Object != "" {
			object = frame.Object
		}
		if frame.Model != "" {
			model = frame.Model
		}
		if frame.Created != 0 {
			created = frame.Created
		}
		if frame.Usage != nil && (frame.Usage.PromptTokens > 0 || frame.Usage.CompletionTokens > 0) {
			usage = frame.Usage
		}
		for _, choice := range frame.Choices {
			builder, ok := texts[choice.Index]
			if !ok {
				builder = &strings.Builder{}
				texts[choice.Index] = builder
				order = append(order, choice.Index)
			}
			builder.WriteString(choice.Text)
			if choice.FinishReason != "" {
				finish[choice.Index] = choice.FinishReason
			}
		}
		return nil
	})
	if plainErr != nil {
		return nil, nil, types.NewOpenAIError(plainErr, types.ErrorCodeReadResponseBodyFailed, http.StatusInternalServerError)
	}
	if len(order) == 0 {
		return nil, nil, types.NewOpenAIError(fmt.Errorf("upstream stream produced no completions"), types.ErrorCodeBadResponseBody, http.StatusInternalServerError)
	}

	sortInts(order)
	choices := make([]map[string]any, 0, len(order))
	for _, index := range order {
		choices = append(choices, map[string]any{
			"index":         index,
			"text":          texts[index].String(),
			"finish_reason": finish[index],
			"logprobs":      nil,
		})
	}

	out := map[string]any{
		"id":      id,
		"object":  object,
		"created": created,
		"model":   model,
		"choices": choices,
	}
	if usage != nil {
		out["usage"] = usage
	}

	body, marshalErr := common.Marshal(out)
	if marshalErr != nil {
		return nil, nil, types.NewOpenAIError(marshalErr, types.ErrorCodeBadResponseBody, http.StatusInternalServerError)
	}
	if common.DebugEnabled {
		logger.LogDebug(c, "aggregated forced-stream completion: %s", body)
	}
	return body, usage, nil
}

// chromeAggregator accumulates chat.completion.chunk frames.
type chatAggregator struct {
	id                string
	model             string
	created           int64
	systemFingerprint string

	usage    *dto.Usage
	choices  int
	byIndex  map[int]*chatChoiceAcc
	order    []int
	gotFirst string
}

type chatChoiceAcc struct {
	role      string
	content   strings.Builder
	reasoning strings.Builder
	finish    string
	toolCalls *toolCallAccumulator
}

func newChatAggregator(defaultModel string) *chatAggregator {
	return &chatAggregator{
		model:   defaultModel,
		byIndex: map[int]*chatChoiceAcc{},
	}
}

func (a *chatAggregator) mergeUsage(in *dto.Usage) {
	if in == nil {
		return
	}
	a.usage = dto.MergeUsageNonZero(a.usage, in)
}

func (a *chatAggregator) consume(data string) error {
	var frame dto.ChatCompletionsStreamResponse
	if err := common.UnmarshalJsonStr(data, &frame); err != nil {
		// Keepalives and vendor frames are not fatal; a genuinely corrupt
		// payload still shows up later as "no choices produced".
		return nil
	}

	if frame.Id != "" {
		a.id = frame.Id
	}
	if frame.Model != "" {
		a.model = frame.Model
	}
	if frame.Created != 0 {
		a.created = frame.Created
	}
	if fp := frame.GetSystemFingerprint(); fp != "" {
		a.systemFingerprint = fp
	}
	if frame.Usage != nil {
		if frame.Usage.PromptTokens > 0 || frame.Usage.CompletionTokens > 0 || frame.Usage.TotalTokens > 0 {
			a.mergeUsage(frame.Usage)
		}
	}

	for _, choice := range frame.Choices {
		acc, ok := a.byIndex[choice.Index]
		if !ok {
			acc = &chatChoiceAcc{toolCalls: newToolCallAccumulator()}
			a.byIndex[choice.Index] = acc
			a.order = append(a.order, choice.Index)
			a.choices++
		}
		if choice.Delta.Role != "" {
			acc.role = choice.Delta.Role
		}
		acc.content.WriteString(choice.Delta.GetContentString())
		acc.reasoning.WriteString(choice.Delta.GetReasoningContent())
		if len(choice.Delta.ToolCalls) > 0 {
			acc.toolCalls.add(choice.Delta.ToolCalls)
		}
		if choice.FinishReason != nil && *choice.FinishReason != "" {
			acc.finish = *choice.FinishReason
		}
	}
	return nil
}

func (a *chatAggregator) build() dto.OpenAITextResponse {
	sortInts(a.order)

	out := dto.OpenAITextResponse{
		Id:      a.id,
		Object:  "chat.completion",
		Created: a.created,
		Model:   a.model,
		Choices: make([]dto.OpenAITextResponseChoice, 0, len(a.order)),
	}
	if a.id == "" {
		out.Id = fmt.Sprintf("chatcmpl-%d", a.created)
	}

	for _, index := range a.order {
		acc := a.byIndex[index]
		message := dto.Message{
			Role:    acc.role,
			Content: acc.content.String(),
		}
		if message.Role == "" {
			// A chunk stream always announces the role, but a truncated one may
			// not; clients reject an assistant message without a role.
			message.Role = "assistant"
		}
		// Content must stay a plain string even when empty: dto.Message.Content
		// is `any`, and an empty string is what a non-stream reply carries.
		if acc.reasoning.Len() > 0 {
			reasoning := acc.reasoning.String()
			message.ReasoningContent = &reasoning
		}
		if toolCalls := acc.toolCalls.build(); len(toolCalls) > 0 {
			raw, err := common.Marshal(toolCalls)
			if err == nil {
				message.ToolCalls = raw
			}
		}
		out.Choices = append(out.Choices, dto.OpenAITextResponseChoice{
			Index:        index,
			Message:      message,
			FinishReason: acc.finish,
		})
	}

	if a.usage != nil {
		out.Usage = *a.usage
	}
	return out
}

// toolCallAccumulator reassembles streamed tool_calls. Every delta carries only
// a slice of `arguments`; `id`, `type` and `function.name` arrive once, in the
// first frame of that index, and must never be overwritten by later frames.
type toolCallAccumulator struct {
	order   []int
	byIndex map[int]*toolCallSlot
}

type toolCallSlot struct {
	id        string
	callType  string
	name      string
	arguments strings.Builder
}

func newToolCallAccumulator() *toolCallAccumulator {
	return &toolCallAccumulator{byIndex: map[int]*toolCallSlot{}}
}

func (t *toolCallAccumulator) add(deltas []dto.ToolCallResponse) {
	for position, delta := range deltas {
		index := position
		if delta.Index != nil {
			index = *delta.Index
		}
		slot, ok := t.byIndex[index]
		if !ok {
			slot = &toolCallSlot{}
			t.byIndex[index] = slot
			t.order = append(t.order, index)
		}
		if slot.id == "" && delta.ID != "" {
			slot.id = delta.ID
		}
		if slot.callType == "" && delta.Type != nil {
			if str, ok := delta.Type.(string); ok && str != "" {
				slot.callType = str
			}
		}
		if slot.name == "" && delta.Function.Name != "" {
			slot.name = delta.Function.Name
		}
		slot.arguments.WriteString(delta.Function.Arguments)
	}
}

func (t *toolCallAccumulator) build() []dto.ToolCallResponse {
	if len(t.order) == 0 {
		return nil
	}
	sortInts(t.order)

	out := make([]dto.ToolCallResponse, 0, len(t.order))
	for _, index := range t.order {
		slot := t.byIndex[index]
		callType := slot.callType
		if callType == "" {
			callType = "function"
		}
		arguments := slot.arguments.String()
		if arguments == "" {
			// OpenAI always serialises arguments as a JSON string, and clients
			// parse it; an absent value breaks them.
			arguments = "{}"
		}
		out = append(out, dto.ToolCallResponse{
			ID:   slot.id,
			Type: callType,
			Function: dto.FunctionResponse{
				Name:      slot.name,
				Arguments: arguments,
			},
		})
	}
	return out
}

// forEachSSEData walks an SSE body and hands every `data:` payload to fn. The
// `[DONE]` sentinel and comment-only lines are skipped, matching what the
// scanner used by the native stream handlers does.
func forEachSSEData(body io.Reader, fn func(data string) error) error {
	// Share the relay scanner configuration with the streaming handlers: a
	// chunk with heavy annotations easily exceeds the 64KiB default token.
	scanner := NewStreamScanner(body)

	for scanner.Scan() {
		line := scanner.Text()
		payload, ok := strings.CutPrefix(line, "data:")
		if !ok {
			continue
		}
		payload = strings.TrimSpace(payload)
		if payload == "" || payload == "[DONE]" {
			continue
		}
		if err := fn(payload); err != nil {
			return err
		}
	}
	if err := scanner.Err(); err != nil {
		return err
	}
	return nil
}

func sortInts(values []int) {
	for i := 1; i < len(values); i++ {
		for j := i; j > 0 && values[j] < values[j-1]; j-- {
			values[j], values[j-1] = values[j-1], values[j]
		}
	}
}
