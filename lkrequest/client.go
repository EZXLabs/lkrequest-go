package lkrequest

import (
	"runtime"
	"sync"
	"sync/atomic"
	"unsafe"
)

// Client holds what the requests of its sessions share: the fingerprint, TLS
// settings, timeouts and resource limits. Create one with NewClient,
// NewDefaultClient or a ClientBuilder, and create sessions from it. A Client is
// safe for concurrent use.
type Client struct {
	ptr  uintptr
	once sync.Once
}

// ClientBuilder configures a Client before it is created. Each setter returns
// the builder so that calls can be chained. The first setter that fails records
// its error and later setters do nothing; Build then returns that error. Build
// releases the builder, which cannot be used again.
type ClientBuilder struct {
	ptr      uintptr
	firstErr error
}

func newClientFromPtr(ptr uintptr) *Client {
	if ptr == 0 {
		return nil
	}

	client := &Client{ptr: ptr}
	runtime.SetFinalizer(client, (*Client).Close)
	return client
}

func (c *Client) loadPtr() uintptr {
	if c == nil {
		return 0
	}
	return atomic.LoadUintptr(&c.ptr)
}

// NewClient creates a client with the fingerprint preset named preset, such as
// "chrome_158", and the library's defaults for everything else. ListPresetsJSON
// lists the names the loaded library knows; an unknown name is an error.
func NewClient(preset string) (*Client, error) {
	cell := acquireFFIOutCell()
	defer ffiOutCellPool.Put(cell)
	presetPtr, presetBuf := stringToCString(preset)
	status := ffi_lk_client_new(
		presetPtr,
		uintptr(unsafe.Pointer(&cell[0])),
		uintptr(unsafe.Pointer(&cell[1])),
	)
	outClient, outErr := cell[0], cell[1]
	runtime.KeepAlive(presetBuf)

	if err := extractError(outErr); err != nil {
		return nil, err
	}
	if err := statusError(status, "client new"); err != nil {
		return nil, err
	}
	if outClient == 0 {
		return nil, nilHandleError("client new")
	}

	return newClientFromPtr(outClient), nil
}

// NewDefaultClient creates a client with the library's defaults, the default
// fingerprint preset included.
func NewDefaultClient() (*Client, error) {
	cell := acquireFFIOutCell()
	defer ffiOutCellPool.Put(cell)
	status := ffi_lk_client_new_default(
		uintptr(unsafe.Pointer(&cell[0])),
		uintptr(unsafe.Pointer(&cell[1])),
	)
	outClient, outErr := cell[0], cell[1]

	if err := extractError(outErr); err != nil {
		return nil, err
	}
	if err := statusError(status, "client new default"); err != nil {
		return nil, err
	}
	if outClient == 0 {
		// Some embedded builds do not expose a preset-backed default client even
		// though the plain builder path is available. Fall back so the public
		// default constructor still produces a usable client.
		return NewClientBuilder().Build()
	}

	return newClientFromPtr(outClient), nil
}

// Clone returns another handle to the same client. Both share the client's
// configuration and state, and each is closed on its own. It returns nil if c
// is closed.
func (c *Client) Clone() *Client {
	p := c.loadPtr()
	if p == 0 {
		return nil
	}

	clone := newClientFromPtr(ffi_lk_client_clone(p))
	runtime.KeepAlive(c)
	return clone
}

// FingerprintInfoJSON describes the fingerprint the client uses as a JSON
// object with one member per layer: "tls", "h2", "quic", "quic_tls" and "tcp",
// the last null unless a TCP fingerprint is set. It also reports the TLS
// session cache settings under "tls_session_cache".
func (c *Client) FingerprintInfoJSON() (string, error) {
	// Deferred rather than placed after the FFI call: the JSON pointer below is
	// borrowed from the client handle and is only read by goStringN at the very
	// end, so the client must stay reachable until this function returns.
	defer runtime.KeepAlive(c)

	p := c.loadPtr()
	if p == 0 {
		return "", ErrNilHandle
	}

	cell := acquireFFIOutCell()
	defer ffiOutCellPool.Put(cell)
	status := ffi_lk_client_fingerprint_info_json(
		p,
		uintptr(unsafe.Pointer(&cell[0])),
		uintptr(unsafe.Pointer(&cell[1])),
		uintptr(unsafe.Pointer(&cell[2])),
	)
	outJSONPtr, outJSONLen, outErr := unsafe.Pointer(cell[0]), cell[1], cell[2]

	if err := extractError(outErr); err != nil {
		return "", err
	}
	if err := statusError(status, "client fingerprint info json"); err != nil {
		return "", err
	}
	if outJSONPtr == nil {
		return "", nilHandleError("client fingerprint info json")
	}

	return goStringN(outJSONPtr, outJSONLen), nil
}

