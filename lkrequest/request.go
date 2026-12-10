package lkrequest

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"runtime"
	"sort"
	"sync/atomic"
	"unsafe"
)

const (
	opWaitIntervalMs    uint64 = 50
	opCancelDrainWaitMs uint64 = 10
)

// Request is an HTTP request being built on a session. Its setters return the
// request so that calls can be chained; the first one that fails records its
// error, later setters do nothing, and the send method returns that error. A
// request is sent once: the send methods consume it, and Clone makes a copy to
// send again. A Request is not safe for concurrent use.
type Request struct {
	ptr          uintptr
	consumed     atomic.Bool
	firstErr     error
	hasMultipart bool
	session      *Session
	method       string
	url          string
	replay       []func(*Request) *Request
}

type requestStringView struct {
	ptr uintptr
	len uintptr
}

type requestFormPair struct {
	name  requestStringView
	value requestStringView
}

type formKV struct {
	name  string
	value string
}

func newRequestFromPtr(ptr uintptr, session *Session, method, url string) *Request {
	if ptr == 0 {
		return nil
	}

	req := &Request{
		ptr:     ptr,
		session: session,
		method:  method,
		url:     url,
	}
	runtime.SetFinalizer(req, (*Request).finalize)
	return req
}

func (r *Request) finalize() {
	r.release()
}

func (r *Request) release() {
	if r == nil {
		return
	}

	ptr := r.ptr
	r.ptr = 0
	runtime.SetFinalizer(r, nil)
	if ptr != 0 {
		ffi_lk_request_free(ptr)
	}
}

// detach takes the raw handle out of the wrapper and clears the finalizer, so
// the wrapper no longer owns it. The caller becomes responsible for releasing
// it with ffi_lk_request_free: the FFI send functions only borrow the handle
// (they move the request config out of it) and never take ownership, so a
// detached handle that is not freed leaks the RequestHandle together with the
// client and session Arc references it holds.
func (r *Request) detach() uintptr {
	if r == nil {
		return 0
	}

	ptr := r.ptr
	r.ptr = 0
	runtime.SetFinalizer(r, nil)
	return ptr
}

func (r *Request) checkMutable() bool {
	if r == nil {
		return false
	}
	if r.firstErr != nil {
		return false
	}
	if r.consumed.Load() {
		return false
	}
	if r.ptr == 0 {
		r.firstErr = ErrNilHandle
		return false
	}
	return true
}

func (r *Request) setStatus(status int32, action string) bool {
	if err := statusError(status, action); err != nil {
		if r.firstErr == nil {
			r.firstErr = err
		}
		return false
	}
	return true
}

// NewRequest creates a request for method and url on session. An invalid method
// is an error; the URL is checked when the request is sent. Session.Get and the
// other verb methods create requests too, reporting any error when the request
// is sent.
func NewRequest(session *Session, method, url string) (*Request, error) {
	sp := session.loadPtr()
	if sp == 0 {
		return nil, ErrNilHandle
	}

	cell := acquireFFIOutCell()
	defer ffiOutCellPool.Put(cell)
	methodPtr, methodBuf := stringToCString(method)
	urlPtr, urlBuf := stringToCString(url)
	status := ffi_lk_request_new(
		sp,
		methodPtr,
		uintptr(len(method)),
		urlPtr,
		uintptr(len(url)),
		uintptr(unsafe.Pointer(&cell[0])),
		uintptr(unsafe.Pointer(&cell[1])),
	)
	outRequest, outErr := cell[0], cell[1]
	runtime.KeepAlive(methodBuf)
	runtime.KeepAlive(urlBuf)
	runtime.KeepAlive(session)

	if err := extractError(outErr); err != nil {
		return nil, err
	}
	if err := statusError(status, "request new"); err != nil {
		return nil, err
	}
	if outRequest == 0 {
		return nil, nilHandleError("request new")
	}

	return newRequestFromPtr(outRequest, session, method, url), nil
}

