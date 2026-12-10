package lkrequest

import (
	"fmt"
	"strings"
)

// ErrorCode classifies a failure the library reports, as LkError.Code returns
// it.
type ErrorCode int32

const (
	// ErrUnknown is a failure the library does not classify.
	ErrUnknown ErrorCode = 1
	// ErrInvalidArgument is an invalid argument, such as a malformed header
	// name.
	ErrInvalidArgument ErrorCode = 2
	// ErrInternalPanic is a panic inside the library, or a failure newer than
	// this code list.
	ErrInternalPanic ErrorCode = 3
	// ErrStreamClosed is a read from a streaming response that is closed.
	ErrStreamClosed ErrorCode = 4
	// ErrInvalidHandle is a call on a handle that is invalid or already freed.
	ErrInvalidHandle ErrorCode = 5
	// ErrBusy is a request for the result of an operation still in progress.
	ErrBusy ErrorCode = 6
	// ErrResourceLimitExceeded is a limit reached, such as a size limit, the
	// outstanding-operation cap or an attempt limit.
	ErrResourceLimitExceeded ErrorCode = 7
	// ErrInvalidConfig is a configuration the library rejects or cannot use.
	ErrInvalidConfig ErrorCode = 8
	// ErrNotFound is a lookup that found nothing, such as a missing cookie.
	ErrNotFound ErrorCode = 9
	// ErrDecompressionFailed is a response body that could not be decoded.
	ErrDecompressionFailed ErrorCode = 10
	// ErrTLS is a TLS failure, a TLS alert from the peer included.
	ErrTLS ErrorCode = 11
	// ErrHTTP is an HTTP protocol failure.
	ErrHTTP ErrorCode = 12
	// ErrH2 is an HTTP/2 failure.
	ErrH2 ErrorCode = 13
	// ErrIO is an I/O failure.
	ErrIO ErrorCode = 14
	// ErrProxy is a proxy failure.
	ErrProxy ErrorCode = 15
	// ErrConnection is a failure to connect, or a connection closed while in
	// use.
	ErrConnection ErrorCode = 16
	// ErrTimeout is a timeout; LkError.Phase tells which phase ran out of time.
	ErrTimeout ErrorCode = 17
	// ErrTooManyRedirects is a request that met more redirects than its session
	// follows.
	ErrTooManyRedirects ErrorCode = 18
	// ErrPool is a connection pool failure, such as a session at its connection
	// limit.
	ErrPool ErrorCode = 19
	// ErrURLParse is a URL that could not be parsed.
	ErrURLParse ErrorCode = 20
	// ErrStatus is a 4xx or 5xx status, as Response.ErrorForStatus reports it.
	ErrStatus ErrorCode = 21
	// ErrQUIC is a QUIC failure, the handshake included.
	ErrQUIC ErrorCode = 22
	// ErrH3 is an HTTP/3 failure.
	ErrH3 ErrorCode = 23
)

// String returns the name of the constant, such as "ErrTimeout", or
// "ErrorCode(n)" for a value without one.
func (c ErrorCode) String() string {
	switch c {
	case ErrUnknown:
		return "ErrUnknown"
	case ErrInvalidArgument:
		return "ErrInvalidArgument"
	case ErrInternalPanic:
		return "ErrInternalPanic"
	case ErrStreamClosed:
		return "ErrStreamClosed"
	case ErrInvalidHandle:
		return "ErrInvalidHandle"
	case ErrBusy:
		return "ErrBusy"
	case ErrResourceLimitExceeded:
		return "ErrResourceLimitExceeded"
	case ErrInvalidConfig:
		return "ErrInvalidConfig"
	case ErrNotFound:
		return "ErrNotFound"
	case ErrDecompressionFailed:
		return "ErrDecompressionFailed"
	case ErrTLS:
		return "ErrTLS"
	case ErrHTTP:
		return "ErrHTTP"
	case ErrH2:
		return "ErrH2"
	case ErrIO:
		return "ErrIO"
	case ErrProxy:
		return "ErrProxy"
	case ErrConnection:
		return "ErrConnection"
	case ErrTimeout:
		return "ErrTimeout"
	case ErrTooManyRedirects:
		return "ErrTooManyRedirects"
	case ErrPool:
		return "ErrPool"
	case ErrURLParse:
		return "ErrURLParse"
	case ErrStatus:
		return "ErrStatus"
	case ErrQUIC:
		return "ErrQUIC"
	case ErrH3:
		return "ErrH3"
	default:
		return fmt.Sprintf("ErrorCode(%d)", int32(c))
	}
}

