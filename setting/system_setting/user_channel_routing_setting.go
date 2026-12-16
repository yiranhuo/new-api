package system_setting

import (
	"github.com/QuantumNous/new-api/setting/config"
)

// UserChannelRoutingSettings controls runtime behavior of user-to-channel
// whitelist routing (user_channel_routes).
type UserChannelRoutingSettings struct {
	// FallbackToDefault allows requests from a user with an explicit channel
	// whitelist to fall back to the group's non-exclusive default channel pool
	// when none of their assigned channels are currently available.
	// Default is false (strict isolation: return 503 if all assigned channels are unavailable).
	FallbackToDefault bool `json:"fallback_to_default"`
}

var defaultUserChannelRoutingSettings = UserChannelRoutingSettings{
	FallbackToDefault: false,
}

func init() {
	config.GlobalConfig.Register("user_channel_routing", &defaultUserChannelRoutingSettings)
}

// GetUserChannelRoutingSettings returns the live settings struct. Callers must
// not mutate it.
func GetUserChannelRoutingSettings() *UserChannelRoutingSettings {
	return &defaultUserChannelRoutingSettings
}
