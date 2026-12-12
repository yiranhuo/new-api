package system_setting

import (
	"github.com/QuantumNous/new-api/setting/config"
)

// ForceUpstreamStreamSettings controls the "stream upstream, aggregate
// downstream" compatibility mode.
//
// Some upstreams sit behind a proxy that drops a request which stays silent for
// too long (Cloudflare returns 524 after ~100s). A non-stream completion is
// exactly that case: the upstream computes everything before the first byte.
// Asking for SSE keeps the connection busy, and the gateway folds the chunks
// back into the single JSON document the client asked for.
//
// The switch is on by default: a stuck non-stream request costs the caller a
// full timeout, while the extra hop only costs a little latency on short ones.
// Operators can still turn it off globally, per channel, or per model.
type ForceUpstreamStreamSettings struct {
	// Enabled turns the rewrite on.
	Enabled bool `json:"enabled"`
	// ExcludeChannels lists channel IDs that must keep the client's own stream
	// choice. A request served by a channel that terminates non-stream quickly
	// gains nothing from the rewrite.
	ExcludeChannels []int `json:"exclude_channels"`
	// IncludeModels, when non-empty, limits the rewrite to models whose request
	// name matches one of these *suffix* patterns. A pattern of "*" matches
	// everything; "claude-*" matches any model starting with "claude-".
	IncludeModels []string `json:"include_models"`
}

var defaultForceUpstreamStreamSettings = ForceUpstreamStreamSettings{
	Enabled:         true,
	ExcludeChannels: []int{},
	IncludeModels:   []string{},
}

func init() {
	config.GlobalConfig.Register("force_upstream_stream", &defaultForceUpstreamStreamSettings)
}

// GetForceUpstreamStreamSettings returns the live settings struct. Callers must
// not mutate it.
func GetForceUpstreamStreamSettings() *ForceUpstreamStreamSettings {
	return &defaultForceUpstreamStreamSettings
}
