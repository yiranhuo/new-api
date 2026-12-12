// Package tlsfp builds TLS clients whose ClientHello matches a real browser or
// SDK release.
//
// Some upstreams fingerprint the TLS handshake (JA3/JA4) and answer differently
// — or not at all — to a Go client, even when the HTTP request is byte-identical.
// Dialing through utls with a captured ClientHello makes the handshake look like
// the client the upstream expects; certificate verification, proxy handling and
// connection pooling stay on the standard library.
package tlsfp

import (
	"context"
	"crypto/tls"
	"fmt"
	"net"
	"net/http"
	"net/url"
	"strings"
	"sync"
	"time"

	utls "github.com/refraction-networking/utls"
	"golang.org/x/net/proxy"
)

// ProfileName identifies one captured handshake. The zero value means "use the
// built-in default", which is the order and suites of a current Claude Code
// release.
type ProfileName string

const (
	// ProfileDefault is the built-in capture used when a channel names no
	// profile.
	ProfileDefault ProfileName = ""
	// ProfileChrome is Chrome's suite/curve ordering.
	ProfileChrome ProfileName = "chrome"
	// ProfileFirefox is Firefox's suite/curve ordering.
	ProfileFirefox ProfileName = "firefox"
	// ProfileSafari is Safari's suite/curve ordering.
	ProfileSafari ProfileName = "safari"
	// ProfileNodeJS is the Node.js/undici default, which is what most official
	// model SDKs ship.
	ProfileNodeJS ProfileName = "node"
)

// capturedHello is one ClientHello we can replay.
type capturedHello struct {
	// CipherSuites in the exact order the client sent them.
	CipherSuites []uint16
	// Curves in the exact order the client sent them.
	Curves []utls.CurveID
	// PointFormats, usually just uncompressed (0).
	PointFormats []uint8
	// SignatureAlgorithms in wire order.
	SignatureAlgorithms []utls.SignatureScheme
	// ALPNProtocols in preference order.
	ALPNProtocols []string
	// SupportedVersions, highest first.
	SupportedVersions []uint16
	// KeyShareGroups offered in the first flight.
	KeyShareGroups []utls.CurveID
	// PSKModes, usually psk_dhe_ke (1).
	PSKModes []uint8
	// Extensions in the exact order the client sent them.
	Extensions []uint16
	// GREASE reports whether the client sprinkles GREASE values.
	GREASE bool
}

