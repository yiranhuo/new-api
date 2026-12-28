package signatureswap

import (
	"crypto/sha256"
	"fmt"
	"slices"
	"strings"
	"sync"
	"time"

	"github.com/QuantumNous/new-api/common"
	"github.com/QuantumNous/new-api/constant"
	"github.com/QuantumNous/new-api/model"
	"github.com/QuantumNous/new-api/relaykit/dto"
	"github.com/QuantumNous/new-api/tokenkit"
	"github.com/gin-gonic/gin"
)

// planContextKey stores the per-request SignatureSwap Plan in the gin context.
const planContextKey constant.ContextKey = "signature_swap_plan"

// Plan is the per-request signature-swap state. It is built by Prepare for
// each relay attempt (a retry rebuilds it for the newly selected channel).
type Plan struct {
	ChannelID int
	Model     string
	Settings  *dto.SignatureSwapSettings
	Tier      tierSpec

	// prompt is the single user message the mint request sends when
	// PromptSource is "user": the last user message, prefixed with recent
	// conversation when ContextTokens allows. Empty means mintFromSource falls
	// back to Tier.prompt.
	prompt         string
	promptFromUser bool

	eligible bool
	// swappedAny records that at least one signature in this request was
	// replaced; failureRecorded / successRecorded ensure one circuit-breaker
	// event per user request.
	swappedAny      bool
	successRecorded bool
	failureRecorded bool

	// prefetchCh carries the result of the mint started before the upstream
	// request (see StartPrefetch). nil when no prefetch was started.
	prefetchCh chan prefetchResult
}

// Prepare builds the per-request plan. It is called from ClaudeHelper right
// after the request clone, before model mapping, so requestModel is the model
// name the client asked for. passThrough is accepted for callers that need to
// distinguish wire-level pass-through: in that mode the DTO rewrite does not
// reach the wire, so the handler restores the raw body with RestoreRequestBody
// instead, while response swapping stays the same.
func Prepare(c *gin.Context, channelID int, requestModel string, settings *dto.SignatureSwapSettings, estimateTokens int, request *dto.ClaudeRequest, passThrough bool) {
	if c == nil {
		return
	}
	if settings == nil {
		common.SetContextKey(c, planContextKey, nil)
		return
	}
	plan := &Plan{
		ChannelID: channelID,
		Model:     requestModel,
		Settings:  settings,
	}
	tiers := resolveTiers(settings)
	plan.Tier = resolveTier(tiers, estimateTokensFor(estimateTokens, request, requestModel))

	oversized := false
	if promptSource(settings) == "user" {
		text := lastUserText(request)
		userTokens := tokenkit.Estimate(requestModel, text)
		plan.Tier = resolveTier(tiers, userTokens)
		switch {
		case userTokens > settingMaxUserPromptTokens(settings):
			oversized = true
		case text != "":
			plan.prompt = text
			plan.promptFromUser = true
			plan.prompt, plan.Tier = userPromptText(request, requestModel, text, userTokens, settings, tiers)
		}
	}

	switch {
	case !settings.Enabled:
	case channelID <= 0:
	case !signatureSwapModelAllowed(settings, requestModel):
	case states.isCircuitOpen(channelID):
	case oversized:
	default:
		plan.eligible = true
	}
	common.SetContextKey(c, planContextKey, plan)
}

// promptSource normalizes the configured mint prompt source. Empty means user.
func promptSource(settings *dto.SignatureSwapSettings) string {
	if strings.EqualFold(strings.TrimSpace(settings.PromptSource), "math") {
		return "math"
	}
	return "user"
}

// lastUserText returns the text of the last user message of the request:
// either a plain string or the concatenated text blocks of a block list.
func lastUserText(request *dto.ClaudeRequest) string {
	if request == nil {
		return ""
	}
	for i := len(request.Messages) - 1; i >= 0; i-- {
		if request.Messages[i].Role != "user" {
			continue
		}
		return request.Messages[i].GetStringContent()
	}
	return ""
}

// userPromptText builds the single user message sent to a mint source in user
// mode: as many earlier turns as fit in the context token budget, flattened
// into one text prompt in front of the last user message. Mint sources answer
// a single user message only (a multi-message array is rejected), so the
// conversation is rendered as a transcript. Only whole messages with text
// content are included; a turn that does not fit stops the tail so the context
// stays contiguous. It returns the resolved tier for the combined size.
func userPromptText(request *dto.ClaudeRequest, modelName, text string, userTokens int, settings *dto.SignatureSwapSettings, tiers []tierSpec) (string, tierSpec) {
	budget := settingContextTokens(settings)
	if remaining := settingMaxUserPromptTokens(settings) - userTokens; budget > remaining {
		budget = remaining
	}
	if budget <= 0 || request == nil {
		return text, resolveTier(tiers, userTokens)
	}
	lastUserIndex := -1
	for i := len(request.Messages) - 1; i >= 0; i-- {
		if request.Messages[i].Role == "user" {
			lastUserIndex = i
			break
		}
	}
	context := make([]dto.ClaudeMessage, 0)
	used := 0
	for i := lastUserIndex - 1; i >= 0; i-- {
		content := strings.TrimSpace(request.Messages[i].GetStringContent())
		if content == "" || (request.Messages[i].Role != "user" && request.Messages[i].Role != "assistant") {
			continue
		}
		tokens := tokenkit.Estimate(modelName, content)
		if used+tokens > budget {
			break
		}
		used += tokens
		context = append(context, dto.ClaudeMessage{Role: request.Messages[i].Role, Content: content})
	}
	slices.Reverse(context)
	for len(context) > 0 && context[0].Role != "user" {
		used -= tokenkit.Estimate(modelName, context[0].GetStringContent())
		context = context[1:]
	}
	if len(context) == 0 {
		return text, resolveTier(tiers, userTokens)
	}
	var prompt strings.Builder
	prompt.WriteString("The following is part of an ongoing conversation. Respond to the last user message.")
	for _, message := range context {
		prompt.WriteString("\n\n")
		if message.Role == "user" {
			prompt.WriteString("User: ")
		} else {
			prompt.WriteString("Assistant: ")
		}
		prompt.WriteString(message.GetStringContent())
	}
	prompt.WriteString("\n\nUser: ")
	prompt.WriteString(text)
	return prompt.String(), resolveTier(tiers, userTokens+used)
}

