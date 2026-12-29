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
	"github.com/QuantumNous/new-api/relay/helper"
	"github.com/QuantumNous/new-api/relay/requestplugin"
	"github.com/QuantumNous/new-api/relaykit/dto"
	"github.com/QuantumNous/new-api/relaykit/types"
	"github.com/QuantumNous/new-api/service"
	"github.com/QuantumNous/new-api/service/signatureswap"
	"github.com/QuantumNous/new-api/setting/model_setting"

	"github.com/gin-gonic/gin"
)

func ClaudeHelper(c *gin.Context, info *relaycommon.RelayInfo) (newAPIError *types.NewAPIError) {

	info.InitChannelMeta(c)

	claudeReq, ok := info.Request.(*dto.ClaudeRequest)

	if !ok {
		return types.NewErrorWithStatusCode(fmt.Errorf("invalid request type, expected *dto.ClaudeRequest, got %T", info.Request), types.ErrorCodeInvalidRequest, http.StatusBadRequest, types.ErrOptionWithSkipRetry())
	}

	request, err := common.DeepCopy(claudeReq)
	if err != nil {
		return types.NewError(fmt.Errorf("failed to copy request to ClaudeRequest: %w", err), types.ErrorCodeInvalidRequest, types.ErrOptionWithSkipRetry())
	}

	signatureswap.Prepare(c, info.ChannelId, info.OriginModelName, info.ChannelSetting.SignatureSwap, info.GetEstimatePromptTokens(), request,
		model_setting.GetGlobalSettings().PassThroughRequestEnabled || info.ChannelSetting.PassThroughBodyEnabled)
	// Start minting now, in parallel with the upstream request, for both stream
	// and non-stream clients: the signature delta then does not have to pause
	// while the mint source answers, and a non-stream response can pick up a
	// ready result at no extra cost.
	signatureswap.StartPrefetch(c)
	signatureswap.RestoreRequest(c, info.ChannelSetting.SignatureSwap, request)

	err = helper.ModelMappedHelper(c, info, request)
	if err != nil {
		return types.NewError(err, types.ErrorCodeChannelModelMappedError, types.ErrOptionWithSkipRetry())
	}
	if err := helper.ApplyReasoningModelSuffix(c, info, request); err != nil {
		return newConvertRequestFailedError(c, info, err)
	}

	adaptor := GetAdaptor(info.ApiType)
	if adaptor == nil {
		return types.NewError(fmt.Errorf("invalid api type: %d", info.ApiType), types.ErrorCodeInvalidApiType, types.ErrOptionWithSkipRetry())
	}
	adaptor.Init(info)

	if info.ChannelSetting.SystemPrompt != "" {
		if request.System == nil {
			request.SetStringSystem(info.ChannelSetting.SystemPrompt)
		} else if info.ChannelSetting.SystemPromptOverride {
			common.SetContextKey(c, constant.ContextKeySystemPromptOverride, true)
			if request.IsStringSystem() {
				existing := strings.TrimSpace(request.GetStringSystem())
				if existing == "" {
					request.SetStringSystem(info.ChannelSetting.SystemPrompt)
				} else {
					request.SetStringSystem(info.ChannelSetting.SystemPrompt + "\n" + existing)
				}
			} else {
				systemContents := request.ParseSystem()
				newSystem := dto.ClaudeMediaMessage{Type: dto.ContentTypeText}
				newSystem.SetText(info.ChannelSetting.SystemPrompt)
				if len(systemContents) == 0 {
					request.System = []dto.ClaudeMediaMessage{newSystem}
				} else {
					request.System = append([]dto.ClaudeMediaMessage{newSystem}, systemContents...)
				}
			}
		}
	}

	if !model_setting.GetGlobalSettings().PassThroughRequestEnabled &&
		!info.ChannelSetting.PassThroughBodyEnabled &&
		service.ShouldChatCompletionsUseResponsesGlobal(info.ChannelId, info.ChannelType, info.OriginModelName) {
		usage, newApiErr := textRequestViaResponses(c, info, adaptor, request)
		if newApiErr != nil {
			return newApiErr
		}

		service.PostTextConsumeQuota(c, info, usage, nil)
		return nil
	}

	var requestBody io.Reader
	if model_setting.GetGlobalSettings().PassThroughRequestEnabled || info.ChannelSetting.PassThroughBodyEnabled {
		storage, err := common.GetBodyStorage(c)
		if err != nil {
			return types.NewErrorWithStatusCode(err, types.ErrorCodeReadRequestBodyFailed, http.StatusBadRequest, types.ErrOptionWithSkipRetry())
		}
		if newAPIError = requestplugin.PassThrough(c, info, storage); newAPIError != nil {
			return newAPIError
		}
		// Passthrough hands the stored bytes to the upstream verbatim, but the
		// force-stream rewrite is about wire shape, not about conversion: the
		// client still gets one JSON document back. Rewrite the stored bytes so
		// the replay reader and the archive both see the body that goes out.
		if body, err := storage.Bytes(); err == nil {
			// Pass-through forwards the stored bytes verbatim, so a restored
			// request DTO never reaches the wire. Restore the caller's swapped
			// signatures inside the raw JSON body instead.
			if restored, changed := signatureswap.RestoreRequestBody(c, info.ChannelSetting.SignatureSwap, body); changed {
				if next, storeErr := common.CreateBodyStorage(restored); storeErr == nil {
					storage.Close()
					storage = next
					body = restored
					c.Set(common.KeyBodyStorage, next)
				} else {
					return types.NewError(storeErr, types.ErrorCodeReadRequestBodyFailed)
				}
			}
			if forcer, ok := adaptor.(channel.UpstreamStreamForcer); ok && forcer.SupportsUpstreamStreamAggregation() {
				if wanted, reason := helper.ExplainForceUpstreamStream(info, body); !wanted {
					logger.LogInfo(c, common.LogText("forced upstream stream declined for channel %d: %s", info.ChannelId, reason))
				} else if rewritten, changed, forceErr := forcer.ForceUpstreamStream(c, info, body); forceErr != nil {
					return newConvertRequestFailedError(c, info, forceErr)
				} else if changed {
					if next, storeErr := common.CreateBodyStorage(rewritten); storeErr != nil {
						return types.NewError(storeErr, types.ErrorCodeReadRequestBodyFailed)
					} else {
						storage.Close()
						storage = next
					}
					info.ForceUpstreamStream = true
					logger.LogInfo(c, common.LogText("forced upstream stream for channel %d (passthrough)", info.ChannelId))
				}
			}
		}
		requestBody = common.NewReplayableBodyReader(storage)
	} else {
		convertedRequest, err := adaptor.ConvertClaudeRequest(c, info, request)
		if err != nil {
			return newConvertRequestFailedError(c, info, err)
		}
		relaycommon.AppendRequestConversionFromRequest(info, convertedRequest)
		jsonData, err := common.Marshal(convertedRequest)
		if err != nil {
			return types.NewError(err, types.ErrorCodeConvertRequestFailed, types.ErrOptionWithSkipRetry())
		}

		// remove disabled fields for Claude API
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

		// Archive the prompt before any compatibility rewrite, so the record
		// holds what the caller sent rather than what the gateway decided to
		// send.
		helper.DumpRequest(c, info, jsonData)

		// Ask upstream for SSE and fold it back afterwards. The adaptor owns
		// the rewrite because it is the only place that knows how to reassemble
		// its own event vocabulary.
		if forcer, ok := adaptor.(channel.UpstreamStreamForcer); ok && forcer.SupportsUpstreamStreamAggregation() {
			rewritten, changed, forceErr := forcer.ForceUpstreamStream(c, info, jsonData)
			if forceErr != nil {
				return newConvertRequestFailedError(c, info, forceErr)
			}
			if changed {
				jsonData = rewritten
				info.ForceUpstreamStream = true
				logger.LogDebug(c, "forced upstream stream for channel %d", info.ChannelId)
			}
		}

		logger.LogDebug(c, "requestBody: %s", jsonData)
		body, closer, err := relaycommon.NewOutboundJSONBody(jsonData)
		if err != nil {
			return types.NewError(err, types.ErrorCodeConvertRequestFailed, types.ErrOptionWithSkipRetry())
		}
		defer closer.Close()
		jsonData = nil
		requestBody = body
	}

	statusCodeMappingStr := c.GetString("status_code_mapping")
	var httpResp *http.Response
	resp, err := adaptor.DoRequest(c, info, requestBody)
	if err != nil {
		return types.NewOpenAIError(err, types.ErrorCodeDoRequestFailed, http.StatusInternalServerError)
	}

	if resp != nil {
		httpResp = resp.(*http.Response)
		info.IsStream = info.IsStream || strings.HasPrefix(httpResp.Header.Get("Content-Type"), "text/event-stream")
		if httpResp.StatusCode != http.StatusOK {
			newAPIError = service.RelayErrorHandler(c.Request.Context(), httpResp, false)
			// reset status code 重置状态码
			service.ResetStatusCode(newAPIError, statusCodeMappingStr)
			return newAPIError
		}
	}

	if info.ForceUpstreamStream && httpResp != nil &&
		!strings.HasPrefix(httpResp.Header.Get("Content-Type"), "text/event-stream") {
		// Upstream answered with JSON despite stream:true, so there is nothing
		// to fold and the flag would wrongly mark the archive as streamed.
		info.ForceUpstreamStream = false
	}
	upstreamStreamed := info.ForceUpstreamStream
	responseBodyForDump := helper.PeekResponseBodyForDump(httpResp, info)
	// A forced stream is SSE, which does not parse as JSON. The archive wants the
	// message the client ended up with, so aggregate a copy before the adaptor
	// consumes the body.
	if upstreamStreamed && responseBodyForDump != nil {
		if aggregated, aggregateErr := helper.AggregateAnthropicStream(bytes.NewReader(responseBodyForDump)); aggregateErr == nil {
			if marshalled, marshalErr := common.Marshal(aggregated); marshalErr == nil {
				responseBodyForDump = marshalled
			}
		}
	}
	usage, newAPIError := adaptor.DoResponse(c, httpResp, info)
	if newAPIError != nil {
		// reset status code 重置状态码
		service.ResetStatusCode(newAPIError, statusCodeMappingStr)
		return newAPIError
	}

	service.PostTextConsumeQuota(c, info, usage.(*dto.Usage), nil)
	// The adaptor may fold an upstream stream into a single JSON body, which flips
	// IsStream. The archive should still record what the wire actually did.
	if upstreamStreamed {
		info.ForceUpstreamStream = true
	}
	helper.DumpResponse(c, info, responseBodyForDump, usage, info.IsStream || upstreamStreamed)
	return nil
}
