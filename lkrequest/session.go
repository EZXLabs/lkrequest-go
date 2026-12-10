package lkrequest

import (
	"context"
	"encoding/json"
	"fmt"
	"runtime"
	"sync"
	"sync/atomic"
	"unsafe"
)

// ConnectionPoolStats holds session connection pool statistics.
type ConnectionPoolStats struct {
	// H3 is the number of pooled HTTP/3 connections.
	H3 uint
	// H2 is the number of pooled HTTP/2 connections.
	H2 uint
	// H1 is the number of pooled HTTP/1.1 connections.
	H1 uint
	// Total is the number of pooled connections of every version.
	Total uint
	// Max is the most connections the session may keep.
	Max uint
	// AtCapacity reports whether Total has reached Max.
	AtCapacity bool
}

// Session sends requests with the configuration of the client it was created
// from, and keeps the state they build up: pooled connections and cookies,
// along with its proxy, redirect and retry settings. Create one with
// NewSession, NewSessionWithConfig or a SessionBuilder. A Session is safe for
// concurrent use.
type Session struct {
	ptr    uintptr
	once   sync.Once
	client *Client
	// cookieMu serializes the cookie calls on this handle. The library lends
	// cookie readers a buffer it frees when the same query repeats or a cookie
	// is set, removed or cleared, so each read holds the lock until it has
	// copied the buffer. Clones get their own handle and buffers.
	cookieMu sync.Mutex
}

// SessionBuilder configures a Session before it is created. Each setter returns
// the builder so that calls can be chained. The first setter that fails records
// its error and later setters do nothing; Build then returns that error. Build
// releases the builder, which cannot be used again.
type SessionBuilder struct {
	ptr      uintptr
	firstErr error
	client   *Client
}

func newSessionFromPtr(ptr uintptr, client *Client) *Session {
	if ptr == 0 {
		return nil
	}

	session := &Session{
		ptr:    ptr,
		client: client,
	}
	runtime.SetFinalizer(session, (*Session).Close)
	return session
}

func (s *Session) loadPtr() uintptr {
	if s == nil {
		return 0
	}
	return atomic.LoadUintptr(&s.ptr)
}

// NewSession creates a session from client with the default settings: no proxy,
// at most 10 redirects followed and no retries.
func NewSession(client *Client) (*Session, error) {
	cp := client.loadPtr()
	if cp == 0 {
		return nil, ErrNilHandle
	}

	cell := acquireFFIOutCell()
	defer ffiOutCellPool.Put(cell)
	status := ffi_lk_session_new(
		cp,
		uintptr(unsafe.Pointer(&cell[0])),
		uintptr(unsafe.Pointer(&cell[1])),
	)
	outSession, outErr := cell[0], cell[1]
	runtime.KeepAlive(client)

	if err := extractError(outErr); err != nil {
		return nil, err
	}
	if err := statusError(status, "session new"); err != nil {
		return nil, err
	}
	if outSession == 0 {
		return nil, nilHandleError("session new")
	}

	return newSessionFromPtr(outSession, client), nil
}

// NewSessionWithConfig creates a session from client whose requests go through
// the proxy at the URL proxy and follow at most maxRedirects redirects. An
// empty proxy means no proxy, as with NewSession. A request that meets more
// redirects fails with ErrTooManyRedirects.
func NewSessionWithConfig(client *Client, proxy string, maxRedirects uint32) (*Session, error) {
	cp := client.loadPtr()
	if cp == 0 {
		return nil, ErrNilHandle
	}

	cell := acquireFFIOutCell()
	defer ffiOutCellPool.Put(cell)
	// The library reads a null pointer, not an empty string, as no proxy.
	proxyPtr, proxyBuf := optionalStringToCString(proxy)
	status := ffi_lk_session_new_with_config(
		cp,
		proxyPtr,
		uintptr(len(proxy)),
		maxRedirects,
		uintptr(unsafe.Pointer(&cell[0])),
		uintptr(unsafe.Pointer(&cell[1])),
	)
	outSession, outErr := cell[0], cell[1]
	runtime.KeepAlive(proxyBuf)
	runtime.KeepAlive(client)

	if err := extractError(outErr); err != nil {
		return nil, err
	}
	if err := statusError(status, "session new with config"); err != nil {
		return nil, err
	}
	if outSession == 0 {
		return nil, nilHandleError("session new with config")
	}

	return newSessionFromPtr(outSession, client), nil
}

