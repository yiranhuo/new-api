package service

import (
	"strings"

	"github.com/QuantumNous/new-api/relaykit/dto"
	"github.com/QuantumNous/new-api/setting/system_setting"
)

// resolveTLSFingerprintProfile decides which ClientHello, if any, the outbound
// transport for this channel should present to the upstream.
//
// Precedence, highest first:
//  1. the channel's own tls_fingerprint_profile ("off" disables, a name selects)
//  2. the global gateway_signature setting, when it lists this channel
//
// The group filter is applied at relay time rather than here: the transport is
// cached per policy, and the same channel serves many groups. Callers that have
// a group must call TLSFingerprintForGroup after this resolves to a non-empty
// name.
func resolveTLSFingerprintProfile(settings dto.ChannelSettings) string {
	if channel := strings.ToLower(strings.TrimSpace(settings.TLSFingerprintProfile)); channel != "" {
		if channel == "off" || channel == "none" || channel == "disabled" {
			return ""
		}
		return channel
	}
	global := system_setting.GetGatewaySignatureSettings()
	if global == nil || !global.Enabled {
		return ""
	}
	// An empty channel list means "every channel"; otherwise the channel must be
	// listed. The transport layer only knows the settings struct, not the
	// channel id, so the id filter is enforced by the caller through
	// TLSFingerprintForChannel. A non-empty list therefore cannot be decided
	// here — return the profile and let the caller gate it.
	return global.EffectiveProfile()
}

// TLSFingerprintForGroup reports whether the impersonated handshake should be
// used for a request billed to group. An empty group list in the setting means
// every group is in scope.
func TLSFingerprintForGroup(profile, group string) string {
	if profile == "" {
		return ""
	}
	global := system_setting.GetGatewaySignatureSettings()
	if global == nil {
		return ""
	}
	if len(global.Groups) == 0 {
		return profile
	}
	group = strings.TrimSpace(group)
	for _, allowed := range global.Groups {
		if strings.EqualFold(strings.TrimSpace(allowed), group) {
			return profile
		}
	}
	return ""
}

// TLSFingerprintForChannel reports whether the impersonated handshake should be
// used for channelId. An empty channel list in the setting means every channel
// is in scope.
func TLSFingerprintForChannel(profile string, channelID int) string {
	if profile == "" {
		return ""
	}
	global := system_setting.GetGatewaySignatureSettings()
	if global == nil {
		return ""
	}
	if len(global.Channels) == 0 {
		return profile
	}
	for _, allowed := range global.Channels {
		if allowed == channelID {
			return profile
		}
	}
	return ""
}

// ResolveTLSFingerprintProfile is the exported form of the precedence rule above,
// for callers outside this package that must evaluate the group and channel
// filter per request.
func ResolveTLSFingerprintProfile(settings dto.ChannelSettings) string {
	return resolveTLSFingerprintProfile(settings)
}