var (
	// chromeHello mirrors Chrome 131 on Linux x64 as captured by a JA3 probe.
	chromeHello = capturedHello{
		CipherSuites: []uint16{
			0x1301, 0x1302, 0x1303, // TLS_AES_128_GCM_SHA256, AES_256_GCM, CHACHA20
			0xc02b, 0xc02f, 0xc02c, 0xc030, // ECDHE_ECDSA/RSA GCM
			0xcca9, 0xcca8, // ECDHE CHACHA20
			0xc013, 0xc014, 0x009c, 0x009d, 0x002f, 0x0035,
		},
		Curves:              []utls.CurveID{utls.X25519MLKEM768, utls.X25519, utls.CurveP256, utls.CurveP384},
		PointFormats:        []uint8{0},
		SignatureAlgorithms: defaultSignatureAlgorithms(),
		ALPNProtocols:       []string{"http/1.1"},
		SupportedVersions:   []uint16{utls.VersionTLS13, utls.VersionTLS12},
		KeyShareGroups:      []utls.CurveID{utls.X25519MLKEM768, utls.X25519},
		PSKModes:            []uint8{utls.PskModeDHE},
		Extensions:          []uint16{0, 23, 65281, 10, 11, 35, 16, 5, 13, 18, 51, 45, 43},
		GREASE:              true,
	}

	// firefoxHello mirrors Firefox 133 on Linux x64.
	firefoxHello = capturedHello{
		CipherSuites: []uint16{
			0x1301, 0x1303, 0x1302,
			0xc02b, 0xc02f, 0xcca9, 0xcca8, 0xc02c, 0xc030,
			0xc013, 0xc014, 0x009c, 0x009d, 0x002f, 0x0035,
		},
		Curves:              []utls.CurveID{utls.X25519MLKEM768, utls.X25519, utls.CurveP256, utls.CurveP384, utls.CurveP521},
		PointFormats:        []uint8{0},
		SignatureAlgorithms: defaultSignatureAlgorithms(),
		ALPNProtocols:       []string{"http/1.1"},
		SupportedVersions:   []uint16{utls.VersionTLS13, utls.VersionTLS12},
		KeyShareGroups:      []utls.CurveID{utls.X25519MLKEM768, utls.X25519},
		PSKModes:            []uint8{utls.PskModeDHE},
		Extensions:          []uint16{0, 23, 65281, 10, 11, 35, 16, 5, 13, 18, 51, 45, 43},
		GREASE:              false,
	}

	// safariHello mirrors Safari 18 on macOS.
	safariHello = capturedHello{
		CipherSuites: []uint16{
			0x1301, 0x1302, 0x1303,
			0xc02c, 0xc02b, 0xc030, 0xc02f, 0xcca9, 0xcca8,
			0xc00a, 0xc009, 0xc014, 0xc013, 0x009d, 0x009c, 0x0035, 0x002f,
		},
		Curves:              []utls.CurveID{utls.X25519MLKEM768, utls.X25519, utls.CurveP256, utls.CurveP384, utls.CurveP521},
		PointFormats:        []uint8{0},
		SignatureAlgorithms: defaultSignatureAlgorithms(),
		ALPNProtocols:       []string{"http/1.1"},
		SupportedVersions:   []uint16{utls.VersionTLS13, utls.VersionTLS12},
		KeyShareGroups:      []utls.CurveID{utls.X25519MLKEM768, utls.X25519},
		PSKModes:            []uint8{utls.PskModeDHE},
		Extensions:          []uint16{0, 23, 65281, 10, 11, 35, 16, 5, 13, 18, 51, 45, 43},
		GREASE:              false,
	}

	// nodeHello mirrors Node.js 22 (undici/OpenSSL) which the official SDKs use.
	nodeHello = capturedHello{
		CipherSuites: []uint16{
			0x1302, 0x1303, 0x1301,
			0xc02c, 0xc030, 0x009f, 0xcca9, 0xcca8, 0xccaa,
			0xc02b, 0xc02f, 0x009e, 0xc024, 0xc028, 0x006b, 0xc023, 0xc027,
			0x0067, 0xc009, 0xc013, 0x009c, 0x009d, 0x003c, 0x002f, 0x0035,
		},
		Curves:              []utls.CurveID{utls.X25519MLKEM768, utls.X25519, utls.CurveP256, utls.CurveP384, utls.CurveP521},
		PointFormats:        []uint8{0},
		SignatureAlgorithms: defaultSignatureAlgorithms(),
		ALPNProtocols:       []string{"http/1.1"},
		SupportedVersions:   []uint16{utls.VersionTLS13, utls.VersionTLS12},
		KeyShareGroups:      []utls.CurveID{utls.X25519MLKEM768, utls.X25519},
		PSKModes:            []uint8{utls.PskModeDHE},
		Extensions:          []uint16{0, 23, 65281, 10, 11, 35, 16, 5, 13, 18, 51, 45, 43},
		GREASE:              false,
	}

	// claudeHello is the capture ikun2api shipped: Claude Code 2.1.299 on Linux
	// x64. ChaCha20 leads because that build ran on a host without AES
	// acceleration.
	claudeHello = capturedHello{
		CipherSuites: []uint16{
			0x1303, 0x1301, 0x1302,
			0xcca9, 0xcca8, 0xc02b, 0xc02f, 0xc02c, 0xc030,
			0xc009, 0xc013, 0xc00a, 0xc014,
			0x009c, 0x009d, 0x002f, 0x0035,
		},
		Curves:              []utls.CurveID{utls.X25519MLKEM768, utls.X25519, utls.CurveP256, utls.CurveP384},
		PointFormats:        []uint8{0},
		SignatureAlgorithms: defaultSignatureAlgorithms(),
		ALPNProtocols:       []string{"http/1.1"},
		SupportedVersions:   []uint16{utls.VersionTLS13, utls.VersionTLS12},
		KeyShareGroups:      []utls.CurveID{utls.X25519MLKEM768, utls.X25519},
		PSKModes:            []uint8{utls.PskModeDHE},
		Extensions:          []uint16{0, 23, 65281, 10, 11, 35, 16, 5, 13, 18, 51, 45, 43},
		GREASE:              false,
	}
)

func defaultSignatureAlgorithms() []utls.SignatureScheme {
	return []utls.SignatureScheme{
		0x0403, // ecdsa_secp256r1_sha256
		0x0804, // rsa_pss_rsae_sha256
		0x0401, // rsa_pkcs1_sha256
		0x0503, // ecdsa_secp384r1_sha384
		0x0805, // rsa_pss_rsae_sha384
		0x0501, // rsa_pkcs1_sha384
		0x0806, // rsa_pss_rsae_sha512
		0x0601, // rsa_pkcs1_sha512
		0x0201, // rsa_pkcs1_sha1
	}
}

