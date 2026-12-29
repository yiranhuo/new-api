package dto

import (
	"encoding/json"
	"fmt"
	"strings"
)

// SignatureSwapSettings configures the per-channel Claude thinking-signature
// swap feature. The upstream that serves the channel returns a genuine
// thinking signature (S1); before it reaches the client it is replaced with a
// genuine signature minted by a configured "signature source" channel (S2).
// The S2 -> S1 pair is stored so that when the client sends S2 back in a later
// turn it can be restored to S1 before it reaches the upstream. The upstream
// therefore sees a signature it (or a sibling endpoint) issued, and the client
// sees a fresh genuine signature. No locally fabricated signature is used.
type SignatureSwapSettings struct {
	Enabled bool `json:"enabled,omitempty"`
	// Models limits which requested models are swapped. Empty means every
	// Claude model (the feature never applies to non-Claude models).
	Models []string `json:"models,omitempty"`
	// Sources lists the channels that mint the replacement signature, in
	// priority order (higher Priority first, Weight breaks ties). The first
	// source that answers is used; failures fall through to the next.
	Sources []SignatureSwapSource `json:"sources,omitempty"`
	// Tiers is an ascending difficulty ladder keyed by the estimated input
	// token count. A request is matched against the first tier whose
	// MaxInputTokens is >= the estimate (MaxInputTokens == 0 means "anything").
	// Tiers empty means the built-in three tiers are used.
	Tiers []SignatureSwapTier `json:"tiers,omitempty"`
	// PromptSource selects what the mint request asks the source to think
	// about: "user" (default) sends the last user message of the incoming
	// request, "math" uses the built-in question bank. With "user", minting
	// is skipped when that message exceeds MaxUserPromptTokens.
	PromptSource string `json:"prompt_source,omitempty"`
	// MaxUserPromptTokens bounds the last user message sent to a source when
	// PromptSource is "user". Default 100000. An oversized message falls back
	// to the original signature.
	MaxUserPromptTokens int `json:"max_user_prompt_tokens,omitempty"`
	// ContextTokens bounds how many tokens of the conversation just before
	// the last user message are sent with it (PromptSource "user" only).
	// Default 2048. Zero uses the default.
	ContextTokens int `json:"context_tokens,omitempty"`
	// MappingTTLSeconds is how long the S2 -> S1 mapping is kept. Default 7d.
	MappingTTLSeconds int `json:"mapping_ttl_seconds,omitempty"`
	// PoolSize is the number of pre-minted signatures kept ready per tier.
	PoolSize int `json:"pool_size,omitempty"`
	// PoolTTLSeconds is how long a pooled signature may wait for a request.
	PoolTTLSeconds int `json:"pool_ttl_seconds,omitempty"`
	// MaxMintAttempts is how many signature-source attempts one request may
	// make before falling back to the original signature. Default 2.
	MaxMintAttempts int `json:"max_mint_attempts,omitempty"`
	// MintTimeoutSeconds bounds a single mint request. Default 20s.
	MintTimeoutSeconds int `json:"mint_timeout_seconds,omitempty"`
	// PrefetchWaitMS is the longest a streaming signature delta waits for
	// the already-started mint prefetch before falling back to the original
	// signature. SSE ping events are sent while waiting. Default 10000ms.
	PrefetchWaitMS int `json:"prefetch_wait_ms,omitempty"`
	// SourceFailureThreshold consecutive failures disable one source for
	// SourceCooldownSeconds. Default 2 failures, 60s cooldown.
	SourceFailureThreshold int `json:"source_failure_threshold,omitempty"`
	SourceCooldownSeconds  int `json:"source_cooldown_seconds,omitempty"`
	// CircuitFailureThreshold consecutive user requests that could not be
	// swapped disable swapping for this channel for CircuitCooldownSeconds.
	// Default 3 requests, 60s cooldown.
	CircuitFailureThreshold int `json:"circuit_failure_threshold,omitempty"`
	CircuitCooldownSeconds  int `json:"circuit_cooldown_seconds,omitempty"`
}

// SignatureSwapSource is one signature-source channel candidate.
type SignatureSwapSource struct {
	// ChannelID references an existing New API channel record whose base URL
	// and key are used to call the Claude Messages API directly.
	ChannelID int `json:"channel_id"`
	// Model is the model used for minting. Empty means the requested model.
	Model string `json:"model,omitempty"`
	// Priority is higher-is-first (same convention as a channel's priority).
	Priority int `json:"priority,omitempty"`
	Weight   int `json:"weight,omitempty"`
	// MaxTokens overrides the per-tier max_tokens for this source.
	MaxTokens int `json:"max_tokens,omitempty"`
	// Thinking overrides the thinking object sent when minting. Empty means
	// {"type":"adaptive"}.
	Thinking json.RawMessage `json:"thinking,omitempty"`
}

