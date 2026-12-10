<h1 align="center">lkrequest-go</h1>

<p align="center">
  <strong>A Go HTTP client with byte-level TLS, HTTP/2, and HTTP/3 fingerprint control, powered by Rust.</strong>
</p>

<p align="center">
  Browser presets · HTTP/3 &amp; QUIC · Proxies &amp; pools · Dual engine (purego / cgo) · No C compiler required
</p>

<p align="center">
  <a href="https://github.com/EZXLabs/lkrequest-go/actions/workflows/ci.yml"><img alt="CI" src="https://img.shields.io/github/actions/workflow/status/EZXLabs/lkrequest-go/ci.yml?branch=main&style=flat-square&label=CI"></a>
  <a href="https://pkg.go.dev/github.com/EZXLabs/lkrequest-go/lkrequest"><img alt="Go Reference" src="https://img.shields.io/badge/pkg.go.dev-reference-007D9C?style=flat-square&logo=go&logoColor=white"></a>
  <img alt="Go 1.21 or later" src="https://img.shields.io/badge/go-%E2%89%A5%201.21-00ADD8?style=flat-square&logo=go&logoColor=white">
  <img alt="Powered by Rust" src="https://img.shields.io/badge/powered%20by-Rust-CE422B?style=flat-square&logo=rust&logoColor=white">
  <img alt="Platforms: Linux, macOS and Windows" src="https://img.shields.io/badge/platform-linux%20%7C%20macos%20%7C%20windows-lightgrey?style=flat-square">
  <a href="LICENSE"><img alt="License: Apache-2.0" src="https://img.shields.io/badge/license-Apache--2.0-blue?style=flat-square"></a>
</p>

<p align="center">
  <a href="#installation">Installation</a> ·
  <a href="#quick-start">Quick Start</a> ·
  <a href="#examples">Examples</a> ·
  <a href="CHANGELOG.md">Changelog</a> ·
  <a href="README-zh.md">简体中文</a>
</p>

