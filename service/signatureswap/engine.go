package signatureswap

import (
	"errors"
	"time"

	"github.com/QuantumNous/new-api/common"
	"github.com/QuantumNous/new-api/constant"
	"github.com/gin-gonic/gin"
)

// mintOutcome is the result of one mint attempt batch.
type mintOutcome int

const (
	// mintFailed means every attempted source failed for a real reason
	// (network, HTTP error, timeout, invalid response).
	mintFailed mintOutcome = iota
	mintSucceeded
	// mintNoSignature means at least one source answered successfully but did
	// not produce a thinking signature (short prompts on some sources), and no
	// source produced one. This is not treated as a source failure.
	mintNoSignature
)

// prefetchPingInterval is how often an SSE ping is written while a signature
// delta waits for an in-flight mint prefetch, so the connection never looks
// stalled to the client.
const prefetchPingInterval = 2 * time.Second

// prefetchResult is the outcome of the background mint started by
// StartPrefetch.
type prefetchResult struct {
	signature string
	outcome   mintOutcome
}

// mintWithFallback tries the configured signature sources in priority order
// (weighted random within the same priority), skipping sources that are
// cooling down after failures. It makes at most MaxMintAttempts attempts.
// On total failure it records one failed user request; a source that answered
// without any signature is not a failure.
func mintWithFallback(plan *Plan, countRequestFailure bool) (signature string, sourceKey string, outcome mintOutcome) {
	if plan == nil || plan.Settings == nil || len(plan.Settings.Sources) == 0 {
		return "", "", mintFailed
	}
	attempts := settingMaxMintAttempts(plan.Settings)
	if attempts <= 0 {
		attempts = 1
	}
	ordered := orderedSources(plan.Settings.Sources)
	tried := 0
	sawNoSignature := false
	for _, idx := range ordered {
		if tried >= attempts {
			break
		}
		source := plan.Settings.Sources[idx]
		key := sourceStateKey(source, plan.Model)
		if !states.sourceAvailable(plan.ChannelID, key) {
			continue
		}
		tried++
		sig, err := mintFromSource(plan, source)
		if err != nil {
			if errors.Is(err, errNoSignatureInMintResponse) {
				states.recordSourceSuccess(plan.ChannelID, key)
				sawNoSignature = true
				continue
			}
			common.SysError(common.LogText("signature swap: channel %d source %s mint failed: %s", plan.ChannelID, key, err.Error()))
			states.recordSourceFailure(plan.ChannelID, key, settingSourceFailureThreshold(plan.Settings), settingSourceCooldownSeconds(plan.Settings))
			continue
		}
		states.recordSourceSuccess(plan.ChannelID, key)
		return sig, key, mintSucceeded
	}
	if sawNoSignature {
		return "", "", mintNoSignature
	}
	if countRequestFailure {
		recordSwapFailure(plan)
	}
	return "", "", mintFailed
}

// SwapOutcome is the decision for one upstream thinking signature after the
// swap attempt.
type SwapOutcome int

const (
	// SwapOutcomeOriginal keeps the original upstream signature.
	SwapOutcomeOriginal SwapOutcome = iota
	// SwapOutcomeSwapped replaced the signature with one minted by a source.
	SwapOutcomeSwapped
	// SwapOutcomeDropThinking means the source produced no signature for a
	// user-prompt mint (short prompt): the thinking block must be removed so
	// the response looks like the source's own answer would.
	SwapOutcomeDropThinking
)

// SwapSignature turns the original upstream thinking signature (S1) into a
// signature minted by a configured source (S2). It is called for each
// signature the response contains. When swapping is not eligible, the pool is
// empty or every mint attempt fails, the original signature is returned and
// the request continues untouched.
func SwapSignature(c *gin.Context, original string) string {
	signature, _ := SwapSignatureOutcome(c, original)
	return signature
}