// Close frees the client handle. Sessions created from the client keep working,
// as each holds its own reference to the client's state. Close may be called
// more than once.
func (c *Client) Close() {
	if c == nil {
		return
	}

	c.once.Do(func() {
		ptr := atomic.SwapUintptr(&c.ptr, 0)
		runtime.SetFinalizer(c, nil)
		if ptr != 0 {
			ffi_lk_client_free(ptr)
		}
	})
}

// NewClientBuilder returns a ClientBuilder that starts from the library's
// defaults.
func NewClientBuilder() *ClientBuilder {
	builder := &ClientBuilder{ptr: ffi_lk_client_builder_new()}
	if builder.ptr == 0 {
		builder.firstErr = nilHandleError("client builder new")
	}

	runtime.SetFinalizer(builder, (*ClientBuilder).finalize)
	return builder
}

func (b *ClientBuilder) finalize() {
	b.release()
}

func (b *ClientBuilder) release() {
	if b == nil {
		return
	}

	ptr := b.ptr
	b.ptr = 0
	runtime.SetFinalizer(b, nil)
	if ptr != 0 {
		ffi_lk_client_builder_free(ptr)
	}
}

func (b *ClientBuilder) check() bool {
	if b == nil {
		return false
	}
	if b.firstErr != nil {
		return false
	}
	if b.ptr == 0 {
		b.firstErr = ErrNilHandle
		return false
	}
	return true
}

func (b *ClientBuilder) setStatus(status int32, action string) *ClientBuilder {
	if err := statusError(status, action); err != nil && b.firstErr == nil {
		b.firstErr = err
	}
	return b
}

// SetPreset selects the fingerprint preset named name, such as "chrome_158". A
// preset sets the TLS and HTTP/2 fingerprints, the QUIC one if it has one, and
// the header and cookie order. It drops a bundle loaded by SetPresetJSON or
// SetPresetFile. An unknown name is an error.
func (b *ClientBuilder) SetPreset(name string) *ClientBuilder {
	if !b.check() {
		return b
	}

	namePtr, nameBuf := stringToCString(name)
	status := ffi_lk_client_builder_set_preset(b.ptr, namePtr)
	runtime.KeepAlive(nameBuf)
	return b.setStatus(status, "client builder set preset")
}

// SetH2Preset takes the HTTP/2 fingerprint from the preset named name instead
// of from the client's preset. SetH2ProfileJSON overrides it. An unknown name
// is an error.
func (b *ClientBuilder) SetH2Preset(name string) *ClientBuilder {
	if !b.check() {
		return b
	}

	namePtr, nameBuf := stringToCString(name)
	status := ffi_lk_client_builder_set_h2_preset(b.ptr, namePtr)
	runtime.KeepAlive(nameBuf)
	return b.setStatus(status, "client builder set h2 preset")
}

// SetVerify turns verification of server certificates on or off; it is on by
// default. Turning it off is insecure and meant for testing only.
func (b *ClientBuilder) SetVerify(enabled bool) *ClientBuilder {
	if !b.check() {
		return b
	}
	return b.setStatus(
		ffi_lk_client_builder_set_verify(b.ptr, boolToUintptr(enabled)),
		"client builder set verify",
	)
}