func estimateTokensFor(estimate int, request *dto.ClaudeRequest, modelName string) int {
	if estimate > 0 {
		return estimate
	}
	if request == nil {
		return 0
	}
	encoded, err := common.Marshal(request)
	if err != nil {
		return 0
	}
	return tokenkit.Estimate(modelName, string(encoded))
}

// signatureSwapModelAllowed applies the per-channel model allow-list. With no
// explicit list, only Claude-family model names are swapped (the feature is
// Claude-only).
func signatureSwapModelAllowed(settings *dto.SignatureSwapSettings, modelName string) bool {
	if len(settings.Models) > 0 {
		return modelAllowed(settings.Models, modelName)
	}
	return strings.Contains(strings.ToLower(modelName), "claude")
}

func getPlan(c *gin.Context) *Plan {
	plan, ok := common.GetContextKeyType[*Plan](c, planContextKey)
	if !ok {
		return nil
	}
	return plan
}

func signatureHash(signature string) string {
	sum := sha256.Sum256([]byte(signature))
	return fmt.Sprintf("%x", sum[:])
}

// mappingCache is a tiny process-local read through cache of S2 -> S1 mappings
// so a follow-up turn does not hit the database for the same signature twice.
type cachedMapping struct {
	original  string
	expiresAt int64
}

var mappingCache sync.Map

func lookupOriginalSignature(swapped string) string {
	key := signatureHash(swapped)
	if cached, ok := mappingCache.Load(key); ok {
		entry := cached.(cachedMapping)
		if entry.expiresAt == 0 || entry.expiresAt > time.Now().Unix() {
			return entry.original
		}
		mappingCache.Delete(key)
	}
	original := model.GetSignatureSwapMapping(key)
	if original != "" {
		mappingCache.Store(key, cachedMapping{original: original})
		return original
	}
	return ""
}

func rememberMappingFor(plan *Plan, swapped, original string, expiresAt int64) error {
	key := signatureHash(swapped)
	channelID := 0
	modelName := ""
	if plan != nil {
		channelID = plan.ChannelID
		modelName = plan.Model
	}
	if err := model.SaveSignatureSwapMapping(key, original, channelID, modelName, expiresAt); err != nil {
		common.SysError(common.LogText("signature swap: failed to save signature mapping: %s", err.Error()))
		return err
	}
	mappingCache.Store(key, cachedMapping{original: original, expiresAt: expiresAt})
	return nil
}

// RestoreRequest rewrites client-supplied swapped signatures back to the
// original upstream signature before the request is sent. It runs for every
// Claude request of a channel that has a signature-swap configuration, even
// when swapping is currently disabled or its circuit is open: a conversation
// started while swapping was on must keep working after it is switched off.
func RestoreRequest(c *gin.Context, settings *dto.SignatureSwapSettings, request *dto.ClaudeRequest) {
	if request == nil {
		return
	}
	// A channel without a signature-swap configuration has no swapped
	// signatures to restore, so skip the lookup entirely. A configured channel
	// whose swap is currently disabled still restores: a conversation started
	// while swapping was on must keep working after it is switched off.
	if settings == nil {
		return
	}
	if request.Messages == nil {
		return
	}
	for i := range request.Messages {
		message := &request.Messages[i]
		if message.IsStringContent() {
			continue
		}
		blocks, err := message.ParseContent()
		if err != nil {
			continue
		}
		changed := false
		for j := range blocks {
			block := &blocks[j]
			if block.Type != "thinking" || block.Signature == "" {
				continue
			}
			if original := lookupOriginalSignature(block.Signature); original != "" && original != block.Signature {
				block.Signature = original
				changed = true
			}
		}
		if changed {
			message.SetContent(blocks)
		}
	}
}

// recordSwapSuccess marks the request as a swap success and resets the
// channel's consecutive-failure streak exactly once.
func recordSwapSuccess(plan *Plan) {
	plan.swappedAny = true
	if plan.successRecorded {
		return
	}
	plan.successRecorded = true
	states.recordRequestSuccess(plan.ChannelID)
}

// recordSwapFailure marks one user request as having failed to swap and
// disables further swapping for the rest of that request. Once the circuit
// threshold is reached the channel's swapping pauses for the cooldown period.
func recordSwapFailure(plan *Plan) {
	plan.eligible = false
	if plan.failureRecorded {
		return
	}
	plan.failureRecorded = true
	states.recordRequestFailure(plan.ChannelID, settingCircuitFailureThreshold(plan.Settings), settingCircuitCooldownSeconds(plan.Settings))
}
