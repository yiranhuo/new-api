package helper

import (
	"encoding/json"
	"fmt"
	"strings"

	"github.com/QuantumNous/new-api/common"
	relaycommon "github.com/QuantumNous/new-api/relay/common"
	relayconstant "github.com/QuantumNous/new-api/relay/constant"
	"github.com/QuantumNous/new-api/relaykit/types"
	"github.com/QuantumNous/new-api/setting/system_setting"
)

// ShouldForceUpstreamStream reports whether this attempt must ask the upstream
// for an SSE body even though the client asked for one JSON document.
//
// The decision is taken on the outbound body rather than on the request struct:
// channel param overrides and plugin hooks may have already set `stream`, and
// the adaptor's URL construction keys off the same bytes we are about to send.
func ShouldForceUpstreamStream(info *relaycommon.RelayInfo, body []byte) bool {
	wanted, _ := shouldForceUpstreamStream(info, body)
	return wanted
}

// ExplainForceUpstreamStream is ShouldForceUpstreamStream plus the rule that
// said no, for the request log.
func ExplainForceUpstreamStream(info *relaycommon.RelayInfo, body []byte) (bool, string) {
	if info == nil {
		return false, "no relay info"
	}
	// The Anthropic messages endpoint has no relay mode of its own: it is
	// routed through the chat/completions shape, and its adaptor folds the
	// events back with the same aggregator. Judge it by the shape it really is
	// rather than by the URL it arrived on, otherwise every /v1/messages
	// request is refused for having "no aggregator".
	if info.RelayFormat == types.RelayFormatClaude {
		mode := info.RelayMode
		info.RelayMode = relayconstant.RelayModeChatCompletions
		defer func() { info.RelayMode = mode }()
	}
	return shouldForceUpstreamStream(info, body)
}

// shouldForceUpstreamStream is the same gate, but it also names the rule that
// refused the rewrite. Callers log the reason; without it a silent "no" is
// indistinguishable from the feature being broken.
func shouldForceUpstreamStream(info *relaycommon.RelayInfo, body []byte) (bool, string) {
	if info == nil {
		return false, "no relay info"
	}
	settings := system_setting.GetForceUpstreamStreamSettings()
	if settings == nil {
		return false, "settings unavailable"
	}
	if !settings.Enabled {
		return false, "switch disabled"
	}
	// A client that asked for SSE already gets it; there is nothing to fold.
	if info.IsStream {
		return false, "client asked for a stream"
	}
	if channelExcluded(settings.ExcludeChannels, info.ChannelId) {
		return false, "channel excluded"
	}
	// UpstreamModelName lives on the attempt-scoped ChannelMeta, which
	// InitChannelMeta only fills in after channel selection; the accessor keeps
	// a half-initialised RelayInfo from panicking on the embedded struct.
	if !modelIncluded(settings.IncludeModels, info.OriginModelName, info.GetUpstreamModelName()) {
		return false, "model not in include list"
	}
	// Only shapes with an aggregator qualify. The mode list is the contract:
	// adding a protocol here means its adaptor must also implement
	// AggregateSSEResponse for that mode, otherwise the rewrite hands the
	// client a half-serving stream nobody can fold back.
	if !aggregatableRelayMode(info.RelayMode) {
		return false, "relay mode has no aggregator"
	}
	if streamEnabled(body) {
		return false, "body already streams"
	}
	return true, ""
}

// aggregatableRelayMode lists the request shapes whose adaptor can fold an SSE
// response back into one JSON document. The Anthropic messages endpoint has no
// relay mode of its own — it is routed through the chat/completions mode — so
// it is covered by the entry below.
func aggregatableRelayMode(mode int) bool {
	switch mode {
	case relayconstant.RelayModeChatCompletions:
		return true
	case relayconstant.RelayModeCompletions:
		return true
	default:
		return false
	}
}

func channelExcluded(channels []int, channelId int) bool {
	for _, id := range channels {
		if id == channelId {
			return true
		}
	}
	return false
}

func modelIncluded(patterns []string, names ...string) bool {
	if len(patterns) == 0 {
		return true
	}
	for _, pattern := range patterns {
		for _, name := range names {
			if name != "" && wildcardMatch(pattern, name) {
				return true
			}
		}
	}
	return false
}

// wildcardMatch supports a single trailing or leading '*', which is all the
// settings UI offers.
func wildcardMatch(pattern, name string) bool {
	if pattern == "" {
		return false
	}
	if pattern == "*" {
		return true
	}
	if prefix, ok := strings.CutSuffix(pattern, "*"); ok {
		return len(name) >= len(prefix) && name[:len(prefix)] == prefix
	}
	if suffix, ok := strings.CutPrefix(pattern, "*"); ok {
		return len(name) >= len(suffix) && name[len(name)-len(suffix):] == suffix
	}
	return pattern == name
}

// streamEnabled reports whether the outbound body already asks for SSE.
func streamEnabled(body []byte) bool {
	if len(body) == 0 {
		return false
	}
	var probe struct {
		Stream *bool `json:"stream"`
	}
	if err := json.Unmarshal(body, &probe); err != nil {
		return false
	}
	return probe.Stream != nil && *probe.Stream
}

// ForceStreamBody rewrites an outbound chat/completions body so the upstream
// answers with SSE. It reports whether the body changed.
//
// includeUsage is set whenever the channel accepts stream_options, because the
// aggregated reply carries the usage frames instead of the single usage object
// a non-stream response would have carried; without it, billing falls back to
// estimation and cache accounting is lost.
func ForceStreamBody(body []byte, includeUsage bool) ([]byte, bool, error) {
	if len(body) == 0 {
		return body, false, nil
	}
	tree := map[string]any{}
	if err := json.Unmarshal(body, &tree); err != nil {
		return body, false, fmt.Errorf("outbound body is not a JSON object: %w", err)
	}
	if existing, ok := tree["stream"].(bool); ok && existing {
		return body, false, nil
	}
	tree["stream"] = true
	if includeUsage {
		options, _ := tree["stream_options"].(map[string]any)
		if options == nil {
			options = map[string]any{}
		}
		options["include_usage"] = true
		tree["stream_options"] = options
	}
	rewritten, err := common.Marshal(tree)
	if err != nil {
		return body, false, err
	}
	return rewritten, true, nil
}