// Clone returns another handle to the same session. Both share its connections,
// cookies and settings, and each is closed on its own. It returns nil if s is
// closed.
func (s *Session) Clone() *Session {
	p := s.loadPtr()
	if p == 0 {
		return nil
	}

	clone := newSessionFromPtr(ffi_lk_session_clone(p), s.client)
	runtime.KeepAlive(s)
	return clone
}

// SetCookie stores a cookie for url in the session, which later requests send
// where the usual cookie rules allow. The __Secure- and __Host- name prefixes
// are not enforced. SetCookieWithAttrs sets the cookie's attributes too.
func (s *Session) SetCookie(url, name, value string) error {
	p := s.loadPtr()
	if p == 0 {
		return ErrNilHandle
	}
	s.cookieMu.Lock()
	defer s.cookieMu.Unlock()

	urlPtr, urlBuf := stringToCString(url)
	namePtr, nameBuf := stringToCString(name)
	valuePtr, valueBuf := stringToCString(value)
	status := ffi_lk_session_set_cookie(p, urlPtr, uintptr(len(url)), namePtr, uintptr(len(name)), valuePtr, uintptr(len(value)))
	runtime.KeepAlive(urlBuf)
	runtime.KeepAlive(nameBuf)
	runtime.KeepAlive(valueBuf)
	return statusError(status, "session set cookie")
}

// SetCookieWithAttrs stores a cookie for url with the attributes in attrs. An
// empty Domain makes the cookie host-only, and an empty Path takes the default
// path of url.
func (s *Session) SetCookieWithAttrs(url, name, value string, attrs CookieAttrs) error {
	p := s.loadPtr()
	if p == 0 {
		return ErrNilHandle
	}
	s.cookieMu.Lock()
	defer s.cookieMu.Unlock()

	urlPtr, urlBuf := stringToCString(url)
	namePtr, nameBuf := stringToCString(name)
	valuePtr, valueBuf := stringToCString(value)
	pathPtr, pathBuf := optionalStringToCString(attrs.Path)
	domainPtr, domainBuf := optionalStringToCString(attrs.Domain)
	cell := acquireFFIOutCell()
	defer ffiOutCellPool.Put(cell)
	status := ffi_lk_session_set_cookie_with_attrs(
		p,
		urlPtr,
		uintptr(len(url)),
		namePtr,
		uintptr(len(name)),
		valuePtr,
		uintptr(len(value)),
		pathPtr,
		uintptr(len(attrs.Path)),
		domainPtr,
		uintptr(len(attrs.Domain)),
		attrs.Secure,
		attrs.HTTPOnly,
		uintptr(unsafe.Pointer(&cell[0])),
	)
	outErr := cell[0]
	runtime.KeepAlive(urlBuf)
	runtime.KeepAlive(nameBuf)
	runtime.KeepAlive(valueBuf)
	runtime.KeepAlive(pathBuf)
	runtime.KeepAlive(domainBuf)

	if err := extractError(outErr); err != nil {
		return err
	}
	return statusError(status, "session set cookie with attrs")
}

// RemoveCookie removes every cookie named name that the session holds for the
// domain of url.
func (s *Session) RemoveCookie(url, name string) error {
	p := s.loadPtr()
	if p == 0 {
		return ErrNilHandle
	}
	s.cookieMu.Lock()
	defer s.cookieMu.Unlock()

	urlPtr, urlBuf := stringToCString(url)
	namePtr, nameBuf := stringToCString(name)
	status := ffi_lk_session_remove_cookie(p, urlPtr, uintptr(len(url)), namePtr, uintptr(len(name)))
	runtime.KeepAlive(urlBuf)
	runtime.KeepAlive(nameBuf)
	return statusError(status, "session remove cookie")
}

