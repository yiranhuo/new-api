package signatureswap

import (
	"cmp"
	"math"
	"slices"
	"strings"

	"github.com/QuantumNous/new-api/common"
	"github.com/QuantumNous/new-api/relaykit/dto"
)

const (
	defaultMappingTTLSeconds       = 7 * 24 * 3600
	defaultMaxMintAttempts         = 2
	defaultMintTimeoutSeconds      = 20
	defaultSourceFailureThreshold  = 2
	defaultSourceCooldownSeconds   = 60
	defaultCircuitFailureThreshold = 3
	defaultCircuitCooldownSeconds  = 60
	defaultPoolSize                = 0
	defaultPoolTTLSeconds          = 900
	defaultMaxUserPromptTokens     = 100000
	defaultContextTokens           = 2048
	defaultPrefetchWaitMS          = 10000
)

// tierSpec is the resolved form of a SignatureSwapTier: the token bound, the
// mint max_tokens and the prompt to use for this tier.
type tierSpec struct {
	maxInputTokens int
	maxTokens      int
	prompt         string
}

// tierBound turns "0 means unlimited" into a sortable bound.
func tierBound(v int) int {
	if v <= 0 {
		return math.MaxInt
	}
	return v
}

// resolveTiers returns the configured tiers (or the built-in ladder) sorted
// ascending by their input-token bound, with the unlimited tier last.
func resolveTiers(s *dto.SignatureSwapSettings) []tierSpec {
	tiers := s.Tiers
	if len(tiers) == 0 {
		tiers = []dto.SignatureSwapTier{
			{MaxInputTokens: 1024, MaxTokens: builtinMaxTokens[1024]},
			{MaxInputTokens: 8192, MaxTokens: builtinMaxTokens[8192]},
			{MaxInputTokens: 0, MaxTokens: builtinMaxTokens[0]},
		}
	}
	out := make([]tierSpec, 0, len(tiers))
	for _, tier := range tiers {
		maxTokens := tier.MaxTokens
		if maxTokens <= 0 {
			if v, ok := builtinMaxTokens[tier.MaxInputTokens]; ok && tier.MaxInputTokens > 0 {
				maxTokens = v
			} else if tier.MaxInputTokens <= 0 {
				maxTokens = builtinMaxTokens[0]
			} else {
				maxTokens = 1600
			}
		}
		prompt := strings.TrimSpace(tier.Prompt)
		if prompt == "" {
			prompt = pickBuiltinPrompt(tier.MaxInputTokens)
		}
		out = append(out, tierSpec{
			maxInputTokens: tier.MaxInputTokens,
			maxTokens:      maxTokens,
			prompt:         prompt,
		})
	}
	slices.SortStableFunc(out, func(a, b tierSpec) int {
		return cmp.Compare(tierBound(a.maxInputTokens), tierBound(b.maxInputTokens))
	})
	return out
}

func pickBuiltinPrompt(bound int) string {
	prompts := builtinPrompts[bound]
	if len(prompts) == 0 {
		prompts = builtinPrompts[0]
	}
	if len(prompts) == 0 {
		return ""
	}
	return prompts[common.GetRandomInt(len(prompts))]
}

// resolveTier picks the first tier whose input bound covers the estimate.
func resolveTier(tiers []tierSpec, estimate int) tierSpec {
	for _, tier := range tiers {
		if tier.maxInputTokens <= 0 || estimate <= tier.maxInputTokens {
			return tier
		}
	}
	return tiers[len(tiers)-1]
}

// orderedSources returns the source indexes in trial order: higher Priority
// first; inside an equal-priority group, Weight decides the order by weighted
// random sampling (higher weight is more likely to be tried first).
func orderedSources(sources []dto.SignatureSwapSource) []int {
	indexes := make([]int, len(sources))
	for i := range indexes {
		indexes[i] = i
	}
	slices.SortStableFunc(indexes, func(a, b int) int {
		return cmp.Compare(sources[b].Priority, sources[a].Priority)
	})
	start := 0
	for start < len(indexes) {
		end := start + 1
		for end < len(indexes) && sources[indexes[end]].Priority == sources[indexes[start]].Priority {
			end++
		}
		shuffleByWeight(indexes[start:end], sources)
		start = end
	}
	return indexes
}