`lkrequest-go` is the Go binding for [`lkrequest-rs`](https://github.com/EZXLabs/lkrequest-rs), giving you **wire-level control** over TLS, HTTP/2, and HTTP/3 (QUIC) fingerprints. It wraps the `lkrequest-ffi` C ABI behind a thin, idiomatic Go API:

- **`Client`** — immutable, concurrency-safe configuration (fingerprint, TLS, timeouts, limits)
- **`Session`** — connection pool, proxy, redirect, retry, and cookie state (safe to share across goroutines)
- **`Request`** — single-owner, consume-on-send request builder (reuse via `Clone()`)
- **`Response` / `StreamingResponse`** — buffered and streaming (`io.ReadCloser`) reads

> **Responsible use:** Use this project only on systems and targets you are authorized to test.

## Highlights

- **Browser presets & custom profiles** — Chrome 131 & 144–159, Firefox 133/147/156, and Safari 18/26 presets by name; export, edit, and reload complete v2 profile bundles (`ExportPresetJSON` / `SetPresetJSON` / `SetPresetFile`), replace individual layers, or extract editable TLS profiles from captured ClientHellos (`ExtractTLSProfileJSON`).
- **Fingerprint randomization** — Per-connection TLS extension-order jitter (`RandomizeExtensionOrder`, drifts JA3 while staying a real browser) and cross-layer synthetic identities (`RandomizeRecombine` / `RandomizeFull`, requires a `synthetic-fp` library).
- **HTTP/1.1, HTTP/2 & HTTP/3 (QUIC)** — Alt-Svc discovery, per-session and per-request protocol preferences, H3 header order, per-request legacy HTTP/2 priority weight, header/cookie ordering across all three layers, and configurable HTTP/1.1 header casing.
- **Dual binding engine** — Default `purego` embeds the native shared library for `linux/amd64`, `windows/amd64`, and `darwin/arm64` with **no C compiler required**; `-tags lkcgo` links the bundled shared library via CGo.
- **Sessions, cookies & uploads** — Isolated cookie jars with attribute-aware getters/setters (`SetCookieWithAttrs` / `GetCookiesWithAttrs` / `GetAllCookies`) and Chrome wire ordering, Chrome-accurate multipart uploads (`----WebKitFormBoundary`), streaming `io.ReadCloser` downloads, automatic gzip/br/deflate/zstd decompression, and `Preconnect` / `PreconnectAsync`.
- **Proxies & pools** — Per-session and per-request proxies, `ProxyPool` and `SessionPool` with rotation, health checks, and bad-proxy cooldowns; static HTTP auth headers (`Preshared`, `PrivateToken`, `Bearer`, …) via `ProxyConfig`; SOCKS5 UDP relay probing; and experimental MASQUE (`masque://`) CONNECT-UDP tunnels.
- **TLS, certificates & DNS** — Custom CAs, verify toggle, native roots, ECH, NSS TLS keylog, Trust Anchor Identifiers (`0xca34`) advertisement and recovery, TLS session cache TTL/toggle, and built-in DoH resolvers (Google / Cloudflare / Quad9) or custom DNS callbacks.
- **Reliability & observability** — Per-phase, total, and response read-idle timeouts (each individually disableable), fixed/exponential retries, hierarchical connect/HTTP attempt limits with JSON attempt summaries, `context.Context` cancellation and async channels, per-phase `DiagnosticsJSON()`, structured `*LkError`, and file or callback logging.

## Installation

```bash
go get github.com/EZXLabs/lkrequest-go/lkrequest@latest
```

```go
import "github.com/EZXLabs/lkrequest-go/lkrequest"
```

Requires **Go 1.21+**. The default `purego` engine embeds the native library for `linux/amd64`, `windows/amd64`, and `darwin/arm64`, so no C compiler or separate native installation is needed.

## Quick Start

Top-level helpers use a process-wide default client:

```go
resp, err := lkrequest.Get("https://httpbin.org/get")
if err != nil {
	log.Fatal(err)
}
defer resp.Close()

fmt.Println(resp.StatusCode())
fmt.Println(resp.String())
```

The full `Client → Session → Request → Response` flow (close handles promptly with `defer`):

```go
client, err := lkrequest.NewClient("chrome_155") // or NewDefaultClient()
if err != nil {
	log.Fatal(err)
}
defer client.Close()

session, err := lkrequest.NewSession(client)
if err != nil {
	log.Fatal(err)
}
defer session.Close()

resp, err := session.Get("https://httpbin.org/get").Send()
if err != nil {
	log.Fatal(err)
}
defer resp.Close()

fmt.Println(resp.StatusCode(), resp.Header("content-type"))
```

## Requests, Sessions & Timeouts

### Building & sending requests

`Session` has one helper per HTTP verb. Each returns a `*Request` to chain setters onto, so a construction failure travels with the request and is reported by `Send()` rather than needing its own error check.

```go
resp, err := session.Get("https://httpbin.org/get").Send()

// Get / Post / Put / Delete / Head / Patch / Options,
// plus Request(method, url) for anything else.
resp, err = session.Request("PROPFIND", "https://example.com/dav").Send()
```

`NewRequest(session, method, url)` is the same construction with the error returned up front. `SessionPoolGuard` carries the same set of helpers.

`Request` is **consume-on-send** — chain setters, then send. Reuse via `Clone()`.

```go
resp, err := session.Post("https://httpbin.org/post").
	AddHeader("accept", "application/json").
	AddQuery("page", "1").
	SetBearerAuth("my-token").                     // or SetBasicAuth(user, pass)
	SetJSON(map[string]string{"hello": "world"}).  // marshals with encoding/json
	Send()                                         // SetJSONBody takes a pre-encoded document
```

Cancelable and async sends:

```go
resp, err := req.SendWithContext(ctx)          // honors context cancellation
respCh, errCh := req.SendAsync(ctx)            // runs in a goroutine, returns channels
```

### Custom client

`ClientBuilder` is a chained builder; setter errors surface at `Build()`.

```go
client, err := lkrequest.NewClientBuilder().
	SetPreset("chrome_155").
	SetVerify(true).
	SetUseNativeCerts(true).
	AddDefaultHeader("Accept-Language", "en-US").
	SetTimeoutTotal(30000).             // milliseconds
	SetMaxConnectionsPerSession(16).
	SetFallbackH2ToH1(true).
	Build()
```

HTTP/1.1 requests spell header names in Title-Case (`Content-Type`) by default. `SetHTTP1TitleCaseHeaders(false)` sends them in lowercase (`content-type`), default headers and generated ones such as `content-length` too; only `Host` stays capitalized. Either way the spelling given to `AddHeader` is not kept. HTTP/2 and HTTP/3 always send lowercase names.

```go
client, err := lkrequest.NewClientBuilder().
	SetHTTP1TitleCaseHeaders(false). // HTTP/1.1 only
	Build()
```

### Timeouts, replays and the session cache

Every deadline can be turned off. The total timeout, 120 seconds by default, covers a request from connecting to the end of its body, streaming bodies included; `SetTimeoutDNS`, `SetTimeoutTCPConnect`, `SetTimeoutTLSHandshake`, `SetTimeoutTTFB` and `SetTimeoutQUICConnect` bound its phases, and `SetTimeoutReadIdle` (off by default) how long each read of a body may wait for data. Each has a `DisableTimeout…` counterpart, and calling the setter again turns it back on; `0` times out at once rather than disabling.

```go
client, err := lkrequest.NewClientBuilder().
	DisableTimeoutTotal().     // a long-lived stream…
	SetTimeoutReadIdle(45000). // …that may not stall for 45 s
	Build()
```

A request is not sent again when its pooled connection closes before an answer, and HTTP/2 does not fall back to HTTP/1.1, unless the client enables `SetRetryOnConnectionClose(true)` or `SetFallbackH2ToH1(true)`. Session retry policies (`SetRetryFixed`, `SetRetryExponential`) are configured apart from these.

TLS and QUIC sessions are cached for resumption. `SetTLSSessionCacheEnabled(false)` makes every new connection a full handshake, `SetTLSSessionCacheTTL(ms)` limits how long a session may be resumed (`0` caches none), and `ResetTLSSessionCacheTTL()` restores the default lifetimes.

### Session configuration & retry

```go
session, err := lkrequest.NewSessionBuilder(client).
	SetProxy("socks5://user:pass@host:1080").
	SetMaxRedirects(5).
	SetHTTP2Only().
	SetDefaultAcceptEncoding(lkrequest.AcceptEncodingGzip | lkrequest.AcceptEncodingBr).
	SetRetryExponential(3, 50, 500, true). // maxRetries, baseMs, maxMs, jitter
	Build()

// Fixed interval instead: SetRetryFixed(2, 100)  // maxRetries, intervalMs
```

### Attempt limits and summaries

Two optional caps bound what a single request may cost. `SetConnectAttemptLimit` caps the TCP and QUIC connections it may start: failed starts and the losers of a race count, reusing a pooled connection does not, and a request over the cap fails with `ErrResourceLimitExceeded`. `SetExtraHTTPAttemptLimit` caps how many times it may be sent again while recovering from a failure; the first submission and redirects do not count. Set on a `ClientBuilder` they apply to each request of the client, not as a shared quota; a `SessionBuilder` or a `Request` may only tighten what it inherits, and a looser value is reported by `Build()` or `Send()`. Neither enables a retry or sets a deadline.

```go
client, err := lkrequest.NewClientBuilder().
	SetRetryOnConnectionClose(true).
	SetExtraHTTPAttemptLimit(2).
	Build()
// …
resp, err := session.Get(url).
	SetConnectAttemptLimit(1).
	EnableAttemptSummary(true).
	Send()
fmt.Println(resp.AttemptSummaryJSON())
// {"connect_initiations":1,"http_submissions":1,"extra_http_submissions":0,"outcome":"succeeded",…}
```

`ConnectAttemptLimit()` and `ExtraHTTPAttemptLimit()`, on the builders, `Client`, `Session` and `Request`, report an `AttemptLimit`: the value set at that level, the one in force and the `Scope` it comes from. `AttemptSummaryJSON()` on a `Response`, `StreamingResponse` or `LkError` returns the summary `EnableAttemptSummary(true)` asked for — submissions, connection starts, recoveries, the limits in force and, after a failure, the `denial_reason` — and `""` for a request without one.

### Cookies

```go
session.SetCookie("https://example.com", "token", "abc123")
session.SetCookieWithAttrs("https://example.com", "sid", "xyz", lkrequest.CookieAttrs{
	Path: "/api", Domain: "example.com", Secure: true, HTTPOnly: true,
})
val, _ := session.GetCookie("https://example.com", "token")
jar, _ := session.GetCookies("https://example.com") // []Cookie; GetCookiesJSON returns the raw payload

// With attributes: domain, path, Secure, HttpOnly, SameSite and expiry (nil for a session cookie)
scoped, _ := session.GetCookiesWithAttrs("https://example.com/api") // []CookieInfo, longest path first
all, _ := session.GetAllCookies()                                   // every domain, oldest first — the view to persist

req.SetCookieOverride("token", "fresh-value") // per-request override of the jar
```

### Multipart upload

```go
mp := lkrequest.NewMultipart().
	AddText("title", "report").
	AddFile("document", "report.pdf", "application/pdf", pdfBytes)
req.SetMultipart(mp) // transfers ownership; the request can no longer be cloned
```

### Streaming responses

```go
stream, err := req.SendStreaming()
if err != nil {
	log.Fatal(err)
}
defer stream.Close()

body, err := io.ReadAll(stream) // StreamingResponse implements io.ReadCloser
```

## Browser Presets & Fingerprints

| Family | Presets | TLS & HTTP/2 | QUIC / HTTP/3 |
| --- | --- | --- | --- |
| **Chrome** | `chrome_131`, `chrome_144`–`chrome_159` | Supported | Requires `quic-h3` library |
| **Firefox** | `firefox_133`, `firefox_147`, `firefox_156` | Supported | Not provided |
| **Safari** | `safari_18`, `safari_26` | Supported | Not provided |

Call `ListPresetsJSON()` to enumerate every preset supported by the loaded library. Presets set fingerprints and header **order**; set `User-Agent`, `Accept-Language`, and other browser header values explicitly.

### Browser fingerprints & randomization

```go
presets, _ := lkrequest.ListPresetsJSON()            // enumerate available presets
detail, _ := lkrequest.GetPresetDetailJSON("chrome_155")

// Tier 1 — per-connection JA3 jitter, always available, still a real browser
client, _ := lkrequest.NewClientBuilder().
	SetRandomize(lkrequest.RandomizeExtensionOrder, lkrequest.FingerprintLayersAll).
	Build()
```

`RandomizeRecombine` / `RandomizeFull` synthesize non-browser fingerprints (for blocklist targets) and require a library built with the `synthetic-fp` feature; otherwise `SetRandomize` returns an error.

A request can override the weight its HTTP/2 HEADERS frame carries in the legacy priority field, for a request the browser weighs differently from the preset's default. It leaves the `priority` header alone; HTTP/1.1 and HTTP/3 ignore it.

```go
resp, err := session.Get("https://example.com/").
	SetH2PriorityWeight(21). // the wire value, 0-255 (weight 22)
	Send()
```

### Custom profiles and profile bundles

A fingerprint can come from data instead of a preset name. `ExportPresetJSON` writes a built-in preset as a complete profile bundle: a JSON document (`"format": "lkrequest-profile-bundle"`, `"schema_version": 2`) holding every layer a preset does, HTTP/2 runtime behaviour and protocol policy included, which `SetPresetJSON` or `SetPresetFile` loads back, edited or not.

```go
bundle, err := lkrequest.ExportPresetJSON("chrome_157") // edit, store, ship
client, err := lkrequest.NewClientBuilder().
	SetPresetJSON(bundle). // or SetPresetFile("chrome-157.json")
	Build()
```

Single layers can be replaced on top of a preset or a bundle with native profile JSON, in the form `FingerprintInfoJSON()` reports for the layer: `SetTLSProfileJSON`, `SetH2ProfileJSON` (data fields only, so the preset's HTTP/2 runtime behaviour gives way to the baseline), `SetQUICTLSProfileJSON`, and `ClearQUICFingerprint` to make QUIC use the TCP TLS profile. They take precedence over the preset or bundle whichever is called first, and an empty string hands the layer back.

- Inputs are limited to 1 MiB and validated, and `Build()` reports what the library rejects. A bundle error is an `LkError` (`ErrInvalidConfig`, `ErrResourceLimitExceeded` or `ErrIO`) whose `DiagnosticsJSON()` carries a `preset_error`: a stable `code`, the JSON Pointer `path` and a `message`.
- `SetPreset` after `SetPresetJSON` replaces the bundle, and `SetPresetJSON("")` removes it. A bundle cannot change proxy, CA or verification settings, and loading reads nothing but the file you name.
- `FingerprintInfoJSON()` reports the QUIC TLS profile as `quic_tls`, `null` when QUIC uses the TCP one.
- Loading a bundle reproduces its fields; that alone does not make a fingerprint match a browser on the wire.

`ExtractTLSProfileJSON` builds a TLS profile from a captured ClientHello: the handshake message, or the complete TLS records carrying it, reassembled from the TCP stream (a PCAP file is not accepted). It returns the editable `profile`, the `observed` fields with each extension's raw payload in the order sent, and `requires_review` notes on what one capture cannot establish, such as extension shuffling, padding, ECH and session resumption. Review those notes, then load the `profile` object:

```go
doc, err := lkrequest.ExtractTLSProfileJSON("captured", clientHello) // clientHello []byte
var extracted struct {
	Profile        json.RawMessage   `json:"profile"`
	RequiresReview []json.RawMessage `json:"requires_review"`
}
err = json.Unmarshal([]byte(doc), &extracted)
client, err := lkrequest.NewClientBuilder().
	SetPreset("chrome_159").                      // HTTP/2, QUIC and header order
	SetTLSProfileJSON(string(extracted.Profile)). // TLS from the capture
	Build()
```

Only the TLS layer is extracted, and the profile is not a byte-for-byte copy of the capture: the other layers still come from the preset, and builder settings such as ECH, session resumption and randomization apply as before.

### Trust Anchor Identifiers

Chrome presets advertise trust anchor identifiers, IDs of the roots the client accepts, in the TLS `trust_anchors` extension (draft-ietf-tls-trust-anchor-ids). By default a client sends the list its preset carries, as the browser does, and does nothing more with it. `SetTrustAnchorPolicy` can instead send the IDs of the roots the client trusts, and let a request reconnect once when its handshake fails after the server named the roots it can serve. None of this changes which certificates are trusted.

```go
client, err := lkrequest.NewClientBuilder().
	SetPreset("chrome_157").
	SetTrustAnchorPolicy(lkrequest.TrustAnchorPolicy{
		Advertisement: lkrequest.TrustAnchorAdvertiseTrusted,
		Recovery:      lkrequest.TrustAnchorRecoveryOnce,
	}).
	Build()

// A private root: trust it as usual, then bind the ID its deployment assigned.
identity, err := lkrequest.TrustAnchorIdentity(rootDER)
client, err = lkrequest.NewClientBuilder().
	AddCACertMemory(rootDER).
	AddTrustAnchorBinding(identity, "81fd5901").
	Build()
```

- `Build()` reports, as `ErrInvalidConfig`, a policy it cannot honour. Recovery needs certificate verification and cannot combine with `SetFallbackProxyToDirect`. Any policy but the zero value needs a preset whose TLS profiles carry the extension (Chrome's do; Firefox's and Safari's do not), and rules out synthetic TLS randomization. A binding must name a root the client trusts.
- `DiagnosticsJSON()` of a response or an `LkError` carries a `trust_anchor` object for the TLS connection the request opened: the requested and available IDs, `verified_anchor` (the `TrustAnchorIdentity` of the root that verified the chain), `authenticated`, `recovered`, and the failed first attempt as `previous_attempt`. It is `null` for a request on a pooled connection.
- A recovery that fails too ends the request with an error that is not retryable. So does any handshake failure after the server listed its trust anchors, with or without recovery.

## Proxies & Pools

### Proxy pool & session pool

```go
// Proxy pool — rotates URLs, marks bad proxies
pool, err := lkrequest.NewProxyPoolBuilder().
	AddProxies([]string{"socks5://p1:1080", "http://p2:8080"}).
	SetRotation(lkrequest.RotationRoundRobin).
	Build()
guard, _ := pool.Acquire()
defer guard.Close()
proxyURL := guard.URL()

// Session pool — each session bound to a different proxy
sp, err := lkrequest.NewSessionPoolBuilder(client).
	AddProxy("http://p1:8080").
	SetMaxSessions(8).
	Build()
g, _ := sp.Acquire()
defer g.Close()
poolReq, _ := g.NewRequest("GET", "https://example.com")
```

A pool with proxies never falls back to a direct connection. While every proxy is cooling down, `Acquire` waits for one to recover; once every proxy is removed for good, it waits forever. Bound the wait with `AcquireAsync(ctx)`, which gives up when `ctx` ends. Only a pool built without any proxy hands out direct leases, whose `URL()` is `""`. After `SessionPool.MarkBad(g)`, closing `g` discards its session instead of returning it to the idle pool.

### Proxy credentials beyond username/password

A proxy URL only carries a username and password. `ProxyConfig` also takes a static HTTP credential and the header it travels in:

```go
proxy, err := lkrequest.ParseProxyConfig("https://proxy.example:443")
if err != nil {
	log.Fatal(err)
}
defer proxy.Close() // builders copy the config

proxy.SetHTTPAuth("Preshared", "<psk>"). // sent as "Preshared <psk>"
	SetAuthHeader(lkrequest.ProxyAuthHeaderAuthorization) // default: Proxy-Authorization

session, err := lkrequest.NewSessionBuilder(client).SetProxyConfig(proxy).Build()
// or pool it: lkrequest.NewProxyPoolBuilder().AddProxyConfig(proxy)
```

`proxy.Identity()` is the key `ProxyPool.MarkBad` expects — a proxy URL is not. The mark is in effect when `MarkBad` returns.

### MASQUE (experimental)

> **Experimental.** MASQUE support is experimental upstream and in this binding. Its API and proxy interoperability may change without a deprecation period.

A `masque://` proxy carries the QUIC connection to the origin inside a CONNECT-UDP tunnel. `MasqueConfig` configures the hop to the proxy; its trust settings are independent of the client's `SetVerify` and CA certificates.

```go
masque, err := lkrequest.NewMasqueConfig() // errors if the library lacks MASQUE
if err != nil {
	log.Fatal(err)
}
defer masque.Close()
masque.AddCACertsPEM(caPEM). // a private CA for the proxy hop
	SetUseNativeCerts(false)

client, _ := lkrequest.NewClientBuilder().SetMasqueConfig(masque).Build()
proxy, _ := lkrequest.ParseProxyConfig("masque://proxy.example") // port defaults to 443
session, _ := lkrequest.NewSessionBuilder(client).SetHTTP3Only().SetProxyConfig(proxy).Build()
```

- A MASQUE route carries HTTP/3 only. HTTP/1.1 and HTTP/2 requests through it fail instead of connecting directly, even with `SetFallbackProxyToDirect(true)`.
- Pools skip `masque://` proxies in health checks unless given `SetMasqueTunnelProbe(masque)` together with `SetHealthCheck`.
- The embedded libraries are built without the `masque` feature, so with them `NewMasqueConfig` returns an error and `masque://` URLs are rejected.

## HTTP/3, DNS & Observability

### QUIC / HTTP/3

```go
if lkrequest.FeatureSupported("quic-h3") {
	session, _ := lkrequest.NewSessionBuilder(client).
		SetHTTP3WithFallback(). // prefer H3, fall back to H2
		Build()
}
```

### Custom DNS

```go
client, _ := lkrequest.NewClientBuilder().
	SetDNS(lkrequest.DnsCloudflareHTTPS). // built-in DoH; or SetDNSCustom("1.1.1.1:53")
	Build()
```

### Logging

```go
lkrequest.InitLog("info", "/tmp/lkrequest.log") // level string, log file

lkrequest.InitLogCallback(func(level lkrequest.LogLevel, target, msg string) {
	log.Printf("[%v] %s: %s", level, target, msg)
}, lkrequest.LogLevelInfo)
```

### Error handling

```go
resp, err := req.Send()
if err != nil {
	var lkErr *lkrequest.LkError
	if errors.As(err, &lkErr) {
		fmt.Println(lkErr.Code(), lkErr.Phase(), lkErr.IsRetryable())
	}
	log.Fatal(err)
}
defer resp.Close()

if err := resp.ErrorForStatus(); err != nil {
	// 4xx / 5xx
}
```

## How It Works & Dual Engine

```text
your Go code
   │  Client · Session · Request · Response / StreamingResponse
   ▼
lkrequest (this package)
   │  purego (default, embedded library)  or  cgo (-tags lkcgo)
   ▼
lkrequest-ffi (stable C ABI)
   │
   ▼
lkrequest-rs  ──  lktls · lkh2 · lkh3/lkquic · lkprofile
```

Two interchangeable binding engines populate the same `ffi_lk_*` function pointers:

| Engine | Build tag | How it loads the library | Needs a C compiler |
| --- | --- | --- | :---: |
| `purego` (default) | `!lkcgo` | extracts the embedded shared library to a temp dir and `dlopen`s it | No |
| `cgo` | `lkcgo` | `#include "lkrequest.h"` and links the shared library in `lib/<platform>/` | Yes |

```bash
go build ./lkrequest/...              # purego (default)
go build -tags lkcgo ./lkrequest/...  # cgo
```

A cgo binary loads that library when it starts. On darwin it finds it through an rpath to `lib/darwin_arm64` of the module it was built from; on linux, put `lib/linux_amd64` on `LD_LIBRARY_PATH` (or install the library); on windows, place `lkrequest_ffi.dll` next to the executable or on `PATH`.

### Platform support

| Platform | Status |
| --- | --- |
| `linux/amd64` | ✅ shipped (embedded library) |
| `windows/amd64` | ✅ shipped |
| `darwin/arm64` | ✅ shipped (since 0.2.1) |

## API Overview

| Group | Symbols |
| --- | --- |
| Top-level helpers | `Get`, `PostJSON`, `NewClient`, `NewDefaultClient`, `NewSession`, `NewRequest`, `NewMultipart`, `ParseProxyConfig`, `NewMasqueConfig`, `TrustAnchorIdentity`, `ExportPresetJSON`, `ExtractTLSProfileJSON` |
| HTTP verbs | `Session.Get` / `Post` / `Put` / `Delete` / `Head` / `Patch` / `Options` / `Request` — same set on `SessionPoolGuard` |
| Builders | `NewClientBuilder`, `NewSessionBuilder`, `NewProxyPoolBuilder`, `NewSessionPoolBuilder` |
| Core types | `Client`, `Session`, `Request`, `Response`, `StreamingResponse`, `ProxyPool`, `SessionPool`, `ProxyConfig`, `MasqueConfig`, `Multipart`, `Cookie`, `CookieInfo`, `Redirect`, `TrustAnchorPolicy`, `AttemptLimit` |
| Introspection | `ABIVersion`, `LibraryVersion`, `FeatureSupported`, `ListPresetsJSON`, `GetPresetDetailJSON` |
| Logging | `InitLog`, `InitLogCallback` |
| Enums | `RandomizeMode`, `FingerprintLayers`, `AcceptEncoding`, `RotationStrategy`, `HttpVersion`, `PreferredHTTPVersion`, `DnsConfig`, `LogLevel`, `ProxyAuthHeader`, `TrustAnchorAdvertisement`, `TrustAnchorRecovery`, `AttemptLimitScope` |

Full API docs: [pkg.go.dev](https://pkg.go.dev/github.com/EZXLabs/lkrequest-go/lkrequest), or `go doc github.com/EZXLabs/lkrequest-go/lkrequest` locally.

## Examples

Runnable programs live under [`examples/`](examples):

| Example | Description |
| --- | --- |
| [`examples/basic`](examples/basic/main.go) | Minimal GET request using the top-level helper |
| [`examples/post_json`](examples/post_json/main.go) | POST JSON request using `PostJSON` |
| [`examples/session_builder`](examples/session_builder/main.go) | Custom `ClientBuilder` + `SessionBuilder` with retries, redirects, headers, and query params |
| [`examples/streaming`](examples/streaming/main.go) | Streaming response download via `SendStreaming()` and `io.ReadAll` |

Run an example:

```bash
go run ./examples/basic
```

## Good to Know

- **`Client` and `Session` are safe to share across goroutines.** `Request` is single-owner and consume-on-send (reuse via `Clone()`).
- **Close handles promptly.** `Client`, `Session`, `Response`, `StreamingResponse`, `Multipart`, pools, and guards release native resources on `Close()` (finalizers act only as a fallback).
- **`StreamingResponse` implements `io.ReadCloser`.**
- **Default preset:** A `ClientBuilder` built without `SetPreset` (like `NewDefaultClient()`) uses the library's default preset — currently `chrome_155` — header order included. Call `SetPreset` for another fingerprint, or `AddHeaderOrder` / `AddCookieOrder` to pin a specific order.
- **Optional native symbols:** QUIC/H3, custom DNS resolver, SOCKS5 UDP probe, preferred/negotiated HTTP version, `ProxyConfig` / `MasqueConfig`, cookie attribute readers, per-request H2 priority weight, HTTP/1.1 header casing, Trust Anchor Identifiers, custom profiles and profile bundles, TLS profile extraction, read-idle timeout and `DisableTimeout…` setters, TLS session cache settings, attempt limits and summaries, and synthetic `SetRandomize` tiers require a library that exports the corresponding symbols. Against an older embedded library these return an `lk: ... not supported by the loaded lkrequest library` error (builders defer it to `Build()`); the package still loads normally.
- **Runtime capability probing:** `FeatureSupported(name)` reports whether the loaded library supports a feature, by names such as `quic-h3`, `preset-bundle-v2`, `tls-profile-extraction`, `read-idle-timeout`, `optional-total-timeout`, `optional-phase-timeouts`, `tls-session-cache`, `connect-attempt-limit`, `extra-http-attempt-limit`, and `attempt-summary`.

## Development & Testing

```bash
go mod download
go build ./lkrequest/...                         # default purego engine
go build -tags lkcgo ./lkrequest/...             # CGo engine
go test ./lkrequest -v -count=1                  # offline tests
CGO_ENABLED=1 go test ./lkrequest -v -count=1 -race
go vet -unsafeptr=false ./...
```

Network tests are skipped by default; opt in with `LKREQUEST_RUN_NETWORK_TESTS=1`.

## License

Licensed under the [Apache License 2.0](LICENSE). See [LICENSE](LICENSE) and [NOTICE](NOTICE).