// SetTimeoutDNS limits, in milliseconds, each address or HTTPS-record lookup of
// the built-in resolvers; the default is 5 seconds. A resolver set with
// SetDNSResolver is not cut short. DisableTimeoutDNS removes the limit.
func (b *ClientBuilder) SetTimeoutDNS(ms uint64) *ClientBuilder {
	if !b.check() {
		return b
	}
	return b.setStatus(ffi_lk_client_builder_set_timeout_dns(b.ptr, ms), "client builder set timeout dns")
}

// SetTimeoutTCPConnect limits, in milliseconds, opening a TCP connection,
// including one to a proxy; the default is 10 seconds. DisableTimeoutTCPConnect
// removes the limit.
func (b *ClientBuilder) SetTimeoutTCPConnect(ms uint64) *ClientBuilder {
	if !b.check() {
		return b
	}
	return b.setStatus(
		ffi_lk_client_builder_set_timeout_tcp_connect(b.ptr, ms),
		"client builder set timeout tcp connect",
	)
}

// SetTimeoutTLSHandshake limits, in milliseconds, the TLS handshake; the
// default is 10 seconds. DisableTimeoutTLSHandshake removes the limit.
func (b *ClientBuilder) SetTimeoutTLSHandshake(ms uint64) *ClientBuilder {
	if !b.check() {
		return b
	}
	return b.setStatus(
		ffi_lk_client_builder_set_timeout_tls_handshake(b.ptr, ms),
		"client builder set timeout tls handshake",
	)
}

// SetTimeoutTTFB limits, in milliseconds, sending a request and receiving the
// whole response header; the default is 30 seconds. Despite its name it is not
// limited to the first byte. DisableTimeoutTTFB removes the limit.
func (b *ClientBuilder) SetTimeoutTTFB(ms uint64) *ClientBuilder {
	if !b.check() {
		return b
	}
	return b.setStatus(ffi_lk_client_builder_set_timeout_ttfb(b.ptr, ms), "client builder set timeout ttfb")
}

// SetTimeoutTotal limits, in milliseconds, a whole request: connecting,
// uploading, redirects, retries and their waits, and reading the body,
// streaming bodies included. The default is 120 seconds. The phase timeouts
// still apply within it, and Request.SetTimeout overrides it for one request.
// Zero times out at once; DisableTimeoutTotal removes the limit, as server-sent
// events and other long-lived streams need.
func (b *ClientBuilder) SetTimeoutTotal(ms uint64) *ClientBuilder {
	if !b.check() {
		return b
	}
	return b.setStatus(ffi_lk_client_builder_set_timeout_total(b.ptr, ms), "client builder set timeout total")
}

// AddDefaultHeader adds a header that every request of the client's sessions
// sends.
func (b *ClientBuilder) AddDefaultHeader(name, value string) *ClientBuilder {
	if !b.check() {
		return b
	}

	namePtr, nameBuf := stringToCString(name)
	valuePtr, valueBuf := stringToCString(value)
	status := ffi_lk_client_builder_add_default_header(
		b.ptr,
		namePtr,
		uintptr(len(name)),
		valuePtr,
		uintptr(len(value)),
	)
	runtime.KeepAlive(nameBuf)
	runtime.KeepAlive(valueBuf)
	return b.setStatus(status, "client builder add default header")
}

// AddHeaderOrder appends name to the order in which requests send their
// headers. Headers in the order go first, in that order, and the others follow.
// Once a name is added, the names added replace the preset's order. Sessions
// and requests can set their own order.
func (b *ClientBuilder) AddHeaderOrder(name string) *ClientBuilder {
	if !b.check() {
		return b
	}

	namePtr, nameBuf := stringToCString(name)
	status := ffi_lk_client_builder_add_header_order(b.ptr, namePtr, uintptr(len(name)))
	runtime.KeepAlive(nameBuf)
	return b.setStatus(status, "client builder add header order")
}

// AddH3HeaderOrder is AddHeaderOrder for HTTP/3 requests, which can send their
// headers in an order of their own.
func (b *ClientBuilder) AddH3HeaderOrder(name string) *ClientBuilder {
	if !b.check() {
		return b
	}

	namePtr, nameBuf := stringToCString(name)
	status := ffi_lk_client_builder_add_h3_header_order(b.ptr, namePtr, uintptr(len(name)))
	runtime.KeepAlive(nameBuf)
	return b.setStatus(status, "client builder add h3 header order")
}