// AddHeader adds the header name with value to the request; an invalid name or
// value is an error. The pairs of a Cookie header are merged with the session's
// cookies and win over those of the same name. An Accept-Encoding header takes
// the place of the one automatic decompression adds.
func (r *Request) AddHeader(name, value string) *Request {
	if !r.checkMutable() {
		return r
	}

	namePtr, nameBuf := stringToCString(name)
	valuePtr, valueBuf := stringToCString(value)
	status := ffi_lk_request_add_header(r.ptr, namePtr, uintptr(len(name)), valuePtr, uintptr(len(value)))
	runtime.KeepAlive(nameBuf)
	runtime.KeepAlive(valueBuf)
	if !r.setStatus(status, "request add header") {
		return r
	}

	r.replay = append(r.replay, func(clone *Request) *Request {
		return clone.AddHeader(name, value)
	})
	return r
}

// AddHeaderOrder appends name to the order in which this request sends its
// headers, replacing the session's and client's order once a name is added. See
// ClientBuilder.AddHeaderOrder.
func (r *Request) AddHeaderOrder(name string) *Request {
	if !r.checkMutable() {
		return r
	}

	namePtr, nameBuf := stringToCString(name)
	status := ffi_lk_request_add_header_order(r.ptr, namePtr, uintptr(len(name)))
	runtime.KeepAlive(nameBuf)
	if !r.setStatus(status, "request add header order") {
		return r
	}

	r.replay = append(r.replay, func(clone *Request) *Request {
		return clone.AddHeaderOrder(name)
	})
	return r
}

// AddH3HeaderOrder is AddHeaderOrder for this request when it goes over HTTP/3.
func (r *Request) AddH3HeaderOrder(name string) *Request {
	if !r.checkMutable() {
		return r
	}

	namePtr, nameBuf := stringToCString(name)
	status := ffi_lk_request_add_h3_header_order(r.ptr, namePtr, uintptr(len(name)))
	runtime.KeepAlive(nameBuf)
	if !r.setStatus(status, "request add h3 header order") {
		return r
	}

	r.replay = append(r.replay, func(clone *Request) *Request {
		return clone.AddH3HeaderOrder(name)
	})
	return r
}

// AddCookieOrder appends name to the order of cookies in this request's Cookie
// header, replacing the session's and client's order once a name is added.
func (r *Request) AddCookieOrder(name string) *Request {
	if !r.checkMutable() {
		return r
	}

	namePtr, nameBuf := stringToCString(name)
	status := ffi_lk_request_add_cookie_order(r.ptr, namePtr, uintptr(len(name)))
	runtime.KeepAlive(nameBuf)
	if !r.setStatus(status, "request add cookie order") {
		return r
	}

	r.replay = append(r.replay, func(clone *Request) *Request {
		return clone.AddCookieOrder(name)
	})
	return r
}

// AddQuery appends the query parameter key with value to the URL, encoding
// both. Parameters already in the URL are kept.
func (r *Request) AddQuery(key, value string) *Request {
	if !r.checkMutable() {
		return r
	}

	keyPtr, keyBuf := stringToCString(key)
	valuePtr, valueBuf := stringToCString(value)
	status := ffi_lk_request_add_query(r.ptr, keyPtr, uintptr(len(key)), valuePtr, uintptr(len(value)))
	runtime.KeepAlive(keyBuf)
	runtime.KeepAlive(valueBuf)
	if !r.setStatus(status, "request add query") {
		return r
	}

	r.replay = append(r.replay, func(clone *Request) *Request {
		return clone.AddQuery(key, value)
	})
	return r
}

// SetBodyBytes sets the request body to a copy of data, without setting a
// Content-Type header.
func (r *Request) SetBodyBytes(data []byte) *Request {
	if !r.checkMutable() {
		return r
	}

	body := append([]byte(nil), data...)
	status := ffi_lk_request_set_body_bytes(r.ptr, bytesPtr(body), uintptr(len(body)))
	runtime.KeepAlive(body)
	if !r.setStatus(status, "request set body bytes") {
		return r
	}

	r.replay = append(r.replay, func(clone *Request) *Request {
		return clone.SetBodyBytes(body)
	})
	return r
}

