package system_setting

import "github.com/QuantumNous/new-api/setting/config"

// GatewaySignatureSettings controls the outbound TLS fingerprint the gateway
// presents to upstreams.
//
// Some upstreams key their anti-abuse logic on the TLS ClientHello (JA3/JA4) and
// treat a stock Go client as a bot even when the HTTP request is a perfect
// copy. Presenting a captured browser or SDK handshake makes the gateway
// indistinguishable from the client the upstream expects.
//
// It is off by default: the impersonation only matters for upstreams that
// fingerprint, and it costs an extra allocation per new connection.
type GatewaySignatureSettings struct {
	// Enabled turns the impersonated handshake on globally.
	Enabled bool `json:"enabled"`
	// Profile is the client to impersonate: "claude" (default), "chrome",
	// "firefox", "safari", or "node".
	Profile string `json:"profile"`
	// Groups restricts impersonation to users billed in these groups. Empty
	// means every group once Enabled is on.
	Groups []string `json:"groups"`
	// Channels restricts impersonation to these channel IDs. Empty means every
	// channel.
	Channels []int `json:"channels"`
}

// DefaultGatewaySignatureProfile is the capture used when the operator sets no
// profile: Claude Code on Linux x64, which is what Anthropic-side upstreams
// expect to see.
const DefaultGatewaySignatureProfile = "claude"

var defaultGatewaySignatureSettings = GatewaySignatureSettings{
	Enabled:  false,
	Profile:  DefaultGatewaySignatureProfile,
	Groups:   []string{},
	Channels: []int{},
}

func init() {
	config.GlobalConfig.Register("gateway_signature", &defaultGatewaySignatureSettings)
}

// GetGatewaySignatureSettings returns the live settings struct. Callers must not
// mutate it.
func GetGatewaySignatureSettings() *GatewaySignatureSettings {
	return &defaultGatewaySignatureSettings
}

// EffectiveProfile returns the configured profile, falling back to the default
// when the operator cleared the field.
func (s *GatewaySignatureSettings) EffectiveProfile() string {
	if s == nil || s.Profile == "" {
		return DefaultGatewaySignatureProfile
	}
	return s.Profile
}