// Phase is the stage of a request in which a failure occurred, as LkError.Phase
// returns it.
type Phase int32

const (
	// PhaseNone means the failure is not tied to a stage.
	PhaseNone Phase = 0
	// PhaseDNSResolution is resolving the host name.
	PhaseDNSResolution Phase = 1
	// PhaseTCPConnect is opening the TCP connection.
	PhaseTCPConnect Phase = 2
	// PhaseProxyTunnel is setting up a tunnel through a proxy, with HTTP
	// CONNECT or SOCKS5.
	PhaseProxyTunnel Phase = 3
	// PhaseTLSHandshake is the TLS handshake.
	PhaseTLSHandshake Phase = 4
	// PhaseH2Negotiation is setting up HTTP/2, the SETTINGS exchange.
	PhaseH2Negotiation Phase = 5
	// PhaseH2CUpgrade is the upgrade from HTTP/1.1 to cleartext HTTP/2.
	PhaseH2CUpgrade Phase = 6
	// PhaseHTTPRequest is sending the request and receiving the response.
	PhaseHTTPRequest Phase = 7
	// PhaseQUICHandshake is the QUIC handshake.
	PhaseQUICHandshake Phase = 8
	// PhaseH3Negotiation is setting up HTTP/3.
	PhaseH3Negotiation Phase = 9
	// PhaseQUICFallback is falling back from HTTP/3 to HTTP over TCP.
	PhaseQUICFallback Phase = 10
)

// String returns the name of the constant, such as "PhaseTLSHandshake", or
// "Phase(n)" for a value without one.
func (p Phase) String() string {
	switch p {
	case PhaseNone:
		return "PhaseNone"
	case PhaseDNSResolution:
		return "PhaseDNSResolution"
	case PhaseTCPConnect:
		return "PhaseTCPConnect"
	case PhaseProxyTunnel:
		return "PhaseProxyTunnel"
	case PhaseTLSHandshake:
		return "PhaseTLSHandshake"
	case PhaseH2Negotiation:
		return "PhaseH2Negotiation"
	case PhaseH2CUpgrade:
		return "PhaseH2CUpgrade"
	case PhaseHTTPRequest:
		return "PhaseHTTPRequest"
	case PhaseQUICHandshake:
		return "PhaseQUICHandshake"
	case PhaseH3Negotiation:
		return "PhaseH3Negotiation"
	case PhaseQUICFallback:
		return "PhaseQUICFallback"
	default:
		return fmt.Sprintf("Phase(%d)", int32(p))
	}
}

// HttpVersion is an HTTP protocol version.
type HttpVersion int32

const (
	// HttpVersionUnknown means the version is not known.
	HttpVersionUnknown HttpVersion = 0
	// HttpVersion10 is HTTP/1.0.
	HttpVersion10 HttpVersion = 10
	// HttpVersion11 is HTTP/1.1.
	HttpVersion11 HttpVersion = 11
	// HttpVersion2 is HTTP/2.
	HttpVersion2 HttpVersion = 20
	// HttpVersion3 is HTTP/3.
	HttpVersion3 HttpVersion = 30
)

// String returns the name of the constant, such as "HttpVersion2", or
// "HttpVersion(n)" for a value without one.
func (v HttpVersion) String() string {
	switch v {
	case HttpVersionUnknown:
		return "HttpVersionUnknown"
	case HttpVersion10:
		return "HttpVersion10"
	case HttpVersion11:
		return "HttpVersion11"
	case HttpVersion2:
		return "HttpVersion2"
	case HttpVersion3:
		return "HttpVersion3"
	default:
		return fmt.Sprintf("HttpVersion(%d)", int32(v))
	}
}

// OpState is the state of an asynchronous operation in the library. The methods
// that take a context wait for their operations themselves, so an OpState only
// shows up in the text of an error about an unexpected state.
type OpState int32

const (
	// OpInProgress means the operation is still running.
	OpInProgress OpState = 0
	// OpCompletedOK means the operation succeeded.
	OpCompletedOK OpState = 1
	// OpCompletedErr means the operation failed.
	OpCompletedErr OpState = 2
	// OpCancelled means the operation was cancelled.
	OpCancelled OpState = 3
	// OpConsumed means the result of the operation was already taken.
	OpConsumed OpState = 4
)