// SetTextBody sets the request body to text, without setting a Content-Type
// header.
func (r *Request) SetTextBody(text string) *Request {
	if !r.checkMutable() {
		return r
	}

	textPtr, textBuf := stringToCString(text)
	status := ffi_lk_request_set_text_body(r.ptr, textPtr, uintptr(len(text)))
	runtime.KeepAlive(textBuf)
	if !r.setStatus(status, "request set text body") {
		return r
	}

	r.replay = append(r.replay, func(clone *Request) *Request {
		return clone.SetTextBody(text)
	})
	return r
}

// SetJSONBody sets the request body to the JSON document jsonStr, sent as it
// is, and the Content-Type header to application/json. SetJSON encodes a Go
// value instead.
func (r *Request) SetJSONBody(jsonStr string) *Request {
	if !r.checkMutable() {
		return r
	}

	jsonPtr, jsonBuf := stringToCString(jsonStr)
	status := ffi_lk_request_set_json_text(r.ptr, jsonPtr, uintptr(len(jsonStr)))
	runtime.KeepAlive(jsonBuf)
	if !r.setStatus(status, "request set json body") {
		return r
	}

	r.replay = append(r.replay, func(clone *Request) *Request {
		return clone.SetJSONBody(jsonStr)
	})
	return r
}

// SetJSON marshals v with encoding/json and sets the result as the request
// body. It is the serializing counterpart to SetJSONBody, which takes an
// already-encoded document. A marshal failure is recorded like any other
// setter failure and surfaces at send time.
func (r *Request) SetJSON(v any) *Request {
	if !r.checkMutable() {
		return r
	}

	encoded, err := json.Marshal(v)
	if err != nil {
		r.firstErr = fmt.Errorf("lk: request set json body: %w", err)
		return r
	}

	// SetJSONBody records the replay entry, so Clone reproduces the encoded
	// document rather than re-marshalling v.
	return r.SetJSONBody(string(encoded))
}

// SetForm sets the request body to pairs, URL-encoded in the order of their
// names, and the Content-Type header to application/x-www-form-urlencoded.
func (r *Request) SetForm(pairs map[string]string) *Request {
	ordered := orderedFormPairs(pairs)
	return r.applyFormPairs(ordered)
}

func (r *Request) applyFormPairs(pairs []formKV) *Request {
	if !r.checkMutable() {
		return r
	}

	ffiPairs := make([]requestFormPair, len(pairs))
	buffers := make([][]byte, 0, len(pairs)*2)
	for i, pair := range pairs {
		namePtr, nameBuf := stringToCString(pair.name)
		valuePtr, valueBuf := stringToCString(pair.value)
		ffiPairs[i] = requestFormPair{
			name: requestStringView{
				ptr: namePtr,
				len: uintptr(len(pair.name)),
			},
			value: requestStringView{
				ptr: valuePtr,
				len: uintptr(len(pair.value)),
			},
		}
		buffers = append(buffers, nameBuf, valueBuf)
	}

	var pairsPtr uintptr
	if len(ffiPairs) > 0 {
		p := unsafe.Pointer(&ffiPairs[0])
		escapeToHeap(p)
		pairsPtr = uintptr(p)
	}

	status := ffi_lk_request_set_form(r.ptr, pairsPtr, uintptr(len(ffiPairs)))
	runtime.KeepAlive(ffiPairs)
	runtime.KeepAlive(buffers)
	if !r.setStatus(status, "request set form") {
		return r
	}

	pairsCopy := append([]formKV(nil), pairs...)
	r.replay = append(r.replay, func(clone *Request) *Request {
		return clone.applyFormPairs(pairsCopy)
	})
	return r
}

func orderedFormPairs(pairs map[string]string) []formKV {
	if len(pairs) == 0 {
		return nil
	}

	keys := make([]string, 0, len(pairs))
	for key := range pairs {
		keys = append(keys, key)
	}
	sort.Strings(keys)

	ordered := make([]formKV, 0, len(keys))
	for _, key := range keys {
		ordered = append(ordered, formKV{name: key, value: pairs[key]})
	}

	return ordered
}