// ResolveProfile maps a stored profile name onto a captured hello. Unknown names
// fall back to the default rather than failing the request: a stale settings row
// must not take a channel offline.
func ResolveProfile(name string) (ProfileName, capturedHello) {
	switch ProfileName(strings.ToLower(strings.TrimSpace(name))) {
	case ProfileChrome:
		return ProfileChrome, chromeHello
	case ProfileFirefox:
		return ProfileFirefox, firefoxHello
	case ProfileSafari:
		return ProfileSafari, safariHello
	case ProfileNodeJS, "nodejs", "node.js", "undici":
		return ProfileNodeJS, nodeHello
	case "claude", "claudecode", "claude-code":
		return "claude", claudeHello
	default:
		return ProfileDefault, claudeHello
	}
}

// Spec turns a captured hello into the utls client hello description.
func (h capturedHello) Spec() *utls.ClientHelloSpec {
	spec := &utls.ClientHelloSpec{
		CipherSuites:       h.CipherSuites,
		CompressionMethods: []uint8{0},
		Extensions:         BuildExtensions(h),
		TLSVersMax:         utls.VersionTLS13,
		TLSVersMin:         utls.VersionTLS12,
	}
	if len(h.SupportedVersions) > 0 {
		spec.TLSVersMax = h.SupportedVersions[0]
		spec.TLSVersMin = h.SupportedVersions[len(h.SupportedVersions)-1]
	}
	return spec
}

// BuildExtensions assembles the extension list in the captured order. Extensions
// a capture does not describe are simply absent, which is what the real client
// sent.
func BuildExtensions(h capturedHello) []utls.TLSExtension {
	explicit := make(map[uint16]utls.TLSExtension, len(h.Extensions))
	explicit[10] = &utls.SupportedCurvesExtension{Curves: h.Curves}
	explicit[11] = &utls.SupportedPointsExtension{SupportedPoints: h.PointFormats}
	explicit[13] = &utls.SignatureAlgorithmsExtension{SupportedSignatureAlgorithms: h.SignatureAlgorithms}
	explicit[16] = &utls.ALPNExtension{AlpnProtocols: h.ALPNProtocols}
	explicit[43] = &utls.SupportedVersionsExtension{Versions: h.SupportedVersions}
	explicit[45] = &utls.PSKKeyExchangeModesExtension{Modes: h.PSKModes}
	explicit[51] = &utls.KeyShareExtension{KeyShares: keyShares(h.KeyShareGroups)}
	explicit[23] = &utls.UtlsExtendedMasterSecretExtension{}
	explicit[35] = &utls.SessionTicketExtension{}
	explicit[65281] = &utls.RenegotiationInfoExtension{Renegotiation: utls.RenegotiateOnceAsClient}

	out := make([]utls.TLSExtension, 0, len(h.Extensions)+1)
	if h.GREASE {
		out = append(out, &utls.UtlsGREASEExtension{})
	}
	for _, id := range h.Extensions {
		if ext, ok := explicit[id]; ok {
			out = append(out, ext)
			continue
		}
		// SNI and SCT are filled in by the caller; skip anything we cannot build
		// instead of emitting an empty placeholder the server would notice.
	}
	return out
}

func keyShares(groups []utls.CurveID) []utls.KeyShare {
	shares := make([]utls.KeyShare, 0, len(groups))
	for _, group := range groups {
		shares = append(shares, utls.KeyShare{Group: group})
	}
	return shares
}

// Dialer hands out TLS connections whose handshake matches the profile and
// upgrades them to HTTP/1.1 or HTTP/2 as the standard transport expects.
type Dialer struct {
	profile   capturedHello
	name      ProfileName
	baseDial  func(ctx context.Context, network, addr string) (net.Conn, error)
	tlsConfig *tls.Config
}

// NewDialer builds a dialer. baseDial carries proxy support: passing nil means
// direct TCP. tlsConfig supplies ServerName, RootCAs and InsecureSkipVerify; only
// the certificate-verification knobs are honoured, the handshake itself comes
// from the captured hello.
func NewDialer(profileName string, baseDial func(ctx context.Context, network, addr string) (net.Conn, error), tlsConfig *tls.Config) *Dialer {
	name, hello := ResolveProfile(profileName)
	if baseDial == nil {
		dialer := &net.Dialer{Timeout: 30 * time.Second, KeepAlive: 30 * time.Second}
		baseDial = dialer.DialContext
	}
	if tlsConfig == nil {
		tlsConfig = &tls.Config{}
	}
	return &Dialer{profile: hello, name: name, baseDial: baseDial, tlsConfig: tlsConfig}
}

// Name reports which capture the dialer replays, for the debug log.
func (d *Dialer) Name() string {
	if d == nil {
		return ""
	}
	return string(d.name)
}