// String returns the name of the constant, such as "OpCompletedOK", or
// "OpState(n)" for a value without one.
func (s OpState) String() string {
	switch s {
	case OpInProgress:
		return "OpInProgress"
	case OpCompletedOK:
		return "OpCompletedOK"
	case OpCompletedErr:
		return "OpCompletedErr"
	case OpCancelled:
		return "OpCancelled"
	case OpConsumed:
		return "OpConsumed"
	default:
		return fmt.Sprintf("OpState(%d)", int32(s))
	}
}

// AcceptEncoding is a set of content encodings, combined with |, that a request
// announces in Accept-Encoding and decodes in responses.
type AcceptEncoding uint8

const (
	// AcceptEncodingGzip is gzip.
	AcceptEncodingGzip AcceptEncoding = 0x01
	// AcceptEncodingBr is Brotli.
	AcceptEncodingBr AcceptEncoding = 0x02
	// AcceptEncodingDeflate is deflate.
	AcceptEncodingDeflate AcceptEncoding = 0x04
	// AcceptEncodingZstd is Zstandard.
	AcceptEncodingZstd AcceptEncoding = 0x08
)

// String returns the names of the encodings in e joined by "|", such as
// "AcceptEncodingGzip|AcceptEncodingBr", or "AcceptEncoding(0)" for none.
func (e AcceptEncoding) String() string {
	if e == 0 {
		return "AcceptEncoding(0)"
	}

	var parts []string
	if e&AcceptEncodingGzip != 0 {
		parts = append(parts, "AcceptEncodingGzip")
	}
	if e&AcceptEncodingBr != 0 {
		parts = append(parts, "AcceptEncodingBr")
	}
	if e&AcceptEncodingDeflate != 0 {
		parts = append(parts, "AcceptEncodingDeflate")
	}
	if e&AcceptEncodingZstd != 0 {
		parts = append(parts, "AcceptEncodingZstd")
	}

	known := AcceptEncodingGzip | AcceptEncodingBr | AcceptEncodingDeflate | AcceptEncodingZstd
	if extra := e &^ known; extra != 0 {
		parts = append(parts, fmt.Sprintf("AcceptEncoding(0x%02x)", uint8(extra)))
	}

	return strings.Join(parts, "|")
}

// DnsConfig selects a built-in DNS resolver for ClientBuilder.SetDNS.
type DnsConfig int32

const (
	// DnsSystem is the operating system's resolver, the default.
	DnsSystem DnsConfig = 0
	// DnsGoogle is Google Public DNS, 8.8.8.8 and 8.8.4.4, over UDP.
	DnsGoogle DnsConfig = 1
	// DnsGoogleHTTPS is Google Public DNS over HTTPS. It needs a library built
	// with DNS-over-HTTPS support; with one built without it, as the embedded
	// libraries are, lookups fail.
	DnsGoogleHTTPS DnsConfig = 2
	// DnsCloudflare is Cloudflare DNS, 1.1.1.1 and 1.0.0.1, over UDP.
	DnsCloudflare DnsConfig = 3
	// DnsCloudflareHTTPS is Cloudflare DNS over HTTPS, with the same
	// requirement as DnsGoogleHTTPS.
	DnsCloudflareHTTPS DnsConfig = 4
	// DnsQuad9 is Quad9 DNS, 9.9.9.9, over UDP, which validates DNSSEC.
	DnsQuad9 DnsConfig = 5
	// DnsQuad9HTTPS is Quad9 DNS over HTTPS, with the same requirement as
	// DnsGoogleHTTPS.
	DnsQuad9HTTPS DnsConfig = 6
)

// String returns the name of the constant, such as "DnsSystem", or
// "DnsConfig(n)" for a value without one.
func (d DnsConfig) String() string {
	switch d {
	case DnsSystem:
		return "DnsSystem"
	case DnsGoogle:
		return "DnsGoogle"
	case DnsGoogleHTTPS:
		return "DnsGoogleHTTPS"
	case DnsCloudflare:
		return "DnsCloudflare"
	case DnsCloudflareHTTPS:
		return "DnsCloudflareHTTPS"
	case DnsQuad9:
		return "DnsQuad9"
	case DnsQuad9HTTPS:
		return "DnsQuad9HTTPS"
	default:
		return fmt.Sprintf("DnsConfig(%d)", int32(d))
	}
}