// GetCookie returns the value of the cookie named name that the session would
// send to url; of several at different paths, the one with the longest path
// wins. The error has code ErrNotFound if there is no such cookie.
func (s *Session) GetCookie(url, name string) (string, error) {
	defer runtime.KeepAlive(s)
	p := s.loadPtr()
	if p == 0 {
		return "", ErrNilHandle
	}
	s.cookieMu.Lock()
	defer s.cookieMu.Unlock()

	urlPtr, urlBuf := stringToCString(url)
	namePtr, nameBuf := stringToCString(name)
	cell := acquireFFIOutCell()
	defer ffiOutCellPool.Put(cell)
	status := ffi_lk_session_get_cookie(p, urlPtr, uintptr(len(url)), namePtr, uintptr(len(name)), uintptr(unsafe.Pointer(&cell[0])), uintptr(unsafe.Pointer(&cell[1])), uintptr(unsafe.Pointer(&cell[2])))
	value := goStringN(unsafe.Pointer(cell[0]), cell[1])
	outErr := cell[2]
	runtime.KeepAlive(urlBuf)
	runtime.KeepAlive(nameBuf)
	if err := extractError(outErr); err != nil {
		return "", err
	}
	if err := statusError(status, "session get cookie"); err != nil {
		return "", err
	}
	return value, nil
}

// GetCookiesJSON returns the cookies the session would send to url as a JSON
// array of objects with "name" and "value" members. GetCookies decodes it.
func (s *Session) GetCookiesJSON(url string) (string, error) {
	defer runtime.KeepAlive(s)
	p := s.loadPtr()
	if p == 0 {
		return "", ErrNilHandle
	}
	s.cookieMu.Lock()
	defer s.cookieMu.Unlock()

	urlPtr, urlBuf := stringToCString(url)
	cell := acquireFFIOutCell()
	defer ffiOutCellPool.Put(cell)
	status := ffi_lk_session_get_cookies_json(p, urlPtr, uintptr(len(url)), uintptr(unsafe.Pointer(&cell[0])))
	raw := goCString(unsafe.Pointer(cell[0]))
	runtime.KeepAlive(urlBuf)
	if err := statusError(status, "session get cookies json"); err != nil {
		return "", err
	}
	return raw, nil
}

// GetCookies returns the session cookies that would be sent to url, decoded
// from the payload GetCookiesJSON returns. It is the structured counterpart to
// GetCookiesJSON, which stays available for callers that want to forward the
// raw document.
func (s *Session) GetCookies(url string) ([]Cookie, error) {
	raw, err := s.GetCookiesJSON(url)
	if err != nil {
		return nil, err
	}
	if raw == "" {
		return nil, nil
	}

	var cookies []Cookie
	if err := json.Unmarshal([]byte(raw), &cookies); err != nil {
		return nil, fmt.Errorf("lk: decode session cookies: %w", err)
	}
	return cookies, nil
}

// GetCookiesWithAttrs returns the unexpired session cookies that would be sent
// to url, each with its attributes, longest path first and then oldest first.
// Unlike GetCookies, cookies sharing a name at different paths can be told
// apart. An invalid url, or one no cookie matches, yields no cookies.
func (s *Session) GetCookiesWithAttrs(url string) ([]CookieInfo, error) {
	const action = "session get cookies with attrs"
	if ffi_lk_session_get_cookies_with_attrs_json == nil {
		return nil, unsupportedError(action)
	}

	return s.cookieInfos(action, func(p, outJSONPtr, outJSONLen, outErr uintptr) int32 {
		urlPtr, urlBuf := stringToCString(url)
		status := ffi_lk_session_get_cookies_with_attrs_json(p, urlPtr, uintptr(len(url)), outJSONPtr, outJSONLen, outErr)
		runtime.KeepAlive(urlBuf)
		return status
	})
}

// GetAllCookies returns every unexpired cookie in the session across all
// domains and paths, Secure and HttpOnly ones included, oldest first. It is
// the view to persist or to hand to another HTTP client or browser.
func (s *Session) GetAllCookies() ([]CookieInfo, error) {
	const action = "session get all cookies"
	if ffi_lk_session_get_all_cookies_json == nil {
		return nil, unsupportedError(action)
	}

	return s.cookieInfos(action, ffi_lk_session_get_all_cookies_json)
}