// SignatureSwapTier is one rung of the difficulty ladder.
type SignatureSwapTier struct {
	// MaxInputTokens is the estimated-input-token upper bound of this tier.
	// Zero means no upper bound (it must be the last tier).
	MaxInputTokens int `json:"max_input_tokens,omitempty"`
	// MaxTokens is the max_tokens sent on the mint request for this tier.
	MaxTokens int `json:"max_tokens,omitempty"`
	// Prompt optionally pins a fixed mint prompt. Empty uses the built-in
	// question bank for this tier.
	Prompt string `json:"prompt,omitempty"`
}

// Validate checks the signature-swap configuration. It is called from
// ChannelSettings validation so a malformed setting is rejected at save time.
func (s *SignatureSwapSettings) Validate() error {
	if s == nil {
		return nil
	}
	if s.MappingTTLSeconds < 0 {
		return fmt.Errorf("signature_swap: mapping_ttl_seconds must be >= 0")
	}
	if s.PoolSize < 0 || s.PoolSize > 128 {
		return fmt.Errorf("signature_swap: pool_size must be between 0 and 128")
	}
	if s.PoolTTLSeconds < 0 {
		return fmt.Errorf("signature_swap: pool_ttl_seconds must be >= 0")
	}
	if s.MaxMintAttempts < 0 {
		return fmt.Errorf("signature_swap: max_mint_attempts must be >= 0")
	}
	if s.MintTimeoutSeconds < 0 {
		return fmt.Errorf("signature_swap: mint_timeout_seconds must be >= 0")
	}
	if s.PrefetchWaitMS < 0 {
		return fmt.Errorf("signature_swap: prefetch_wait_ms must be >= 0")
	}
	switch strings.ToLower(strings.TrimSpace(s.PromptSource)) {
	case "", "math", "user":
	default:
		return fmt.Errorf("signature_swap: prompt_source must be \"math\" or \"user\"")
	}
	if s.MaxUserPromptTokens < 0 {
		return fmt.Errorf("signature_swap: max_user_prompt_tokens must be >= 0")
	}
	if s.ContextTokens < 0 {
		return fmt.Errorf("signature_swap: context_tokens must be >= 0")
	}
	if s.SourceFailureThreshold < 0 || s.SourceCooldownSeconds < 0 {
		return fmt.Errorf("signature_swap: source_failure_threshold/source_cooldown_seconds must be >= 0")
	}
	if s.CircuitFailureThreshold < 0 || s.CircuitCooldownSeconds < 0 {
		return fmt.Errorf("signature_swap: circuit_failure_threshold/circuit_cooldown_seconds must be >= 0")
	}
	seenModels := map[string]bool{}
	for _, m := range s.Models {
		m = strings.TrimSpace(m)
		if m == "" {
			return fmt.Errorf("signature_swap: models must not contain an empty entry")
		}
		if seenModels[strings.ToLower(m)] {
			return fmt.Errorf("signature_swap: duplicate model %q", m)
		}
		seenModels[strings.ToLower(m)] = true
	}
	if s.Enabled && len(s.Sources) == 0 {
		return fmt.Errorf("signature_swap: at least one source channel is required when enabled")
	}
	for i, src := range s.Sources {
		if src.ChannelID <= 0 {
			return fmt.Errorf("signature_swap: sources[%d].channel_id must be > 0", i)
		}
		if src.MaxTokens < 0 {
			return fmt.Errorf("signature_swap: sources[%d].max_tokens must be >= 0", i)
		}
		if len(src.Thinking) > 0 && !json.Valid(src.Thinking) {
			return fmt.Errorf("signature_swap: sources[%d].thinking is not valid JSON", i)
		}
	}
	for i, tier := range s.Tiers {
		if tier.MaxInputTokens < 0 {
			return fmt.Errorf("signature_swap: tiers[%d].max_input_tokens must be >= 0", i)
		}
		if tier.MaxTokens < 0 {
			return fmt.Errorf("signature_swap: tiers[%d].max_tokens must be >= 0", i)
		}
	}
	return nil
}

// ValidateSignatureSwap validates the signature-swap section of the channel
// settings (nil-safe).
func (s *ChannelSettings) ValidateSignatureSwap() error {
	if s == nil {
		return nil
	}
	return s.SignatureSwap.Validate()
}