// SwapSignatureOutcome swaps one signature and reports what the response should
// do with its thinking block. It returns SwapOutcomeDropThinking only for a
// user-prompt mint whose source answered without producing any thinking
// signature: the thinking block is then removed so the reply looks like the
// source's own answer. Other outcomes keep or replace the original signature.
func SwapSignatureOutcome(c *gin.Context, original string) (string, SwapOutcome) {
	plan := getPlan(c)
	if plan == nil || !plan.eligible || original == "" {
		return original, SwapOutcomeOriginal
	}

	if !plan.promptFromUser {
		if sig, ok := takeFromPool(plan); ok {
			recordSwapSuccess(plan)
			saveMapping(plan, sig, original)
			maybeRefillPool(plan)
			return sig, SwapOutcomeSwapped
		}
	}

	var sig string
	var outcome mintOutcome
	if plan.prefetchCh != nil {
		result, ok := waitForPrefetch(c, plan)
		if !ok {
			return original, SwapOutcomeOriginal
		}
		plan.prefetchCh = nil
		sig, outcome = result.signature, result.outcome
		if outcome == mintFailed {
			recordSwapFailure(plan)
		}
	} else {
		sig, _, outcome = mintWithFallback(plan, true)
	}
	switch outcome {
	case mintSucceeded:
		recordSwapSuccess(plan)
		saveMapping(plan, sig, original)
		if !plan.promptFromUser {
			maybeRefillPool(plan)
		}
		return sig, SwapOutcomeSwapped
	case mintNoSignature:
		if plan.promptFromUser {
			return original, SwapOutcomeDropThinking
		}
	}
	return original, SwapOutcomeOriginal
}

// ShouldDropThinkingOnMissingSignature reports whether this request's swap is
// active for a user-prompt mint. Only then does a source that answers without
// any thinking signature remove the upstream thinking block from the reply.
func ShouldDropThinkingOnMissingSignature(c *gin.Context) bool {
	plan := getPlan(c)
	return plan != nil && plan.eligible && plan.promptFromUser
}

// waitForPrefetch waits up to the configured budget for the in-flight mint
// result. While waiting it writes an SSE ping event every prefetchPingInterval
// so the client's stream keeps seeing traffic; a non-stream client gets a
// single JSON document, so no ping is written for it. It reports false when
// the budget runs out or the client disconnects; the caller then falls back to
// the original signature.
func waitForPrefetch(c *gin.Context, plan *Plan) (prefetchResult, bool) {
	stream := common.GetContextKeyBool(c, constant.ContextKeyIsStream)
	wait := time.Duration(settingPrefetchWaitMS(plan.Settings)) * time.Millisecond
	deadline := time.NewTimer(wait)
	defer deadline.Stop()
	ping := time.NewTicker(prefetchPingInterval)
	defer ping.Stop()
	select {
	case result := <-plan.prefetchCh:
		return result, true
	default:
	}
	if stream {
		writePrefetchPing(c)
	}
	var requestDone <-chan struct{}
	if c.Request != nil {
		requestDone = c.Request.Context().Done()
	}
	for {
		select {
		case result := <-plan.prefetchCh:
			return result, true
		case <-ping.C:
			if stream {
				writePrefetchPing(c)
			}
		case <-deadline.C:
			return prefetchResult{}, false
		case <-requestDone:
			return prefetchResult{}, false
		}
	}
}

// writePrefetchPing writes an Anthropic ping SSE event to the client. The
// stream scanner's data handler holds the stream write lock while calling
// SwapSignature, so this write cannot interleave with a relay event.
func writePrefetchPing(c *gin.Context) {
	if c == nil || c.Writer == nil || c.Request == nil || c.Request.Context().Err() != nil {
		return
	}
	c.Render(-1, common.CustomEvent{Data: "event: ping\n"})
	c.Render(-1, common.CustomEvent{Data: `data: {"type":"ping"}`})
	c.Writer.Flush()
}

// StartPrefetch starts minting a signature in the background as soon as the
// request is prepared, so the signature delta does not have to block the SSE
// stream (or the non-stream response) while the mint source answers. Only
// user-prompt plans prefetch: math plans take signatures from the shared pool.
func StartPrefetch(c *gin.Context) {
	if c == nil {
		return
	}
	plan := getPlan(c)
	if plan == nil || !plan.eligible || !plan.promptFromUser || plan.prefetchCh != nil {
		return
	}
	ch := make(chan prefetchResult, 1)
	plan.prefetchCh = ch
	go func() {
		// Failures are counted when the result is consumed, like the
		// synchronous path. A prefetch whose signature delta never arrives
		// must not open the circuit.
		signature, _, outcome := mintWithFallback(plan, false)
		ch <- prefetchResult{signature: signature, outcome: outcome}
	}()
}

func saveMapping(plan *Plan, swapped, original string) {
	ttl := settingMappingTTLSeconds(plan.Settings)
	expiresAt := time.Now().Unix() + int64(ttl)
	if err := rememberMappingFor(plan, swapped, original, expiresAt); err != nil {
		// The response can still be swapped even if accepting it back later
		// will not restore: an unknown signature may still be accepted by an
		// upstream that does not bind signatures to requests. Log, don't fail
		// the user's request.
		return
	}
}