// SetTimeout limits the whole request to ms milliseconds, overriding
// ClientBuilder.SetTimeoutTotal; the phase timeouts still apply. Retries do not
// restart it.
func (r *Request) SetTimeout(ms uint64) *Request {
	if !r.checkMutable() {
		return r
	}

	if !r.setStatus(ffi_lk_request_set_timeout(r.ptr, ms), "request set timeout") {
		return r
	}

	r.replay = append(r.replay, func(clone *Request) *Request {
		return clone.SetTimeout(ms)
	})
	return r
}

// SetAutoDecompress chooses whether the response body is decompressed; it is by
// default. While it is on and no Accept-Encoding is set, the request announces
// every encoding the library decodes. While it is off, the body is returned as
// it arrived.
func (r *Request) SetAutoDecompress(enabled bool) *Request {
	if !r.checkMutable() {
		return r
	}

	if !r.setStatus(
		ffi_lk_request_set_auto_decompress(r.ptr, boolToUintptr(enabled)),
		"request set auto decompress",
	) {
		return r
	}

	r.replay = append(r.replay, func(clone *Request) *Request {
		return clone.SetAutoDecompress(enabled)
	})
	return r
}

// SetCookie adds a cookie to this request alone, after the session's cookies; a
// session cookie of the same name is sent as well. SetCookieOverride replaces
// the session's cookie instead.
func (r *Request) SetCookie(name, value string) *Request {
	if !r.checkMutable() {
		return r
	}

	namePtr, nameBuf := stringToCString(name)
	valuePtr, valueBuf := stringToCString(value)
	status := ffi_lk_request_set_cookie(r.ptr, namePtr, uintptr(len(name)), valuePtr, uintptr(len(value)))
	runtime.KeepAlive(nameBuf)
	runtime.KeepAlive(valueBuf)
	if !r.setStatus(status, "request set cookie") {
		return r
	}

	r.replay = append(r.replay, func(clone *Request) *Request {
		return clone.SetCookie(name, value)
	})
	return r
}

// SetBasicAuth sets the Authorization header for Basic authentication with
// username and password.
func (r *Request) SetBasicAuth(username, password string) *Request {
	if !r.checkMutable() {
		return r
	}

	usernamePtr, usernameBuf := stringToCString(username)
	passwordPtr, passwordBuf := stringToCString(password)
	status := ffi_lk_request_set_basic_auth(
		r.ptr,
		usernamePtr,
		uintptr(len(username)),
		passwordPtr,
		uintptr(len(password)),
	)
	runtime.KeepAlive(usernameBuf)
	runtime.KeepAlive(passwordBuf)
	if !r.setStatus(status, "request set basic auth") {
		return r
	}

	r.replay = append(r.replay, func(clone *Request) *Request {
		return clone.SetBasicAuth(username, password)
	})
	return r
}

// SetBearerAuth sets the Authorization header to "Bearer " followed by token.
func (r *Request) SetBearerAuth(token string) *Request {
	if !r.checkMutable() {
		return r
	}

	tokenPtr, tokenBuf := stringToCString(token)
	status := ffi_lk_request_set_bearer_auth(r.ptr, tokenPtr, uintptr(len(token)))
	runtime.KeepAlive(tokenBuf)
	if !r.setStatus(status, "request set bearer auth") {
		return r
	}

	r.replay = append(r.replay, func(clone *Request) *Request {
		return clone.SetBearerAuth(token)
	})
	return r
}

// SetProxy sends this request through the proxy at the URL proxy, overriding
// the session's proxy. An invalid URL fails the send before anything is dialed,
// without falling back to another route.
func (r *Request) SetProxy(proxy string) *Request {
	if !r.checkMutable() {
		return r
	}

	proxyPtr, proxyBuf := stringToCString(proxy)
	status := ffi_lk_request_set_proxy(r.ptr, proxyPtr, uintptr(len(proxy)))
	runtime.KeepAlive(proxyBuf)
	if !r.setStatus(status, "request set proxy") {
		return r
	}

	r.replay = append(r.replay, func(clone *Request) *Request {
		return clone.SetProxy(proxy)
	})
	return r
}