// AddCookieOrder appends name to the order of cookies in the Cookie header.
// Cookies in the order go first, in that order, and the others follow. Once a
// name is added, the names added replace the preset's order.
func (b *ClientBuilder) AddCookieOrder(name string) *ClientBuilder {
	if !b.check() {
		return b
	}

	namePtr, nameBuf := stringToCString(name)
	status := ffi_lk_client_builder_add_cookie_order(b.ptr, namePtr, uintptr(len(name)))
	runtime.KeepAlive(nameBuf)
	return b.setStatus(status, "client builder add cookie order")
}

// AddCACertFile trusts the CA certificates in the file at path as well as the
// built-in roots. The file holds one or more PEM certificates or a single DER
// certificate, and is read when AddCACertFile is called. It can be called
// repeatedly.
func (b *ClientBuilder) AddCACertFile(path string) *ClientBuilder {
	if !b.check() {
		return b
	}

	pathPtr, pathBuf := stringToCString(path)
	status := ffi_lk_client_builder_add_ca_cert_file(b.ptr, pathPtr)
	runtime.KeepAlive(pathBuf)
	return b.setStatus(status, "client builder add ca cert file")
}

// AddCACertMemory trusts the CA certificates in data, one or more PEM
// certificates or a single DER certificate, as well as the built-in roots. It
// can be called repeatedly.
func (b *ClientBuilder) AddCACertMemory(data []byte) *ClientBuilder {
	if !b.check() {
		return b
	}

	status := ffi_lk_client_builder_add_ca_cert_memory(b.ptr, bytesPtr(data), uintptr(len(data)))
	runtime.KeepAlive(data)
	return b.setStatus(status, "client builder add ca cert memory")
}

// SetECHConfig sets the ECHConfigList, in its raw form as a DNS HTTPS record
// carries it, that the TLS connections of the client's sessions use for
// Encrypted Client Hello. SessionBuilder.SetECHConfig overrides it for a
// session.
func (b *ClientBuilder) SetECHConfig(data []byte) *ClientBuilder {
	if !b.check() {
		return b
	}

	status := ffi_lk_client_builder_set_ech_config(b.ptr, bytesPtr(data), uintptr(len(data)))
	runtime.KeepAlive(data)
	return b.setStatus(status, "client builder set ech config")
}

// SetMaxOutstandingOps caps the asynchronous operations the client may have in
// progress at once; the default is 4096. Sends with a context, such as
// SendWithContext and SendAsync, count while they run, and so does
// SessionPool.AcquireAsync. One over the cap fails with
// ErrResourceLimitExceeded.
func (b *ClientBuilder) SetMaxOutstandingOps(n uint) *ClientBuilder {
	if !b.check() {
		return b
	}
	return b.setStatus(
		ffi_lk_client_builder_set_max_outstanding_ops(b.ptr, uintptr(n)),
		"client builder set max outstanding ops",
	)
}

// SetMaxResponseBodySize limits, in bytes, the body of a response; the default
// is 100 MiB.
func (b *ClientBuilder) SetMaxResponseBodySize(n uint) *ClientBuilder {
	if !b.check() {
		return b
	}
	return b.setStatus(
		ffi_lk_client_builder_set_max_response_body_size(b.ptr, uintptr(n)),
		"client builder set max response body size",
	)
}

// SetMaxHeaderCount limits the number of headers in a response; the default is
// 256.
func (b *ClientBuilder) SetMaxHeaderCount(n uint) *ClientBuilder {
	if !b.check() {
		return b
	}
	return b.setStatus(
		ffi_lk_client_builder_set_max_header_count(b.ptr, uintptr(n)),
		"client builder set max header count",
	)
}

// SetMaxHeaderSize limits, in bytes, a single response header; the default is
// 16 KiB.
func (b *ClientBuilder) SetMaxHeaderSize(n uint) *ClientBuilder {
	if !b.check() {
		return b
	}
	return b.setStatus(
		ffi_lk_client_builder_set_max_header_size(b.ptr, uintptr(n)),
		"client builder set max header size",
	)
}