// RotationStrategy is the order in which a pool takes the proxies of its list.
type RotationStrategy int32

const (
	// RotationRoundRobin takes the proxies in turn, the default.
	RotationRoundRobin RotationStrategy = 0
	// RotationRandom takes a proxy at random each time.
	RotationRandom RotationStrategy = 1
)

// String returns the name of the constant, such as "RotationRandom", or
// "RotationStrategy(n)" for a value without one.
func (r RotationStrategy) String() string {
	switch r {
	case RotationRoundRobin:
		return "RotationRoundRobin"
	case RotationRandom:
		return "RotationRandom"
	default:
		return fmt.Sprintf("RotationStrategy(%d)", int32(r))
	}
}

// RandomizeMode selects the fingerprint randomization tier passed to
// ClientBuilder.SetRandomize. Off and ExtensionOrder are always available;
// Recombine and Full require a library built with the synthetic-fp feature,
// otherwise SetRandomize returns an error.
type RandomizeMode int32

const (
	// RandomizeOff (Tier 0) emits the preset's fingerprint as-is.
	RandomizeOff RandomizeMode = 0
	// RandomizeExtensionOrder (Tier 1) forces per-connection TLS
	// extension-order permutation, drifting JA3 while staying a real browser.
	RandomizeExtensionOrder RandomizeMode = 1
	// RandomizeRecombine (Tier 3a) synthesizes a per-session identity by
	// recombining the real-preset corpus across the selected layers.
	RandomizeRecombine RandomizeMode = 2
	// RandomizeFull (Tier 3b) is RandomizeRecombine plus out-of-corpus H2/QUIC
	// values on the advertise-only layers.
	RandomizeFull RandomizeMode = 3
)

// String returns the name of the constant, such as "RandomizeOff", or
// "RandomizeMode(n)" for a value without one.
func (m RandomizeMode) String() string {
	switch m {
	case RandomizeOff:
		return "RandomizeOff"
	case RandomizeExtensionOrder:
		return "RandomizeExtensionOrder"
	case RandomizeRecombine:
		return "RandomizeRecombine"
	case RandomizeFull:
		return "RandomizeFull"
	default:
		return fmt.Sprintf("RandomizeMode(%d)", int32(m))
	}
}

// FingerprintLayers is a bitmask selecting which fingerprint layers a synthetic
// randomization mode (RandomizeRecombine/RandomizeFull) varies. OR the bits
// together; the zero value (FingerprintLayersAll) means "all layers", the safe
// default. Ignored for RandomizeOff and RandomizeExtensionOrder.
type FingerprintLayers uint32

const (
	// FingerprintLayersAll (the zero value) synthesizes every layer — the safe
	// "no layer left constant" default.
	FingerprintLayersAll FingerprintLayers = 0
	// LayerTLS selects the TLS ClientHello (JA3/JA4); also drives QUIC-native TLS.
	LayerTLS FingerprintLayers = 1
	// LayerH2 selects the HTTP/2 fingerprint (SETTINGS + pseudo-header order).
	LayerH2 FingerprintLayers = 2
	// LayerQUIC selects the QUIC transport params + HTTP/3 fingerprint (needs quic-h3).
	LayerQUIC FingerprintLayers = 4
)

// CookieAttrs controls optional attributes when inserting a cookie into a session jar.
// Empty Path or Domain values are omitted.
type CookieAttrs struct {
	// Path is the cookie's path; "" takes the default path of the URL.
	Path string
	// Domain is the domain the cookie applies to; "" makes it host-only.
	Domain string
	// Secure limits the cookie to HTTPS requests.
	Secure bool
	// HTTPOnly marks the cookie HttpOnly.
	HTTPOnly bool
}

// Cookie is a name/value pair, either from a response Set-Cookie header or
// from a session cookie jar.
//
// This is deliberately not net/http.Cookie: these sources only report the
// name and the value, so every other attribute field would be permanently
// zero and read as "not set" rather than "not reported by the library". The
// JSON tags match the payload of lk_session_get_cookies_json. For a session
// cookie's attributes, see CookieInfo.
type Cookie struct {
	// Name is the cookie name.
	Name string `json:"name"`
	// Value is the cookie value.
	Value string `json:"value"`
}