// SetVersion limits the request to one HTTP version: HttpVersion10 and
// HttpVersion11 mean HTTP/1.1 only, HttpVersion2 HTTP/2 only and HttpVersion3
// HTTP/3 only, while HttpVersionUnknown leaves the choice to the session.
// SetPreferredHTTPVersion offers more choices.
func (r *Request) SetVersion(v HttpVersion) *Request {
	if !r.checkMutable() {
		return r
	}

	if !r.setStatus(ffi_lk_request_set_version(r.ptr, int32(v)), "request set version") {
		return r
	}

	r.replay = append(r.replay, func(clone *Request) *Request {
		return clone.SetVersion(v)
	})
	return r
}

// SetPreferredHTTPVersion sets how this request chooses its HTTP version,
// overriding the session's choice while keeping the rest of its protocol
// settings. Requires a library exporting lk_request_set_preferred_http_version.
func (r *Request) SetPreferredHTTPVersion(v PreferredHTTPVersion) *Request {
	if !r.checkMutable() {
		return r
	}
	if ffi_lk_request_set_preferred_http_version == nil {
		if r.firstErr == nil {
			r.firstErr = unsupportedError("request set preferred http version")
		}
		return r
	}

	if !r.setStatus(
		ffi_lk_request_set_preferred_http_version(r.ptr, int32(v)),
		"request set preferred http version",
	) {
		return r
	}

	r.replay = append(r.replay, func(clone *Request) *Request {
		return clone.SetPreferredHTTPVersion(v)
	})
	return r
}

// SetH2PriorityWeight sets the weight in the legacy priority field of this
// request's HTTP/2 HEADERS frame, as it goes on the wire: 0-255, one less than
// the 1-256 weight it encodes. It applies whether the request opens a
// connection or reuses one, and leaves the priority header, the stream
// dependency and the exclusive flag alone; requests that do not set it keep
// the weight their profile sends. A profile whose HEADERS carry no legacy
// priority field still sends none, and HTTP/1.1 and HTTP/3 ignore it.
//
// A library that predates the setter reports an unsupported error at send.
func (r *Request) SetH2PriorityWeight(weight uint8) *Request {
	if !r.checkMutable() {
		return r
	}
	if ffi_lk_request_set_h2_priority_weight == nil {
		if r.firstErr == nil {
			r.firstErr = unsupportedError("request set h2 priority weight")
		}
		return r
	}

	if !r.setStatus(
		ffi_lk_request_set_h2_priority_weight(r.ptr, uint32(weight)),
		"request set h2 priority weight",
	) {
		return r
	}

	r.replay = append(r.replay, func(clone *Request) *Request {
		return clone.SetH2PriorityWeight(weight)
	})
	return r
}

// SetAcceptEncoding sets the encodings this request announces in
// Accept-Encoding, and decompresses the response body to match, overriding
// SessionBuilder.SetDefaultAcceptEncoding.
func (r *Request) SetAcceptEncoding(bits AcceptEncoding) *Request {
	if !r.checkMutable() {
		return r
	}

	if !r.setStatus(
		ffi_lk_request_set_accept_encoding(r.ptr, uint8(bits)),
		"request set accept encoding",
	) {
		return r
	}

	r.replay = append(r.replay, func(clone *Request) *Request {
		return clone.SetAcceptEncoding(bits)
	})
	return r
}

