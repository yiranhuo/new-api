package signatureswap

import (
	"errors"
	"time"

	"github.com/QuantumNous/new-api/common"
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

// prefetchWait is the longest a signature delta waits for an in-flight
// prefetch before falling back to the original signature. Prefetch starts
// when the request is prepared, so the result is usually ready by the time
// the upstream emits a signature; the cap keeps a slow source from stalling
// the SSE stream.
const prefetchWait = 300 * time.Millisecond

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

// SwapSignature turns the original upstream thinking signature (S1) into a
// signature minted by a configured source (S2). It is called for each
// signature the response contains. When swapping is not eligible, the pool is
// empty or every mint attempt fails, the original signature is returned and
// the request continues untouched.
//
// A source that answers without a thinking signature is not a failure, but it
// must not change the response either: the upstream thinking block and its
// original signature stay exactly as received (keeps the swapped group
// indistinguishable from a direct upstream call).
func SwapSignature(c *gin.Context, original string) string {
	plan := getPlan(c)
	if plan == nil || !plan.eligible || original == "" {
		return original
	}

	if !plan.promptFromUser {
		if sig, ok := takeFromPool(plan); ok {
			recordSwapSuccess(plan)
			saveMapping(plan, sig, original)
			maybeRefillPool(plan)
			return sig
		}
	}

	var sig string
	var outcome mintOutcome
	if plan.prefetchCh != nil {
		select {
		case result := <-plan.prefetchCh:
			plan.prefetchCh = nil
			sig, outcome = result.signature, result.outcome
			if outcome == mintFailed {
				recordSwapFailure(plan)
			}
		case <-time.After(prefetchWait):
			return original
		}
	} else {
		sig, _, outcome = mintWithFallback(plan, true)
	}
	if outcome != mintSucceeded {
		return original
	}
	recordSwapSuccess(plan)
	saveMapping(plan, sig, original)
	if !plan.promptFromUser {
		maybeRefillPool(plan)
	}
	return sig
}

// StartPrefetch starts minting a signature in the background as soon as the
// request is prepared, so the signature delta does not have to block the SSE
// stream while the mint source answers. Only user-prompt plans prefetch: math
// plans take signatures from the shared pool.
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
