package signatureswap

import (
	"time"

	"github.com/QuantumNous/new-api/common"
	"github.com/gin-gonic/gin"
)

// mintWithFallback tries the configured signature sources in priority order
// (weighted random within the same priority), skipping sources that are
// cooling down after failures. It makes at most MaxMintAttempts attempts.
// On total failure it records one failed user request and returns ok=false.
func mintWithFallback(plan *Plan, countRequestFailure bool) (signature string, sourceKey string, ok bool) {
	if plan == nil || plan.Settings == nil || len(plan.Settings.Sources) == 0 {
		return "", "", false
	}
	attempts := settingMaxMintAttempts(plan.Settings)
	if attempts <= 0 {
		attempts = 1
	}
	ordered := orderedSources(plan.Settings.Sources)
	tried := 0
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
			common.SysError(common.LogText("signature swap: channel %d source %s mint failed: %s", plan.ChannelID, key, err.Error()))
			states.recordSourceFailure(plan.ChannelID, key, settingSourceFailureThreshold(plan.Settings), settingSourceCooldownSeconds(plan.Settings))
			continue
		}
		states.recordSourceSuccess(plan.ChannelID, key)
		return sig, key, true
	}
	if countRequestFailure {
		recordSwapFailure(plan)
	}
	return "", "", false
}

// SwapSignature turns the original upstream thinking signature (S1) into a
// signature minted by a configured source (S2). It is called for each
// signature the response contains. When swapping is not eligible, the pool is
// empty or every mint attempt fails, the original signature is returned and
// the request continues untouched.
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

	sig, _, ok := mintWithFallback(plan, true)
	if !ok {
		return original
	}
	recordSwapSuccess(plan)
	saveMapping(plan, sig, original)
	if !plan.promptFromUser {
		maybeRefillPool(plan)
	}
	return sig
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