// SetCookieOverride adds a cookie to this request alone that replaces every
// session cookie of the same name.
func (r *Request) SetCookieOverride(name, value string) *Request {
	if !r.checkMutable() {
		return r
	}

	namePtr, nameBuf := stringToCString(name)
	valuePtr, valueBuf := stringToCString(value)
	status := ffi_lk_request_set_cookie_override(r.ptr, namePtr, uintptr(len(name)), valuePtr, uintptr(len(value)))
	runtime.KeepAlive(nameBuf)
	runtime.KeepAlive(valueBuf)
	if !r.setStatus(status, "request set cookie override") {
		return r
	}

	r.replay = append(r.replay, func(clone *Request) *Request {
		return clone.SetCookieOverride(name, value)
	})
	return r
}

// SetMultipart sets the request body to the multipart form mp, with a
// multipart/form-data Content-Type that carries its boundary. The request takes
// mp over, so mp cannot be used again, and the request can no longer be cloned.
func (r *Request) SetMultipart(mp *Multipart) *Request {
	if !r.checkMutable() {
		return r
	}
	if mp == nil || mp.ptr == 0 {
		r.firstErr = ErrNilHandle
		return r
	}
	if mp.firstErr != nil {
		r.firstErr = mp.firstErr
		return r
	}

	status := ffi_lk_request_set_multipart(r.ptr, mp.ptr)
	if status == ffiStatusOK {
		mp.ptr = 0
		runtime.SetFinalizer(mp, nil)
		r.hasMultipart = true
	}
	if !r.setStatus(status, "request set multipart") {
		return r
	}
	return r
}

var errCloneMultipart = errors.New("lk: cannot clone request with multipart body")

// Clone returns a new request with the method, URL and settings of r, so that
// the same request can be sent again; r may already have been sent. A request
// with a multipart body cannot be cloned, and one that recorded a setter error
// returns that error.
func (r *Request) Clone() (*Request, error) {
	if r == nil {
		return nil, ErrNilHandle
	}
	if r.firstErr != nil {
		return nil, r.firstErr
	}
	if r.hasMultipart {
		return nil, errCloneMultipart
	}
	if r.session == nil {
		return nil, ErrNilHandle
	}

	clone, err := NewRequest(r.session, r.method, r.url)
	if err != nil {
		return nil, err
	}

	for _, op := range r.replay {
		op(clone)
	}

	if clone.firstErr != nil {
		err := clone.firstErr
		clone.release()
		return nil, err
	}

	return clone, nil
}

// Send sends the request and waits for the response, body included. It consumes
// the request: sending it again returns ErrRequestConsumed, and later setters
// do nothing. A setter error is returned without sending.
func (r *Request) Send() (*Response, error) {
	if r == nil {
		return nil, ErrNilHandle
	}
	if r.firstErr != nil {
		return nil, r.firstErr
	}
	if !r.consumed.CompareAndSwap(false, true) {
		return nil, ErrRequestConsumed
	}

	ptr := r.detach()
	if ptr == 0 {
		return nil, ErrNilHandle
	}
	defer ffi_lk_request_free(ptr)

	cell := acquireFFIOutCell()
	defer ffiOutCellPool.Put(cell)
	status := ffi_lk_request_send(
		ptr,
		uintptr(unsafe.Pointer(&cell[0])),
		uintptr(unsafe.Pointer(&cell[1])),
	)
	outResponse, outErr := cell[0], cell[1]
	runtime.KeepAlive(r.session)

	if err := extractError(outErr); err != nil {
		return nil, err
	}
	if err := statusError(status, "request send"); err != nil {
		return nil, err
	}
	if outResponse == 0 {
		return nil, nilHandleError("request send")
	}

	return newResponseFromPtr(outResponse), nil
}