// SetMaxHeadersTotalSize limits, in bytes, all the headers of a response
// together; the default is 1 MiB.
func (b *ClientBuilder) SetMaxHeadersTotalSize(n uint) *ClientBuilder {
	if !b.check() {
		return b
	}
	return b.setStatus(
		ffi_lk_client_builder_set_max_headers_total_size(b.ptr, uintptr(n)),
		"client builder set max headers total size",
	)
}

// SetMinTransferRate aborts a connection whose transfer rate stays below
// bytesPerSec bytes per second for windowMs milliseconds, which guards against
// peers that send slowly on purpose. It is off by default.
func (b *ClientBuilder) SetMinTransferRate(bytesPerSec uint, windowMs uint64) *ClientBuilder {
	if !b.check() {
		return b
	}
	return b.setStatus(
		ffi_lk_client_builder_set_min_transfer_rate(b.ptr, uintptr(bytesPerSec), windowMs),
		"client builder set min transfer rate",
	)
}

// SetMaxConnectionsPerSession caps the connections each session of the client
// keeps; there is no cap by default. SessionBuilder.SetMaxConnections overrides
// it for a session.
func (b *ClientBuilder) SetMaxConnectionsPerSession(n uint) *ClientBuilder {
	if !b.check() {
		return b
	}
	return b.setStatus(
		ffi_lk_client_builder_set_max_connections_per_session(b.ptr, uintptr(n)),
		"client builder set max connections per session",
	)
}

// SetTCPFingerprintJA4T adjusts the socket options of new direct TCP
// connections toward the JA4T fingerprint ja4t before they connect. The kernel
// still builds the SYN, so a full match is not guaranteed: the window size and
// scale only shape the receive buffer, and the MSS applies on Linux only. An
// invalid ja4t makes Build fail.
func (b *ClientBuilder) SetTCPFingerprintJA4T(ja4t string) *ClientBuilder {
	if !b.check() {
		return b
	}

	ja4tPtr, ja4tBuf := stringToCString(ja4t)
	status := ffi_lk_client_builder_set_tcp_fingerprint_ja4t(b.ptr, ja4tPtr, uintptr(len(ja4t)))
	runtime.KeepAlive(ja4tBuf)
	return b.setStatus(status, "client builder set tcp fingerprint ja4t")
}

// SetKeylogFile writes the TLS secrets of the client's connections to the file
// at path in the SSLKEYLOGFILE format, with which Wireshark decrypts captured
// traffic. Anyone who has the file can read that traffic, so use it for
// debugging only. Build fails if the file cannot be opened.
func (b *ClientBuilder) SetKeylogFile(path string) *ClientBuilder {
	if !b.check() {
		return b
	}

	pathPtr, pathBuf := stringToCString(path)
	status := ffi_lk_client_builder_set_keylog_file(b.ptr, pathPtr, uintptr(len(path)))
	runtime.KeepAlive(pathBuf)
	return b.setStatus(status, "client builder set keylog file")
}

// SetFallbackH2ToH1 lets a request fall back to HTTP/1.1 when setting up HTTP/2
// fails after the server chose it; it is off by default.
func (b *ClientBuilder) SetFallbackH2ToH1(enabled bool) *ClientBuilder {
	if !b.check() {
		return b
	}
	return b.setStatus(
		ffi_lk_client_builder_set_fallback_h2_to_h1(b.ptr, boolToUintptr(enabled)),
		"client builder set fallback h2 to h1",
	)
}

// SetFallbackProxyToDirect lets a request connect directly when its proxy
// fails, which reveals the client's own address; it is off by default. MASQUE
// proxies never fall back: their routes fail instead.
func (b *ClientBuilder) SetFallbackProxyToDirect(enabled bool) *ClientBuilder {
	if !b.check() {
		return b
	}
	return b.setStatus(
		ffi_lk_client_builder_set_fallback_proxy_to_direct(b.ptr, boolToUintptr(enabled)),
		"client builder set fallback proxy to direct",
	)
}

