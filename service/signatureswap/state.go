package signatureswap

import (
	"sync"
	"time"

	"github.com/QuantumNous/new-api/relaykit/dto"
)

// circuitState holds the in-process circuit-breaker counters for one channel.
// It is intentionally process-local: a restart resets it, which is the safe
// direction (swapping is an optimisation; the original signature is always a
// valid fallback).
type circuitState struct {
	mu sync.Mutex
	// consecutive requests whose swap did not happen because minting failed.
	consecutiveFailedRequests int
	openUntil                 int64
	// per source channel id and source model: consecutive failures and the
	// time until which this source is skipped.
	sourceFailures map[string]int
	sourceUntil    map[string]int64
}

type stateStore struct {
	mu      sync.Mutex
	circuit map[int]*circuitState // keyed by the main (swapped) channel id
}

var states = &stateStore{circuit: map[int]*circuitState{}}

func (s *stateStore) get(channelID int) *circuitState {
	s.mu.Lock()
	defer s.mu.Unlock()
	state, ok := s.circuit[channelID]
	if !ok {
		state = &circuitState{
			sourceFailures: map[string]int{},
			sourceUntil:    map[string]int64{},
		}
		s.circuit[channelID] = state
	}
	return state
}

func sourceKey(channelID int, model string) string {
	return model
}

// isCircuitOpen reports whether swapping for this channel is currently paused.
func (s *stateStore) isCircuitOpen(channelID int) bool {
	state := s.get(channelID)
	state.mu.Lock()
	defer state.mu.Unlock()
	if state.openUntil == 0 {
		return false
	}
	if time.Now().Unix() < state.openUntil {
		return true
	}
	state.openUntil = 0
	state.consecutiveFailedRequests = 0
	return false
}

// sourceAvailable reports whether a specific source may be tried now.
func (s *stateStore) sourceAvailable(channelID int, key string) bool {
	state := s.get(channelID)
	state.mu.Lock()
	defer state.mu.Unlock()
	until, ok := state.sourceUntil[key]
	if !ok || until == 0 {
		return true
	}
	if time.Now().Unix() < until {
		return false
	}
	delete(state.sourceUntil, key)
	delete(state.sourceFailures, key)
	return true
}

// recordSourceFailure bumps the source failure counter and cools the source
// down once it reaches the configured threshold. Returns true when the
// failure was counted.
func (s *stateStore) recordSourceFailure(channelID int, key string, threshold, cooldownSeconds int) {
	state := s.get(channelID)
	state.mu.Lock()
	defer state.mu.Unlock()
	state.sourceFailures[key]++
	if state.sourceFailures[key] >= max(1, threshold) {
		state.sourceUntil[key] = time.Now().Unix() + int64(max(1, cooldownSeconds))
		state.sourceFailures[key] = 0
	}
}

// recordSourceSuccess clears the per-source failure streak.
func (s *stateStore) recordSourceSuccess(channelID int, key string) {
	state := s.get(channelID)
	state.mu.Lock()
	defer state.mu.Unlock()
	delete(state.sourceFailures, key)
	delete(state.sourceUntil, key)
}

// recordRequestFailure counts one user request that could not be swapped.
// Once the threshold is reached the channel's circuit opens for cooldown.
func (s *stateStore) recordRequestFailure(channelID int, threshold, cooldownSeconds int) {
	state := s.get(channelID)
	state.mu.Lock()
	defer state.mu.Unlock()
	state.consecutiveFailedRequests++
	if state.consecutiveFailedRequests >= max(1, threshold) {
		state.openUntil = time.Now().Unix() + int64(max(1, cooldownSeconds))
		state.consecutiveFailedRequests = 0
	}
}

// recordRequestSuccess resets the consecutive-request failure streak.
func (s *stateStore) recordRequestSuccess(channelID int) {
	state := s.get(channelID)
	state.mu.Lock()
	defer state.mu.Unlock()
	state.consecutiveFailedRequests = 0
}

// resetStates clears all circuit state (used by tests).
func resetStates() {
	states = &stateStore{circuit: map[int]*circuitState{}}
}

// ApplyDefaultsToSettings is a small helper for callers that want the
// effective numbers without duplicating default resolution.
func ApplyDefaultsToSettings(s *dto.SignatureSwapSettings) *dto.SignatureSwapSettings {
	if s == nil {
		return nil
	}
	out := *s
	if out.MappingTTLSeconds == 0 {
		out.MappingTTLSeconds = defaultMappingTTLSeconds
	}
	if out.MaxMintAttempts == 0 {
		out.MaxMintAttempts = defaultMaxMintAttempts
	}
	if out.MintTimeoutSeconds == 0 {
		out.MintTimeoutSeconds = defaultMintTimeoutSeconds
	}
	if out.SourceFailureThreshold == 0 {
		out.SourceFailureThreshold = defaultSourceFailureThreshold
	}
	if out.SourceCooldownSeconds == 0 {
		out.SourceCooldownSeconds = defaultSourceCooldownSeconds
	}
	if out.CircuitFailureThreshold == 0 {
		out.CircuitFailureThreshold = defaultCircuitFailureThreshold
	}
	if out.CircuitCooldownSeconds == 0 {
		out.CircuitCooldownSeconds = defaultCircuitCooldownSeconds
	}
	if out.PoolTTLSeconds == 0 {
		out.PoolTTLSeconds = defaultPoolTTLSeconds
	}
	return &out
}