// cookieInfos runs a cookie-attribute reader under cookieMu and decodes its
// JSON. The library lends the JSON out, so it is copied before the lock is
// released; read builds any C strings itself, after the lock is held.
func (s *Session) cookieInfos(action string, read func(session, outJSONPtr, outJSONLen, outErr uintptr) int32) ([]CookieInfo, error) {
	defer runtime.KeepAlive(s)
	p := s.loadPtr()
	if p == 0 {
		return nil, ErrNilHandle
	}
	s.cookieMu.Lock()
	defer s.cookieMu.Unlock()

	cell := acquireFFIOutCell()
	defer ffiOutCellPool.Put(cell)
	status := read(p, uintptr(unsafe.Pointer(&cell[0])), uintptr(unsafe.Pointer(&cell[1])), uintptr(unsafe.Pointer(&cell[2])))
	raw := goStringN(unsafe.Pointer(cell[0]), cell[1])
	if err := extractError(cell[2]); err != nil {
		return nil, err
	}
	if err := statusError(status, action); err != nil {
		return nil, err
	}

	var cookies []CookieInfo
	if err := json.Unmarshal([]byte(raw), &cookies); err != nil {
		return nil, fmt.Errorf("lk: decode %s: %w", action, err)
	}
	return cookies, nil
}

// ClearCookies removes every cookie from the session.
func (s *Session) ClearCookies() error {
	p := s.loadPtr()
	if p == 0 {
		return ErrNilHandle
	}
	s.cookieMu.Lock()
	defer s.cookieMu.Unlock()
	status := ffi_lk_session_clear_cookies(p)
	return statusError(status, "session clear cookies")
}

// Preconnect opens a connection to the origin of url and adds it to the pool,
// so that the next request there skips DNS, TCP, TLS and HTTP/2 setup. It does
// nothing if the pool already holds a connection to that origin.
func (s *Session) Preconnect(url string) error {
	p := s.loadPtr()
	if p == 0 {
		return ErrNilHandle
	}

	urlPtr, urlBuf := stringToCString(url)
	cell := acquireFFIOutCell()
	defer ffiOutCellPool.Put(cell)
	status := ffi_lk_session_preconnect(p, urlPtr, uintptr(len(url)), uintptr(unsafe.Pointer(&cell[0])))
	outErr := cell[0]
	runtime.KeepAlive(urlBuf)
	runtime.KeepAlive(s)
	if err := extractError(outErr); err != nil {
		return err
	}
	return statusError(status, "session preconnect")
}

// PreconnectAsync is Preconnect that stops when ctx is done, returning ctx's
// error. A nil ctx means context.Background.
func (s *Session) PreconnectAsync(ctx context.Context, url string) error {
	if ctx == nil {
		ctx = context.Background()
	}
	p := s.loadPtr()
	if p == 0 {
		return ErrNilHandle
	}

	urlPtr, urlBuf := stringToCString(url)
	cell := acquireFFIOutCell()
	defer ffiOutCellPool.Put(cell)
	status := ffi_lk_session_preconnect_async(p, urlPtr, uintptr(len(url)), uintptr(unsafe.Pointer(&cell[0])), uintptr(unsafe.Pointer(&cell[1])))
	outOp, outErr := cell[0], cell[1]
	runtime.KeepAlive(urlBuf)
	runtime.KeepAlive(s)
	if err := extractError(outErr); err != nil {
		return err
	}
	if err := statusError(status, "session preconnect async"); err != nil {
		return err
	}
	if outOp == 0 {
		return nilHandleError("session preconnect async")
	}
	defer ffi_lk_op_free(outOp)

	state, err := waitForOp(ctx, outOp)
	if err != nil {
		return err
	}

	switch state {
	case OpCompletedOK:
		return nil
	case OpCompletedErr:
		return takeOperationError(outOp, "session preconnect")
	case OpCancelled:
		return context.Canceled
	default:
		return fmt.Errorf("lk: unexpected op state %s", state)
	}
}