// shuffleByWeight is a weighted Fisher-Yates shuffle for one priority group.
func shuffleByWeight(group []int, sources []dto.SignatureSwapSource) {
	for i := 0; i < len(group)-1; i++ {
		total := 0
		for _, idx := range group[i:] {
			total += sources[idx].Weight + 1
		}
		if total <= 0 {
			return
		}
		pick := common.GetRandomInt(total)
		for j := i; j < len(group); j++ {
			pick -= sources[group[j]].Weight + 1
			if pick < 0 {
				group[i], group[j] = group[j], group[i]
				break
			}
		}
	}
}

func settingMappingTTLSeconds(s *dto.SignatureSwapSettings) int {
	if s.MappingTTLSeconds > 0 {
		return s.MappingTTLSeconds
	}
	return defaultMappingTTLSeconds
}

func settingMaxMintAttempts(s *dto.SignatureSwapSettings) int {
	if s.MaxMintAttempts > 0 {
		return s.MaxMintAttempts
	}
	return defaultMaxMintAttempts
}

func settingMintTimeoutSeconds(s *dto.SignatureSwapSettings) int {
	if s.MintTimeoutSeconds > 0 {
		return s.MintTimeoutSeconds
	}
	return defaultMintTimeoutSeconds
}

func settingSourceFailureThreshold(s *dto.SignatureSwapSettings) int {
	if s.SourceFailureThreshold > 0 {
		return s.SourceFailureThreshold
	}
	return defaultSourceFailureThreshold
}

func settingSourceCooldownSeconds(s *dto.SignatureSwapSettings) int {
	if s.SourceCooldownSeconds > 0 {
		return s.SourceCooldownSeconds
	}
	return defaultSourceCooldownSeconds
}

func settingCircuitFailureThreshold(s *dto.SignatureSwapSettings) int {
	if s.CircuitFailureThreshold > 0 {
		return s.CircuitFailureThreshold
	}
	return defaultCircuitFailureThreshold
}

func settingCircuitCooldownSeconds(s *dto.SignatureSwapSettings) int {
	if s.CircuitCooldownSeconds > 0 {
		return s.CircuitCooldownSeconds
	}
	return defaultCircuitCooldownSeconds
}

func settingPoolSize(s *dto.SignatureSwapSettings) int {
	if s.PoolSize > 0 {
		return s.PoolSize
	}
	return defaultPoolSize
}

func settingPoolTTLSeconds(s *dto.SignatureSwapSettings) int {
	if s.PoolTTLSeconds > 0 {
		return s.PoolTTLSeconds
	}
	return defaultPoolTTLSeconds
}

func settingMaxUserPromptTokens(s *dto.SignatureSwapSettings) int {
	if s.MaxUserPromptTokens > 0 {
		return s.MaxUserPromptTokens
	}
	return defaultMaxUserPromptTokens
}

func settingContextTokens(s *dto.SignatureSwapSettings) int {
	if s.ContextTokens > 0 {
		return s.ContextTokens
	}
	return defaultContextTokens
}

func settingPrefetchWaitMS(s *dto.SignatureSwapSettings) int {
	if s.PrefetchWaitMS > 0 {
		return s.PrefetchWaitMS
	}
	return defaultPrefetchWaitMS
}

// modelAllowed applies the Models allow-list of a channel setting.
func modelAllowed(models []string, name string) bool {
	if len(models) == 0 {
		return true
	}
	for _, m := range models {
		if strings.EqualFold(strings.TrimSpace(m), strings.TrimSpace(name)) {
			return true
		}
	}
	return false
}