// SetRetryOnConnectionClose lets a request be sent again on a new connection
// when its pooled connection closed before the request was answered, and allows
// QUIC 0-RTT replay; it is off by default. Requests that are not safe to replay
// are still not sent again, and SetExtraHTTPAttemptLimit caps how often a
// request is.
func (b *ClientBuilder) SetRetryOnConnectionClose(enabled bool) *ClientBuilder {
	if !b.check() {
		return b
	}
	return b.setStatus(
		ffi_lk_client_builder_set_retry_on_connection_close(b.ptr, boolToUintptr(enabled)),
		"client builder set retry on connection close",
	)
}

// SetDNS selects a built-in resolver, such as the system's or a public DNS
// service. SetDNS, SetDNSCustom and SetDNSResolver replace one another: the
// last call wins.
func (b *ClientBuilder) SetDNS(config DnsConfig) *ClientBuilder {
	if !b.check() {
		return b
	}
	return b.setStatus(
		ffi_lk_client_builder_set_dns(b.ptr, int32(config)),
		"client builder set dns",
	)
}

// SetDNSCustom sends DNS queries to the server at addr, an IP address and port
// such as "8.8.8.8:53". SetDNS, SetDNSCustom and SetDNSResolver replace one
// another: the last call wins. An invalid addr is an error.
func (b *ClientBuilder) SetDNSCustom(addr string) *ClientBuilder {
	if !b.check() {
		return b
	}

	addrPtr, addrBuf := stringToCString(addr)
	status := ffi_lk_client_builder_set_dns_custom(b.ptr, addrPtr, uintptr(len(addr)))
	runtime.KeepAlive(addrBuf)
	return b.setStatus(status, "client builder set dns custom")
}

// SetUseNativeCerts chooses whether the client trusts the operating system's
// certificate store as well as the built-in roots; it does by default.
func (b *ClientBuilder) SetUseNativeCerts(enabled bool) *ClientBuilder {
	if !b.check() {
		return b
	}
	return b.setStatus(
		ffi_lk_client_builder_set_use_native_certs(b.ptr, boolToUintptr(enabled)),
		"client builder set use native certs",
	)
}

// setUnsupported records firstErr when an optional FFI symbol is missing from
// the loaded library, keeping the builder chainable.
func (b *ClientBuilder) setUnsupported(action string) *ClientBuilder {
	if b.firstErr == nil {
		b.firstErr = unsupportedError(action)
	}
	return b
}

// DisableHTTP3 opts the client out of QUIC/HTTP3, even when a fingerprint
// preset would otherwise advertise it. Requires a QUIC/H3-capable library.
func (b *ClientBuilder) DisableHTTP3() *ClientBuilder {
	if !b.check() {
		return b
	}
	if ffi_lk_client_builder_disable_http3 == nil {
		return b.setUnsupported("client builder disable http3")
	}
	return b.setStatus(ffi_lk_client_builder_disable_http3(b.ptr), "client builder disable http3")
}

// SetTimeoutQUICConnect sets the QUIC connection (handshake) timeout in
// milliseconds. Requires a QUIC/H3-capable library.
func (b *ClientBuilder) SetTimeoutQUICConnect(ms uint64) *ClientBuilder {
	if !b.check() {
		return b
	}
	if ffi_lk_client_builder_set_timeout_quic_connect == nil {
		return b.setUnsupported("client builder set timeout quic connect")
	}
	return b.setStatus(
		ffi_lk_client_builder_set_timeout_quic_connect(b.ptr, ms),
		"client builder set timeout quic connect",
	)
}

// SetQUICProfileJSON applies a QUIC transport-parameter fingerprint profile,
// encoded as JSON. Requires a QUIC/H3-capable library.
func (b *ClientBuilder) SetQUICProfileJSON(profileJSON string) *ClientBuilder {
	if !b.check() {
		return b
	}
	if ffi_lk_client_builder_set_quic_profile_json == nil {
		return b.setUnsupported("client builder set quic profile json")
	}

	jsonPtr, jsonBuf := stringToCString(profileJSON)
	status := ffi_lk_client_builder_set_quic_profile_json(b.ptr, jsonPtr, uintptr(len(profileJSON)))
	runtime.KeepAlive(jsonBuf)
	return b.setStatus(status, "client builder set quic profile json")
}