// ConnectionPoolStats reports how many connections the session's pool holds, by
// HTTP version, and how many it may hold.
func (s *Session) ConnectionPoolStats() (ConnectionPoolStats, error) {
	var stats ConnectionPoolStats
	p := s.loadPtr()
	if p == 0 {
		return stats, ErrNilHandle
	}

	cell := acquireFFIOutCell()
	defer ffiOutCellPool.Put(cell)
	status := ffi_lk_session_connection_pool_stats(p, uintptr(unsafe.Pointer(&cell[0])), uintptr(unsafe.Pointer(&cell[1])), uintptr(unsafe.Pointer(&cell[2])), uintptr(unsafe.Pointer(&cell[3])), uintptr(unsafe.Pointer(&cell[4])))
	h2, h1, total, max := cell[0], cell[1], cell[2], cell[3]
	atCapacity := cell[4] != 0
	runtime.KeepAlive(s)
	if err := statusError(status, "session connection pool stats"); err != nil {
		return stats, err
	}
	stats.H2 = uint(h2)
	stats.H1 = uint(h1)
	stats.Total = uint(total)
	if total >= h2+h1 {
		stats.H3 = uint(total - h2 - h1)
	}
	stats.Max = uint(max)
	stats.AtCapacity = atCapacity
	return stats, nil
}

// ConnectionPoolClear drops every connection in the session's pool, so that
// later requests open new ones.
func (s *Session) ConnectionPoolClear() error {
	p := s.loadPtr()
	if p == 0 {
		return ErrNilHandle
	}
	return statusError(ffi_lk_session_connection_pool_clear(p), "session connection pool clear")
}

// Close frees the session handle. Clones and requests already created from it
// keep working. Close may be called more than once.
func (s *Session) Close() {
	if s == nil {
		return
	}

	s.once.Do(func() {
		ptr := atomic.SwapUintptr(&s.ptr, 0)
		runtime.SetFinalizer(s, nil)
		if ptr != 0 {
			ffi_lk_session_free(ptr)
		}
	})
}

// NewSessionBuilder returns a SessionBuilder for a session of client. A nil or
// closed client makes Build fail with ErrNilHandle.
func NewSessionBuilder(client *Client) *SessionBuilder {
	builder := &SessionBuilder{client: client}
	cp := client.loadPtr()
	if cp == 0 {
		builder.firstErr = ErrNilHandle
		return builder
	}

	builder.ptr = ffi_lk_session_builder_new(cp)
	if builder.ptr == 0 {
		builder.firstErr = nilHandleError("session builder new")
	}

	runtime.SetFinalizer(builder, (*SessionBuilder).finalize)
	runtime.KeepAlive(client)
	return builder
}

func (b *SessionBuilder) finalize() {
	b.release()
}

func (b *SessionBuilder) release() {
	if b == nil {
		return
	}

	ptr := b.ptr
	b.ptr = 0
	runtime.SetFinalizer(b, nil)
	if ptr != 0 {
		ffi_lk_session_builder_free(ptr)
	}
}