// SendWithContext is Send that gives up when ctx is done, cancelling the
// request and returning ctx's error. A nil ctx means context.Background.
func (r *Request) SendWithContext(ctx context.Context) (*Response, error) {
	if ctx == nil {
		ctx = context.Background()
	}
	if r == nil {
		return nil, ErrNilHandle
	}
	if r.firstErr != nil {
		return nil, r.firstErr
	}
	if !r.consumed.CompareAndSwap(false, true) {
		return nil, ErrRequestConsumed
	}

	ptr := r.detach()
	if ptr == 0 {
		return nil, ErrNilHandle
	}
	defer ffi_lk_request_free(ptr)

	cell := acquireFFIOutCell()
	defer ffiOutCellPool.Put(cell)
	status := ffi_lk_request_send_async(
		ptr,
		uintptr(unsafe.Pointer(&cell[0])),
		uintptr(unsafe.Pointer(&cell[1])),
	)
	op, outErr := cell[0], cell[1]
	runtime.KeepAlive(r.session)

	if err := extractError(outErr); err != nil {
		return nil, err
	}
	if err := statusError(status, "request send async"); err != nil {
		return nil, err
	}
	if op == 0 {
		return nil, nilHandleError("request send async")
	}
	defer ffi_lk_op_free(op)

	state, err := waitForOp(ctx, op)
	if err != nil {
		return nil, err
	}

	return takeResponseFromOp(op, state)
}

// SendStreaming sends the request and returns once the response header has
// arrived; the body is read from the StreamingResponse, which must be closed.
// It consumes the request as Send does.
func (r *Request) SendStreaming() (*StreamingResponse, error) {
	if r == nil {
		return nil, ErrNilHandle
	}
	if r.firstErr != nil {
		return nil, r.firstErr
	}
	if !r.consumed.CompareAndSwap(false, true) {
		return nil, ErrRequestConsumed
	}

	ptr := r.detach()
	if ptr == 0 {
		return nil, ErrNilHandle
	}
	defer ffi_lk_request_free(ptr)

	cell := acquireFFIOutCell()
	defer ffiOutCellPool.Put(cell)
	status := ffi_lk_request_send_streaming(
		ptr,
		uintptr(unsafe.Pointer(&cell[0])),
		uintptr(unsafe.Pointer(&cell[1])),
	)
	outStream, outErr := cell[0], cell[1]
	runtime.KeepAlive(r.session)

	if err := extractError(outErr); err != nil {
		return nil, err
	}
	if err := statusError(status, "request send streaming"); err != nil {
		return nil, err
	}
	if outStream == 0 {
		return nil, nilHandleError("request send streaming")
	}

	return newStreamingResponseFromPtr(outStream), nil
}

// SendStreamingWithContext is SendStreaming that gives up waiting for the
// response header when ctx is done, returning ctx's error. Reading the body
// afterwards does not watch ctx. A nil ctx means context.Background.
func (r *Request) SendStreamingWithContext(ctx context.Context) (*StreamingResponse, error) {
	if ctx == nil {
		ctx = context.Background()
	}
	if r == nil {
		return nil, ErrNilHandle
	}
	if r.firstErr != nil {
		return nil, r.firstErr
	}
	if !r.consumed.CompareAndSwap(false, true) {
		return nil, ErrRequestConsumed
	}

	ptr := r.detach()
	if ptr == 0 {
		return nil, ErrNilHandle
	}
	defer ffi_lk_request_free(ptr)

	cell := acquireFFIOutCell()
	defer ffiOutCellPool.Put(cell)
	status := ffi_lk_request_send_streaming_async(
		ptr,
		uintptr(unsafe.Pointer(&cell[0])),
		uintptr(unsafe.Pointer(&cell[1])),
	)
	op, outErr := cell[0], cell[1]
	runtime.KeepAlive(r.session)

	if err := extractError(outErr); err != nil {
		return nil, err
	}
	if err := statusError(status, "request send streaming async"); err != nil {
		return nil, err
	}
	if op == 0 {
		return nil, nilHandleError("request send streaming async")
	}
	defer ffi_lk_op_free(op)

	state, err := waitForOp(ctx, op)
	if err != nil {
		return nil, err
	}

	return takeStreamingResponseFromOp(op, state)
}

// SendAsync runs SendWithContext in a new goroutine. The first channel receives
// the response or the second the error, and both are closed once
// SendWithContext returns.
func (r *Request) SendAsync(ctx context.Context) (<-chan *Response, <-chan error) {
	respCh := make(chan *Response, 1)
	errCh := make(chan error, 1)

	go func() {
		defer close(respCh)
		defer close(errCh)

		resp, err := r.SendWithContext(ctx)
		if err != nil {
			errCh <- err
			return
		}

		respCh <- resp
	}()

	return respCh, errCh
}