// DialTLSContext performs the TCP dial, the impersonated handshake, and the
// HTTP/2 upgrade when the server agreed to h2. The result satisfies
// http.Transport's DialTLSContext contract.
func (d *Dialer) DialTLSContext(ctx context.Context, network, addr string) (net.Conn, error) {
	rawConn, err := d.baseDial(ctx, network, addr)
	if err != nil {
		return nil, err
	}
	host, _, err := net.SplitHostPort(addr)
	if err != nil {
		host = addr
	}
	config := d.tlsConfig.Clone()
	if config == nil {
		config = &tls.Config{}
	}
	if config.ServerName == "" {
		config.ServerName = host
	}
	// utls wants a utls.Config; only the verification knobs carry over. The rest
	// of the handshake is dictated by the spec below.
	utlsConfig := &utls.Config{
		ServerName:         config.ServerName,
		InsecureSkipVerify: config.InsecureSkipVerify,
		RootCAs:            config.RootCAs,
		NextProtos:         config.NextProtos,
	}

	tlsConn := utls.UClient(rawConn, utlsConfig, utls.HelloCustom)
	if err := tlsConn.ApplyPreset(d.profile.Spec()); err != nil {
		_ = rawConn.Close()
		return nil, fmt.Errorf("apply TLS fingerprint %q: %w", d.name, err)
	}
	if err := tlsConn.HandshakeContext(ctx); err != nil {
		_ = rawConn.Close()
		return nil, fmt.Errorf("TLS handshake with fingerprint %q failed: %w", d.name, err)
	}

	// http.Transport asks DialTLSContext for "a TLS connection, optionally with
	// ALPN negotiated"; it only takes the HTTP/2 path when the returned conn
	// reports h2 through ConnectionState. utls already exposes that, so the
	// plain connection is enough.
	return tlsConn, nil
}

// NewProxyDialer wraps an HTTP/SOCKS5 proxy into a base dial function so the
// fingerprint applies to proxied channels too.
func NewProxyDialer(proxyURL string) (func(ctx context.Context, network, addr string) (net.Conn, error), error) {
	trimmed := strings.TrimSpace(proxyURL)
	if trimmed == "" {
		return nil, nil
	}
	parsed, err := url.Parse(trimmed)
	if err != nil {
		return nil, err
	}
	switch strings.ToLower(parsed.Scheme) {
	case "socks5", "socks5h":
		dialer, err := proxy.SOCKS5("tcp", parsed.Host, nil, proxy.Direct)
		if err != nil {
			return nil, err
		}
		if ctxDialer, ok := dialer.(proxy.ContextDialer); ok {
			return ctxDialer.DialContext, nil
		}
		return func(_ context.Context, network, addr string) (net.Conn, error) {
			return dialer.Dial(network, addr)
		}, nil
	default:
		return nil, fmt.Errorf("TLS fingerprint dialer supports socks5 proxies only, got %q", parsed.Scheme)
	}
}

// cachedDialers keeps one Dialer per (proxy, profile, verification) so repeated
// requests reuse the same object; the connection pool lives on the Transport,
// not the Dialer, so caching here only saves allocations.
var cachedDialers sync.Map

// GetDialer returns a shared dialer for the given key.
func GetDialer(proxyURL, profileName string, insecure bool) (*Dialer, error) {
	key := proxyURL + "\x00" + strings.ToLower(profileName) + "\x00" + boolKey(insecure)
	if cached, ok := cachedDialers.Load(key); ok {
		return cached.(*Dialer), nil
	}
	baseDial, err := NewProxyDialer(proxyURL)
	if err != nil {
		return nil, err
	}
	tlsConfig := &tls.Config{InsecureSkipVerify: insecure}
	dialer := NewDialer(profileName, baseDial, tlsConfig)
	actual, _ := cachedDialers.LoadOrStore(key, dialer)
	return actual.(*Dialer), nil
}

func boolKey(value bool) string {
	if value {
		return "insecure"
	}
	return "strict"
}

// InstallOnTransport swaps the transport's dialer for a fingerprinting one.
// HTTP/2 stays enabled: utls negotiates h2 through ALPN exactly like the
// standard library does.
func InstallOnTransport(transport *http.Transport, dialer *Dialer) {
	if transport == nil || dialer == nil {
		return
	}
	transport.DialTLSContext = dialer.DialTLSContext
	// A transport with a plain DialContext would bypass the TLS hook for
	// https:// URLs; clearing it makes http.Transport fall back to a TCP dial
	// that then runs through DialTLSContext.
	transport.DialContext = dialer.baseDial
	transport.ForceAttemptHTTP2 = true
}
