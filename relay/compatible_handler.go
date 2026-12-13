package relay

import (
	"bytes"
	"fmt"
	"io"
	"net/http"
	"strings"

	"github.com/QuantumNous/new-api/common"
	"github.com/QuantumNous/new-api/constant"
	"github.com/QuantumNous/new-api/logger"
	"github.com/QuantumNous/new-api/relay/channel"
	relaycommon "github.com/QuantumNous/new-api/relay/common"
	relayconstant "github.com/QuantumNous/new-api/relay/constant"
	"github.com/QuantumNous/new-api/relay/helper"
	"github.com/QuantumNous/new-api/relay/requestplugin"
	"github.com/QuantumNous/new-api/relaykit/dto"
	"github.com/QuantumNous/new-api/relaykit/types"
	"github.com/QuantumNous/new-api/service"
	"github.com/QuantumNous/new-api/setting/model_setting"
	"github.com/QuantumNous/new-api/setting/ratio_setting"
	"github.com/samber/lo"

	"github.com/gin-gonic/gin"
)

func TextHelper(c *gin.Context, info *relaycommon.RelayInfo) (newAPIError *types.NewAPIError) {
	info.InitChannelMeta(c)

	textReq, ok := info.Request.(*dto.GeneralOpenAIRequest)
	if !ok {
		return types.NewErrorWithStatusCode(fmt.Errorf("invalid request type, expected dto.GeneralOpenAIRequest, got %T", info.Request), types.ErrorCodeInvalidRequest, http.StatusBadRequest, types.ErrOptionWithSkipRetry())
	}

	request, err := common.DeepCopy(textReq)
	if err != nil {
		return types.NewError(fmt.Errorf("failed to copy request to GeneralOpenAIRequest: %w", err), types.ErrorCodeInvalidRequest, types.ErrOptionWithSkipRetry())
	}

	if request.WebSearchOptions != nil {
		c.Set("chat_completion_web_search_context_size", request.WebSearchOptions.SearchContextSize)
	}

	err = helper.ModelMappedHelper(c, info, request)
	if err != nil {
		return types.NewError(err, types.ErrorCodeChannelModelMappedError, types.ErrOptionWithSkipRetry())
	}
	if err := helper.ApplyReasoningModelSuffix(c, info, request); err != nil {
		return newConvertRequestFailedError(c, info, err)
	}

	includeUsage := true
	// 判断用户是否需要返回使用情况
	if request.StreamOptions != nil {
		includeUsage = request.StreamOptions.IncludeUsage
	}

	// 如果不支持StreamOptions，将StreamOptions设置为nil
	if !info.SupportStreamOptions || !lo.FromPtrOr(request.Stream, false) {
		request.StreamOptions = nil
	} else {
		// 如果支持StreamOptions，且请求中没有设置StreamOptions，根据配置文件设置StreamOptions
		if constant.ForceStreamOption {
			request.StreamOptions = &dto.StreamOptions{
				IncludeUsage: true,
			}
		}
	}

	info.ShouldIncludeUsage = includeUsage

	adaptor := GetAdaptor(info.ApiType)
	if adaptor == nil {
		return types.NewError(fmt.Errorf("invalid api type: %d", info.ApiType), types.ErrorCodeInvalidApiType, types.ErrOptionWithSkipRetry())
	}
	adaptor.Init(info)

	passThroughGlobal := model_setting.GetGlobalSettings().PassThroughRequestEnabled
	if info.RelayMode == relayconstant.RelayModeChatCompletions &&
		!passThroughGlobal &&
		!info.ChannelSetting.PassThroughBodyEnabled &&
		service.ShouldChatCompletionsUseResponsesGlobal(info.ChannelId, info.ChannelType, info.OriginModelName) {
		applySystemPromptIfNeeded(c, info, request)
		usage, newApiErr := textRequestViaResponses(c, info, adaptor, request)
		if newApiErr != nil {
			return newApiErr
		}

		var containAudioTokens = usage.CompletionTokenDetails.AudioTokens > 0 || usage.PromptTokensDetails.AudioTokens > 0
		var containsAudioRatios = ratio_setting.ContainsAudioRatio(info.OriginModelName) || ratio_setting.ContainsAudioCompletionRatio(info.OriginModelName)

		if containAudioTokens && containsAudioRatios {
			service.PostAudioConsumeQuota(c, info, usage, nil)
		} else {
			service.PostTextConsumeQuota(c, info, usage, nil)
		}
		return nil
	}

	var requestBody io.Reader

	if passThroughGlobal || info.ChannelSetting.PassThroughBodyEnabled {
		storage, err := common.GetBodyStorage(c)
		if err != nil {
			return types.NewErrorWithStatusCode(err, types.ErrorCodeReadRequestBodyFailed, http.StatusBadRequest, types.ErrOptionWithSkipRetry())
		}
		if newAPIError = requestplugin.PassThrough(c, info, storage); newAPIError != nil {
			return newAPIError
		}
		if common.DebugEnabled {
			if debugBytes, bErr := storage.Bytes(); bErr == nil {
				logger.LogDebug(c, "requestBody: %s", debugBytes)
			}
		}
		requestBody = common.NewReplayableBodyReader(storage)
	} else {
		convertedRequest, err := adaptor.ConvertOpenAIRequest(c, info, request)
		if err != nil {
			return newConvertRequestFailedError(c, info, err)
		}
		relaycommon.AppendRequestConversionFromRequest(info, convertedRequest)

		if req, ok := convertedRequest.(*dto.GeneralOpenAIRequest); ok {
			applySystemPromptIfNeeded(c, info, req)
		}

		jsonData, err := common.Marshal(convertedRequest)
		if err != nil {
			return types.NewError(err, types.ErrorCodeJsonMarshalFailed, types.ErrOptionWithSkipRetry())
		}

		// remove disabled fields for OpenAI API
		jsonData, err = relaycommon.RemoveDisabledFields(jsonData, info.ChannelOtherSettings, info.ChannelSetting.PassThroughBodyEnabled)
		if err != nil {
			return types.NewError(err, types.ErrorCodeConvertRequestFailed, types.ErrOptionWithSkipRetry())
		}

		if jsonData, newAPIError = requestplugin.Outbound(c, info, jsonData); newAPIError != nil {
			return newAPIError
		}
		// apply param override
		if len(info.ParamOverride) > 0 {
			jsonData, err = relaycommon.ApplyParamOverrideWithRelayInfo(jsonData, info)
			if err != nil {
				return newAPIErrorFromParamOverride(err)
			}
		}
		if newAPIError = requestplugin.Egress(c, info, jsonData); newAPIError != nil {
			return newAPIError
		}

		// Archive the prompt the caller sent before any compatibility rewrite, so
		// the dump records what the client asked for rather than what the gateway
		// decided to send. Runs only when an operator turned the dump on.
		helper.DumpRequest(c, info, jsonData)

		// Compatibility rewrite: ask the upstream for SSE and fold the chunks
		// back into the JSON body the client asked for. Must run after the
		// plugin hooks (they may set `stream` themselves) and before the body is
		// wrapped, so the adaptor sees the same bytes that go on the wire.
		// Only adaptors that can fold an event stream back say yes; for the
		// rest the rewrite would hand them a body they cannot serve.
		// The gate lives inside the adaptor: only it knows how to reassemble its
		// own event vocabulary, and a handler-level pre-check would be a second
		// place to keep in sync. Ask once and let the adaptor answer.
		if forcer, ok := adaptor.(channel.UpstreamStreamForcer); ok && forcer.SupportsUpstreamStreamAggregation() {
			rewritten, changed, forceErr := forcer.ForceUpstreamStream(c, info, jsonData)
			if forceErr != nil {
				logger.LogError(c, common.LogText("failed to rewrite outbound body for forced upstream stream: %s", forceErr.Error()))
			} else if changed {
				jsonData = rewritten
				info.ForceUpstreamStream = true
				logger.LogDebug(c, "forced upstream stream for channel %d, model %s", info.ChannelId, info.GetUpstreamModelName())
			}
		}

		logger.LogDebug(c, "text request body: %s", jsonData)

		body, closer, err := relaycommon.NewOutboundJSONBody(jsonData)
		if err != nil {
			return types.NewError(err, types.ErrorCodeConvertRequestFailed, types.ErrOptionWithSkipRetry())
		}
		defer closer.Close()
		jsonData = nil
		requestBody = body
	}

	var httpResp *http.Response
	resp, err := adaptor.DoRequest(c, info, requestBody)
	if err != nil {
		return types.NewOpenAIError(err, types.ErrorCodeDoRequestFailed, http.StatusInternalServerError)
	}

	statusCodeMappingStr := c.GetString("status_code_mapping")
	// responseBodyForDump holds the JSON document the caller will receive, for
	// the request archive. It stays nil unless an archive is being written.
	var responseBodyForDump []byte

	if resp != nil {
		httpResp = resp.(*http.Response)
		info.IsStream = info.IsStream || strings.HasPrefix(httpResp.Header.Get("Content-Type"), "text/event-stream")
		if httpResp.StatusCode != http.StatusOK {
			newApiErr := service.RelayErrorHandler(c.Request.Context(), httpResp, false)
			// reset status code 重置状态码
			service.ResetStatusCode(newApiErr, statusCodeMappingStr)
			return newApiErr
		}
	}

	// The upstream is streaming only because of the compatibility rewrite; the
	// client is still waiting for one JSON document. Fold the stream here and
	// hand the result to the normal non-stream response path, so model
	// observation, usage post-processing, protocol conversion and billing all
	// keep working unchanged.
	// httpResp stays nil when the adaptor answers without going upstream at
	// all, so the rewrite check has to short-circuit before reading headers.
	if info.ForceUpstreamStream && httpResp != nil &&
		strings.HasPrefix(httpResp.Header.Get("Content-Type"), "text/event-stream") {
		aggregated, streamUsage, aggregateErr := helper.AggregateSSEResponse(c, httpResp, info)
		service.CloseResponseBodyGracefully(httpResp)
		if aggregateErr != nil {
			service.ResetStatusCode(aggregateErr, statusCodeMappingStr)
			return aggregateErr
		}
		httpResp.Body = io.NopCloser(bytes.NewReader(aggregated))
		httpResp.Header.Set("Content-Type", "application/json")
		httpResp.Header.Set("Content-Length", fmt.Sprintf("%d", len(aggregated)))
		httpResp.ContentLength = int64(len(aggregated))
		// Clear the streaming flag so the adaptor picks its non-stream handler.
		info.IsStream = false
		logger.LogDebug(c, "aggregated %d bytes from forced upstream stream, usage present: %t", len(aggregated), streamUsage != nil)
		// Keep the document the archive should hold: the wire format is SSE,
		// which is unreadable as a record of what the caller received.
		responseBodyForDump = aggregated
	}
	// The upstream answered with a single JSON document even though the body
	// asked for SSE. Nothing was folded, so the archive must not claim the
	// upstream streamed: drop the flag rather than leave a rewrite that did not
	// happen in the record.
	if info.ForceUpstreamStream && (httpResp == nil ||
		!strings.HasPrefix(httpResp.Header.Get("Content-Type"), "text/event-stream")) {
		info.ForceUpstreamStream = false
	}

	if responseBodyForDump == nil {
		// Nothing was rewritten: the adaptor will consume the body, so take a
		// copy only when an archive is actually being written.
		responseBodyForDump = helper.PeekResponseBodyForDump(httpResp, info)
	}

	usage, newApiErr := adaptor.DoResponse(c, httpResp, info)
	if newApiErr != nil {
		// reset status code 重置状态码
		service.ResetStatusCode(newApiErr, statusCodeMappingStr)
		return newApiErr
	}

	var containAudioTokens = usage.(*dto.Usage).CompletionTokenDetails.AudioTokens > 0 || usage.(*dto.Usage).PromptTokensDetails.AudioTokens > 0
	var containsAudioRatios = ratio_setting.ContainsAudioRatio(info.OriginModelName) || ratio_setting.ContainsAudioCompletionRatio(info.OriginModelName)

	if containAudioTokens && containsAudioRatios {
		service.PostAudioConsumeQuota(c, info, usage.(*dto.Usage), nil)
	} else {
		service.PostTextConsumeQuota(c, info, usage.(*dto.Usage), nil)
	}
	// `usage` is the billed accounting produced above, so the archive records
	// exactly what the caller was charged. upstreamStream is read from the
	// rewrite flag; IsStream may already have been flipped back to false by the
	// aggregation branch, which is what the client saw, not what we sent.
	helper.DumpResponse(c, info, responseBodyForDump, usage, info.ForceUpstreamStream)
	return nil
}