// SendStreamingAsync runs SendStreamingWithContext in a new goroutine. The
// first channel receives the response or the second the error, and both are
// closed once SendStreamingWithContext returns.
func (r *Request) SendStreamingAsync(ctx context.Context) (<-chan *StreamingResponse, <-chan error) {
	respCh := make(chan *StreamingResponse, 1)
	errCh := make(chan error, 1)

	go func() {
		defer close(respCh)
		defer close(errCh)

		resp, err := r.SendStreamingWithContext(ctx)
		if err != nil {
			errCh <- err
			return
		}

		respCh <- resp
	}()

	return respCh, errCh
}

func waitForOp(ctx context.Context, op uintptr) (OpState, error) {
	for {
		if err := ctx.Err(); err != nil {
			_ = ffi_lk_op_cancel(op)
			drainOp(op)
			return 0, err
		}

		state := OpState(ffi_lk_op_wait(op, opWaitIntervalMs))
		if state == OpInProgress {
			continue
		}
		return state, nil
	}
}

func drainOp(op uintptr) {
	for {
		state := OpState(ffi_lk_op_wait(op, opCancelDrainWaitMs))
		if state != OpInProgress {
			return
		}
	}
}

func takeResponseFromOp(op uintptr, state OpState) (*Response, error) {
	switch state {
	case OpCompletedOK:
		cell := acquireFFIOutCell()
		defer ffiOutCellPool.Put(cell)
		status := ffi_lk_op_take_response(
			op,
			uintptr(unsafe.Pointer(&cell[0])),
			uintptr(unsafe.Pointer(&cell[1])),
		)
		outResponse, outErr := cell[0], cell[1]
		if err := extractError(outErr); err != nil {
			return nil, err
		}
		if err := statusError(status, "op take response"); err != nil {
			return nil, err
		}
		if outResponse == 0 {
			return nil, nilHandleError("op take response")
		}
		return newResponseFromPtr(outResponse), nil
	case OpCompletedErr:
		return nil, takeOperationError(op, "request send")
	case OpCancelled:
		return nil, context.Canceled
	case OpConsumed:
		return nil, fmt.Errorf("lk: op already consumed")
	default:
		return nil, fmt.Errorf("lk: unexpected op state %s", state)
	}
}

func takeStreamingResponseFromOp(op uintptr, state OpState) (*StreamingResponse, error) {
	switch state {
	case OpCompletedOK:
		cell := acquireFFIOutCell()
		defer ffiOutCellPool.Put(cell)
		status := ffi_lk_op_take_streaming_response(
			op,
			uintptr(unsafe.Pointer(&cell[0])),
			uintptr(unsafe.Pointer(&cell[1])),
		)
		outStream, outErr := cell[0], cell[1]
		if err := extractError(outErr); err != nil {
			return nil, err
		}
		if err := statusError(status, "op take streaming response"); err != nil {
			return nil, err
		}
		if outStream == 0 {
			return nil, nilHandleError("op take streaming response")
		}
		return newStreamingResponseFromPtr(outStream), nil
	case OpCompletedErr:
		return nil, takeOperationError(op, "request send streaming")
	case OpCancelled:
		return nil, context.Canceled
	case OpConsumed:
		return nil, fmt.Errorf("lk: op already consumed")
	default:
		return nil, fmt.Errorf("lk: unexpected op state %s", state)
	}
}

func takeOperationError(op uintptr, action string) error {
	cell := acquireFFIOutCell()
	defer ffiOutCellPool.Put(cell)
	status := ffi_lk_op_take_error(op, uintptr(unsafe.Pointer(&cell[0])))
	outErr := cell[0]
	if err := extractError(outErr); err != nil {
		return err
	}
	if err := statusError(status, action); err != nil {
		return err
	}

	return fmt.Errorf("lk: %s failed", action)
}