// SetSessionResumptionJSON configures TLS/QUIC session resumption behavior,
// encoded as JSON. Requires a QUIC/H3-capable library.
func (b *ClientBuilder) SetSessionResumptionJSON(configJSON string) *ClientBuilder {
	if !b.check() {
		return b
	}
	if ffi_lk_client_builder_set_session_resumption_json == nil {
		return b.setUnsupported("client builder set session resumption json")
	}

	jsonPtr, jsonBuf := stringToCString(configJSON)
	status := ffi_lk_client_builder_set_session_resumption_json(b.ptr, jsonPtr, uintptr(len(configJSON)))
	runtime.KeepAlive(jsonBuf)
	return b.setStatus(status, "client builder set session resumption json")
}

// SetRandomize selects the fingerprint randomization tier. RandomizeOff and
// RandomizeExtensionOrder are always available; RandomizeRecombine and
// RandomizeFull are synthetic modes that require a library built with the
// synthetic-fp feature (otherwise the call records an error). layers is a
// FingerprintLayers bitmask choosing which layers the synthetic modes vary;
// FingerprintLayersAll (the zero value) means all layers, the safe default.
// layers is ignored for RandomizeOff and RandomizeExtensionOrder. Requires a
// library exporting lk_client_builder_set_randomize.
func (b *ClientBuilder) SetRandomize(mode RandomizeMode, layers FingerprintLayers) *ClientBuilder {
	if !b.check() {
		return b
	}
	if ffi_lk_client_builder_set_randomize == nil {
		return b.setUnsupported("client builder set randomize")
	}
	return b.setStatus(
		ffi_lk_client_builder_set_randomize(b.ptr, int32(mode), uint32(layers)),
		"client builder set randomize",
	)
}

// SetHTTP1TitleCaseHeaders chooses how HTTP/1.1 requests spell header names.
// The default, true, sends Title-Case names such as "Content-Type". False
// sends every name in lowercase, such as "content-type", except Host, which
// stays capitalized. Either way the casing applies to every header, default
// headers and generated ones such as Content-Length included, and the spelling
// passed to AddDefaultHeader or Request.AddHeader is not kept. It covers
// requests on new, reused and preconnected connections, buffered and
// streaming alike; HTTP/2 and HTTP/3 always send lowercase names. Requires a
// library exporting lk_client_builder_set_http1_title_case_headers.
func (b *ClientBuilder) SetHTTP1TitleCaseHeaders(enabled bool) *ClientBuilder {
	if !b.check() {
		return b
	}
	if ffi_lk_client_builder_set_http1_title_case_headers == nil {
		return b.setUnsupported("client builder set http1 title case headers")
	}
	return b.setStatus(
		ffi_lk_client_builder_set_http1_title_case_headers(b.ptr, boolToUintptr(enabled)),
		"client builder set http1 title case headers",
	)
}

// Build creates the client, or returns the first error a setter recorded.
// Either way it releases the builder, which cannot be used again.
func (b *ClientBuilder) Build() (*Client, error) {
	if b == nil {
		return nil, ErrNilHandle
	}
	defer b.release()

	if b.firstErr != nil {
		return nil, b.firstErr
	}
	if b.ptr == 0 {
		return nil, ErrNilHandle
	}

	cell := acquireFFIOutCell()
	status := ffi_lk_client_builder_build(
		b.ptr,
		uintptr(unsafe.Pointer(&cell[0])),
		uintptr(unsafe.Pointer(&cell[1])),
	)
	outClient, outErr := cell[0], cell[1]
	ffiOutCellPool.Put(cell)

	if err := extractError(outErr); err != nil {
		return nil, err
	}
	if err := statusError(status, "client builder build"); err != nil {
		return nil, err
	}
	if outClient == 0 {
		return nil, nilHandleError("client builder build")
	}

	return newClientFromPtr(outClient), nil
}
