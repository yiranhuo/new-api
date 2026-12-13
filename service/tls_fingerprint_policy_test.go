package service

import (
	"crypto/tls"
	"io"
	"net/http"
	"net/url"
	"testing"
	"time"

	"github.com/QuantumNous/new-api/relaykit/dto"
	"github.com/QuantumNous/new-api/setting/system_setting"
)

// TestFingerprintedClientRoundTrip proves the whole chain works end to end: a
// channel policy naming a profile produces a client whose handshake a real
// server accepts and whose HTTP/1.1 exchange completes.
//
// It is opt-in via the network: run with -short to skip.
func TestFingerprintedClientRoundTrip(t *testing.T) {
	if testing.Short() {
		t.Skip("network test")
	}
	cases := []struct {
		profile string
	}{
		{profile: "claude"},
		{profile: "chrome"},
		{profile: "node"},
	}
	for _, tc := range cases {
		t.Run(tc.profile, func(t *testing.T) {
			settings := dto.ChannelSettings{TLSFingerprintProfile: tc.profile}
			client, err := GetHttpClientWithProxySettings("", settings)
			if err != nil {
				t.Fatalf("build client: %v", err)
			}
			resp, err := client.Get("https://www.cloudflare.com/cdn-cgi/trace")
			if err != nil {
				t.Fatalf("GET: %v", err)
			}
			body, _ := io.ReadAll(io.LimitReader(resp.Body, 1024))
			resp.Body.Close()
			if resp.StatusCode != http.StatusOK {
				t.Fatalf("status=%d body=%s", resp.StatusCode, body)
			}
			if len(body) == 0 {
				t.Fatal("empty body")
			}
			t.Logf("profile=%q proto=%s status=%d bytes=%d", tc.profile, resp.Proto, resp.StatusCode, len(body))
		})
	}
}

// TestFingerprintDisabledByDefault pins the default posture: with no channel
// override and the global switch off, the transport must dial with the standard
// library.
func TestFingerprintDisabledByDefault(t *testing.T) {
	global := system_setting.GetGatewaySignatureSettings()
	if global == nil {
		t.Fatal("settings not registered")
	}
	wasEnabled := global.Enabled
	global.Enabled = false
	t.Cleanup(func() { global.Enabled = wasEnabled })

	policy := NormalizeHTTPTransportPolicy(dto.ChannelSettings{})
	if policy.TLSFingerprintProfile != "" {
		t.Fatalf("expected no profile, got %q", policy.TLSFingerprintProfile)
	}
}

// TestFingerprintChannelOverrideBeatsGlobal checks the precedence chain.
func TestFingerprintChannelOverrideBeatsGlobal(t *testing.T) {
	global := system_setting.GetGatewaySignatureSettings()
	wasEnabled := global.Enabled
	global.Enabled = true
	t.Cleanup(func() { global.Enabled = wasEnabled })

	// Channel names a profile: it wins.
	policy := NormalizeHTTPTransportPolicy(dto.ChannelSettings{TLSFingerprintProfile: "chrome"})
	if policy.TLSFingerprintProfile != "chrome" {
		t.Fatalf("channel override lost, got %q", policy.TLSFingerprintProfile)
	}

	// Channel says off: global switch is overridden.
	policy = NormalizeHTTPTransportPolicy(dto.ChannelSettings{TLSFingerprintProfile: "off"})
	if policy.TLSFingerprintProfile != "" {
		t.Fatalf("off not honoured, got %q", policy.TLSFingerprintProfile)
	}

	// Channel silent: global applies.
	policy = NormalizeHTTPTransportPolicy(dto.ChannelSettings{})
	if policy.TLSFingerprintProfile == "" {
		t.Fatal("global setting did not apply")
	}
}

// TestFingerprintGroupGate covers the per-group selector the operator asked for.
func TestFingerprintGroupGate(t *testing.T) {
	global := system_setting.GetGatewaySignatureSettings()
	wasGroups := global.Groups
	t.Cleanup(func() { global.Groups = wasGroups })

	global.Groups = []string{"svip", "vip"}
	if got := TLSFingerprintForGroup("claude", "vip"); got != "claude" {
		t.Fatalf("vip should be allowed, got %q", got)
	}
	if got := TLSFingerprintForGroup("claude", "default"); got != "" {
		t.Fatalf("default should be blocked, got %q", got)
	}

	global.Groups = nil
	if got := TLSFingerprintForGroup("claude", "default"); got != "claude" {
		t.Fatalf("empty group list should allow everything, got %q", got)
	}
}

// TestFingerprintChannelGate covers the per-channel selector.
func TestFingerprintChannelGate(t *testing.T) {
	global := system_setting.GetGatewaySignatureSettings()
	wasChannels := global.Channels
	t.Cleanup(func() { global.Channels = wasChannels })

	global.Channels = []int{7, 9}
	if got := TLSFingerprintForChannel("claude", 9); got != "claude" {
		t.Fatalf("channel 9 should be allowed, got %q", got)
	}
	if got := TLSFingerprintForChannel("claude", 3); got != "" {
		t.Fatalf("channel 3 should be blocked, got %q", got)
	}

	global.Channels = nil
	if got := TLSFingerprintForChannel("claude", 3); got != "claude" {
		t.Fatalf("empty channel list should allow everything, got %q", got)
	}
}

// TestFingerprintCacheKeySeparatesPolicies guards against two channels sharing a
// cached client when they ask for different handshakes.
func TestFingerprintCacheKeySeparatesPolicies(t *testing.T) {
	a := HTTPTransportPolicy{Protocol: dto.HTTPProtocolAuto, Shards: 1}
	b := HTTPTransportPolicy{Protocol: dto.HTTPProtocolAuto, Shards: 1, TLSFingerprintProfile: "chrome"}
	if a.cacheKeyPart() == b.cacheKeyPart() {
		t.Fatal("cache key does not separate fingerprint policies")
	}
}

// ensure the test file keeps its imports honest even when the network subtests
// are skipped.
var (
	_ = tls.VersionTLS13
	_ = url.URL{}
	_ = time.Second
)

// TestResolvedProfileIsGatedForGlobalOnlyChannels covers the case the gate used
// to miss: the impersonation is switched on gateway-wide, the channel itself
// names no profile, and the operator restricted it to a group and a channel.
// Reading the channel field alone left the group filter unreachable.
func TestResolvedProfileIsGatedForGlobalOnlyChannels(t *testing.T) {
	global := system_setting.GetGatewaySignatureSettings()
	wasEnabled, wasGroups, wasChannels := global.Enabled, global.Groups, global.Channels
	t.Cleanup(func() {
		global.Enabled, global.Groups, global.Channels = wasEnabled, wasGroups, wasChannels
	})

	global.Enabled = true
	global.Groups = []string{"vip"}
	global.Channels = []int{7}

	profile := ResolveTLSFingerprintProfile(dto.ChannelSettings{})
	if profile == "" {
		t.Fatal("the gateway-wide switch must resolve to a profile")
	}
	// The gate keeps working on the resolved name, so a group or channel the
	// operator excluded still gets a plain handshake.
	if TLSFingerprintForGroup(profile, "default") != "" {
		t.Fatal("an excluded group must not be impersonated")
	}
	if TLSFingerprintForChannel(profile, 3) != "" {
		t.Fatal("an excluded channel must not be impersonated")
	}
	if TLSFingerprintForGroup(profile, "vip") == "" || TLSFingerprintForChannel(profile, 7) == "" {
		t.Fatal("an allowed group and channel must be impersonated")
	}
}