// CookieInfo is a cookie from a session jar together with the attributes that
// decide when it is sent, as returned by Session.GetCookiesWithAttrs and
// Session.GetAllCookies. Two cookies sharing a name at different paths are two
// entries here, told apart by Path. The JSON tags match the library payload.
type CookieInfo struct {
	// Name is the cookie name.
	Name string `json:"name"`
	// Value is the cookie value.
	Value string `json:"value"`
	// Domain is the domain the cookie is scoped to, or "" if the library
	// reports none.
	Domain string `json:"domain"`
	// HostOnly is true when the cookie matches Domain exactly because the
	// Set-Cookie carried no Domain attribute, and false when subdomains match.
	HostOnly bool `json:"host_only"`
	// Path is the Path attribute, or the default path derived from the request
	// URL when the server sent none.
	Path string `json:"path"`
	// Secure reports whether the cookie is sent over HTTPS only.
	Secure bool `json:"secure"`
	// HTTPOnly reports whether the cookie is marked HttpOnly.
	HTTPOnly bool `json:"http_only"`
	// SameSite is "Strict", "Lax" or "None", or "" when the cookie carries no
	// SameSite attribute.
	SameSite string `json:"same_site"`
	// ExpiresUnix is the expiry in Unix seconds, or nil for a session cookie —
	// one with neither Expires nor Max-Age, dropped when the session ends.
	ExpiresUnix *int64 `json:"expires_unix"`
}

// IsPersistent reports whether the cookie has an expiry and so should survive
// a restart, as opposed to a session cookie.
func (c CookieInfo) IsPersistent() bool {
	return c.ExpiresUnix != nil
}

// Redirect is one hop of a response redirect chain.
type Redirect struct {
	// URL is the URL that answered with the redirect.
	URL string
	// Status is the status code of the redirect.
	Status int
}

// PreferredHTTPVersion selects the per-request protocol preference applied by
// Request.SetPreferredHTTPVersion. It mirrors lk_preferred_http_version_t.
type PreferredHTTPVersion int32

const (
	// PreferredHTTPVersionAuto leaves the choice to the session.
	PreferredHTTPVersionAuto PreferredHTTPVersion = 0
	// PreferredHTTPVersionHTTP1Only uses HTTP/1.1 only.
	PreferredHTTPVersionHTTP1Only PreferredHTTPVersion = 10
	// PreferredHTTPVersionHTTP2Only uses HTTP/2 only.
	PreferredHTTPVersionHTTP2Only PreferredHTTPVersion = 20
	// PreferredHTTPVersionHTTP3Only uses HTTP/3 only.
	PreferredHTTPVersionHTTP3Only PreferredHTTPVersion = 30
	// PreferredHTTPVersionHTTP3WithFallback prefers HTTP/3 and falls back to
	// HTTP over TCP when QUIC fails.
	PreferredHTTPVersionHTTP3WithFallback PreferredHTTPVersion = 31
)

// String returns the name of the constant, such as "PreferredHTTPVersionAuto",
// or "PreferredHTTPVersion(n)" for a value without one.
func (v PreferredHTTPVersion) String() string {
	switch v {
	case PreferredHTTPVersionAuto:
		return "PreferredHTTPVersionAuto"
	case PreferredHTTPVersionHTTP1Only:
		return "PreferredHTTPVersionHTTP1Only"
	case PreferredHTTPVersionHTTP2Only:
		return "PreferredHTTPVersionHTTP2Only"
	case PreferredHTTPVersionHTTP3Only:
		return "PreferredHTTPVersionHTTP3Only"
	case PreferredHTTPVersionHTTP3WithFallback:
		return "PreferredHTTPVersionHTTP3WithFallback"
	default:
		return fmt.Sprintf("PreferredHTTPVersion(%d)", int32(v))
	}
}

// Socks5UDPProbeMode selects how Client.Socks5UDPProbe exercises a SOCKS5 proxy.
// It mirrors lk_socks5_udp_probe_mode_t.
type Socks5UDPProbeMode int32