func (b *SessionBuilder) check() bool {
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

func (b *SessionBuilder) setStatus(status int32, action string) *SessionBuilder {
	if err := statusError(status, action); err != nil && b.firstErr == nil {
		b.firstErr = err
	}
	return b
}

// SetProxy sends the session's requests through the proxy at the URL proxy,
// whose scheme is http, https, socks5, socks5h or masque. Request.SetProxy
// overrides it for a request.
func (b *SessionBuilder) SetProxy(proxy string) *SessionBuilder {
	if !b.check() {
		return b
	}

	proxyPtr, proxyBuf := stringToCString(proxy)
	status := ffi_lk_session_builder_set_proxy(b.ptr, proxyPtr, uintptr(len(proxy)))
	runtime.KeepAlive(proxyBuf)
	return b.setStatus(status, "session builder set proxy")
}

// AddHeaderOrder appends name to the order in which the session's requests send
// their headers, replacing the client's order once a name is added. See
// ClientBuilder.AddHeaderOrder.
func (b *SessionBuilder) AddHeaderOrder(name string) *SessionBuilder {
	if !b.check() {
		return b
	}

	namePtr, nameBuf := stringToCString(name)
	status := ffi_lk_session_builder_add_header_order(b.ptr, namePtr, uintptr(len(name)))
	runtime.KeepAlive(nameBuf)
	return b.setStatus(status, "session builder add header order")
}

// AddH3HeaderOrder is AddHeaderOrder for HTTP/3 requests, replacing the
// client's HTTP/3 order once a name is added.
func (b *SessionBuilder) AddH3HeaderOrder(name string) *SessionBuilder {
	if !b.check() {
		return b
	}

	namePtr, nameBuf := stringToCString(name)
	status := ffi_lk_session_builder_add_h3_header_order(b.ptr, namePtr, uintptr(len(name)))
	runtime.KeepAlive(nameBuf)
	return b.setStatus(status, "session builder add h3 header order")
}

// AddCookieOrder appends name to the order of cookies in the Cookie header of
// the session's requests. See ClientBuilder.AddCookieOrder.
func (b *SessionBuilder) AddCookieOrder(name string) *SessionBuilder {
	if !b.check() {
		return b
	}

	namePtr, nameBuf := stringToCString(name)
	status := ffi_lk_session_builder_add_cookie_order(b.ptr, namePtr, uintptr(len(name)))
	runtime.KeepAlive(nameBuf)
	return b.setStatus(status, "session builder add cookie order")
}

// SetMaxRedirects sets how many redirects a request follows; the default is 10.
// A request that meets more fails with ErrTooManyRedirects. DisableRedirects
// returns redirects as they come instead.
func (b *SessionBuilder) SetMaxRedirects(n uint32) *SessionBuilder {
	if !b.check() {
		return b
	}
	return b.setStatus(ffi_lk_session_builder_set_max_redirects(b.ptr, n), "session builder set max redirects")
}

// DisableRedirects stops the session from following redirects: a redirect
// response is returned as it is.
func (b *SessionBuilder) DisableRedirects() *SessionBuilder {
	if !b.check() {
		return b
	}
	return b.setStatus(ffi_lk_session_builder_disable_redirects(b.ptr), "session builder disable redirects")
}

// SetECHConfig sets the ECHConfigList the session's TLS connections use,
// overriding ClientBuilder.SetECHConfig.
func (b *SessionBuilder) SetECHConfig(data []byte) *SessionBuilder {
	if !b.check() {
		return b
	}

	status := ffi_lk_session_builder_set_ech_config(b.ptr, bytesPtr(data), uintptr(len(data)))
	runtime.KeepAlive(data)
	return b.setStatus(status, "session builder set ech config")
}

// SetHTTP1Only makes the session send every request over HTTP/1.1, even when
// the server offers HTTP/2. HTTP/1.1 connections are not capped by the default
// connection budget; SetMaxConnections sets a limit.
func (b *SessionBuilder) SetHTTP1Only() *SessionBuilder {
	if !b.check() {
		return b
	}
	return b.setStatus(ffi_lk_session_builder_set_http1_only(b.ptr), "session builder set http1 only")
}

// SetHTTP2Only makes the session use HTTP/2 only: a server that does not
// negotiate it fails the connection.
func (b *SessionBuilder) SetHTTP2Only() *SessionBuilder {
	if !b.check() {
		return b
	}
	return b.setStatus(ffi_lk_session_builder_set_http2_only(b.ptr), "session builder set http2 only")
}

// SetHTTP3Only makes the session use HTTP/3 only, which needs a client whose
// fingerprint includes QUIC; otherwise requests fail with ErrInvalidConfig.
func (b *SessionBuilder) SetHTTP3Only() *SessionBuilder {
	if !b.check() {
		return b
	}
	return b.setStatus(ffi_lk_session_builder_set_http3_only(b.ptr), "session builder set http3 only")
}

// SetHTTP3WithFallback prefers HTTP/3 but allows falling back to HTTP/2 or
// HTTP/1.1 when QUIC is unavailable. Requires a QUIC/H3-capable library.
func (b *SessionBuilder) SetHTTP3WithFallback() *SessionBuilder {
	if !b.check() {
		return b
	}
	if ffi_lk_session_builder_set_http3_with_fallback == nil {
		if b.firstErr == nil {
			b.firstErr = unsupportedError("session builder set http3 with fallback")
		}
		return b
	}
	return b.setStatus(
		ffi_lk_session_builder_set_http3_with_fallback(b.ptr),
		"session builder set http3 with fallback",
	)
}

// SetDefaultAcceptEncoding sets the encodings the session's requests announce
// in Accept-Encoding, and decompresses response bodies to match. Zero clears
// it. Request.SetAcceptEncoding overrides it for a request.
func (b *SessionBuilder) SetDefaultAcceptEncoding(bits AcceptEncoding) *SessionBuilder {
	if !b.check() {
		return b
	}
	return b.setStatus(
		ffi_lk_session_builder_set_default_accept_encoding(b.ptr, uint8(bits)),
		"session builder set default accept encoding",
	)
}

// SetMaxConnections caps the connections the session keeps, overriding
// ClientBuilder.SetMaxConnectionsPerSession.
func (b *SessionBuilder) SetMaxConnections(n uint) *SessionBuilder {
	if !b.check() {
		return b
	}
	return b.setStatus(
		ffi_lk_session_builder_set_max_connections(b.ptr, uintptr(n)),
		"session builder set max connections",
	)
}

// SetIdleTimeout drops pooled connections that have been idle longer than ms
// milliseconds; the default is 90 seconds.
func (b *SessionBuilder) SetIdleTimeout(ms uint64) *SessionBuilder {
	if !b.check() {
		return b
	}
	return b.setStatus(ffi_lk_session_builder_set_idle_timeout(b.ptr, ms), "session builder set idle timeout")
}

// SetRetryFixed retries a failed request up to maxRetries times, waiting
// intervalMs milliseconds before each retry. Requests are not retried by
// default.
//
// A request is retried when it fails with an error LkError.IsRetryable reports,
// or gets a 429, 502, 503 or 520-530 status. GET, HEAD, OPTIONS and TRACE are
// always retried. Other methods are retried after an error only when the
// request never reached the server, and after a status only on 429 and 503.
// Every attempt and wait counts toward the request's total timeout.
func (b *SessionBuilder) SetRetryFixed(maxRetries uint32, intervalMs uint64) *SessionBuilder {
	if !b.check() {
		return b
	}
	return b.setStatus(
		ffi_lk_session_builder_set_retry_fixed(b.ptr, maxRetries, intervalMs),
		"session builder set retry fixed",
	)
}

// SetRetryExponential retries a failed request up to maxRetries times, waiting
// baseMs milliseconds before the first retry and doubling the wait each time,
// up to maxMs. jitter varies each wait by up to 25% either way. Which requests
// are retried is described at SetRetryFixed.
func (b *SessionBuilder) SetRetryExponential(maxRetries uint32, baseMs, maxMs uint64, jitter bool) *SessionBuilder {
	if !b.check() {
		return b
	}
	return b.setStatus(
		ffi_lk_session_builder_set_retry_exponential(b.ptr, maxRetries, baseMs, maxMs, boolToUintptr(jitter)),
		"session builder set retry exponential",
	)
}

// Build creates the session, or returns the first error a setter recorded.
// Either way it releases the builder, which cannot be used again.
func (b *SessionBuilder) Build() (*Session, error) {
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
	defer ffiOutCellPool.Put(cell)
	status := ffi_lk_session_builder_build(
		b.ptr,
		uintptr(unsafe.Pointer(&cell[0])),
		uintptr(unsafe.Pointer(&cell[1])),
	)
	outSession, outErr := cell[0], cell[1]
	runtime.KeepAlive(b.client)

	if err := extractError(outErr); err != nil {
		return nil, err
	}
	if err := statusError(status, "session builder build"); err != nil {
		return nil, err
	}
	if outSession == 0 {
		return nil, nilHandleError("session builder build")
	}

	return newSessionFromPtr(outSession, b.client), nil
}