const (
	// Socks5UDPProbeAssociateOnly performs only the UDP ASSOCIATE handshake.
	Socks5UDPProbeAssociateOnly Socks5UDPProbeMode = 0
	// Socks5UDPProbeDNSRoundTrip additionally sends a DNS query through the relay.
	Socks5UDPProbeDNSRoundTrip Socks5UDPProbeMode = 1
)

// String returns the name of the constant, such as
// "Socks5UDPProbeDNSRoundTrip", or "Socks5UDPProbeMode(n)" for a value without
// one.
func (m Socks5UDPProbeMode) String() string {
	switch m {
	case Socks5UDPProbeAssociateOnly:
		return "Socks5UDPProbeAssociateOnly"
	case Socks5UDPProbeDNSRoundTrip:
		return "Socks5UDPProbeDNSRoundTrip"
	default:
		return fmt.Sprintf("Socks5UDPProbeMode(%d)", int32(m))
	}
}

// Socks5UDPProbePhase reports how far a SOCKS5 UDP probe progressed.
// It mirrors lk_socks5_udp_probe_phase_t.
type Socks5UDPProbePhase int32

const (
	// Socks5UDPProbePhaseNotSocks5 means the proxy is not a SOCKS5 proxy, so
	// nothing was tried.
	Socks5UDPProbePhaseNotSocks5 Socks5UDPProbePhase = 0
	// Socks5UDPProbePhaseUDPAssociate means the result was decided at the UDP
	// ASSOCIATE command.
	Socks5UDPProbePhaseUDPAssociate Socks5UDPProbePhase = 1
	// Socks5UDPProbePhaseUDPRoundTrip means the result was decided by the DNS
	// query through the relay.
	Socks5UDPProbePhaseUDPRoundTrip Socks5UDPProbePhase = 2
)

// String returns the name of the constant, such as
// "Socks5UDPProbePhaseUDPAssociate", or "Socks5UDPProbePhase(n)" for a value
// without one.
func (p Socks5UDPProbePhase) String() string {
	switch p {
	case Socks5UDPProbePhaseNotSocks5:
		return "Socks5UDPProbePhaseNotSocks5"
	case Socks5UDPProbePhaseUDPAssociate:
		return "Socks5UDPProbePhaseUDPAssociate"
	case Socks5UDPProbePhaseUDPRoundTrip:
		return "Socks5UDPProbePhaseUDPRoundTrip"
	default:
		return fmt.Sprintf("Socks5UDPProbePhase(%d)", int32(p))
	}
}

// Socks5UDPProbeSupport summarizes the UDP relay support detected by a probe.
// It mirrors lk_socks5_udp_probe_support_t.
type Socks5UDPProbeSupport int32

const (
	// Socks5UDPSupportNotSocks5 means the proxy is not a SOCKS5 proxy.
	Socks5UDPSupportNotSocks5 Socks5UDPProbeSupport = 0
	// Socks5UDPSupportAssociateOK means UDP ASSOCIATE succeeded; the relay was
	// not tested.
	Socks5UDPSupportAssociateOK Socks5UDPProbeSupport = 1
	// Socks5UDPSupportRelayOK means a DNS query made it through the relay and
	// back.
	Socks5UDPSupportRelayOK Socks5UDPProbeSupport = 2
	// Socks5UDPSupportUnsupported means the proxy refused UDP ASSOCIATE as a
	// command it does not support.
	Socks5UDPSupportUnsupported Socks5UDPProbeSupport = 3
	// Socks5UDPSupportFailed means the probe failed for another reason, such as
	// a timeout or an error.
	Socks5UDPSupportFailed Socks5UDPProbeSupport = 4
)

// String returns the name of the constant, such as "Socks5UDPSupportRelayOK",
// or "Socks5UDPProbeSupport(n)" for a value without one.
func (s Socks5UDPProbeSupport) String() string {
	switch s {
	case Socks5UDPSupportNotSocks5:
		return "Socks5UDPSupportNotSocks5"
	case Socks5UDPSupportAssociateOK:
		return "Socks5UDPSupportAssociateOK"
	case Socks5UDPSupportRelayOK:
		return "Socks5UDPSupportRelayOK"
	case Socks5UDPSupportUnsupported:
		return "Socks5UDPSupportUnsupported"
	case Socks5UDPSupportFailed:
		return "Socks5UDPSupportFailed"
	default:
		return fmt.Sprintf("Socks5UDPProbeSupport(%d)", int32(s))
	}
}
