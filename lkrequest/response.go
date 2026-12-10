package lkrequest

import (
	"encoding/json"
	"net/http"
	"runtime"
	"sync"
	"unsafe"
)

// responseBody buffers the response body. It is kept separate from Response so
// that the UnmarshalJSON field can close over it without capturing the
// Response itself: a bound method value (or any closure referencing the
// Response) would make the object reference itself, and the runtime never runs
// finalizers for objects that are part of a reference cycle — which would
// silently disable the SetFinalizer safety net in newResponseFromPtr.
type responseBody struct {
	ptr    uintptr
	once   sync.Once
	cached []byte
}

func (b *responseBody) get() []byte {
	if b == nil || b.ptr == 0 {
		return nil
	}
	b.once.Do(func() {
		cell := acquireFFIOutCell()
		defer ffiOutCellPool.Put(cell)
		if ffi_lk_response_body(
			b.ptr,
			uintptr(unsafe.Pointer(&cell[0])),
			uintptr(unsafe.Pointer(&cell[1])),
		) != ffiStatusOK {
			return
		}

		bodyLen := cell[1]
		if bodyLen == 0 {
			b.cached = []byte{}
			return
		}

		out := make([]byte, int(bodyLen))
		if ffi_lk_response_copy_body(
			b.ptr,
			bytesPtr(out),
			uintptr(len(out)),
			uintptr(unsafe.Pointer(&cell[2])),
		) == ffiStatusOK {
			b.cached = out[:cell[2]]
		}
	})
	return b.cached
}

// release drops the buffered body and stops further reads; called from
// Response.Close once the underlying handle is about to be freed.
func (b *responseBody) release() {
	if b == nil {
		return
	}
	b.ptr = 0
	b.cached = nil
}

// Response is a response whose body has been read in full, as Request.Send
// returns it. Its accessors return zero values once it is closed. Close it when
// done.
type Response struct {
	ptr  uintptr
	once sync.Once
	body *responseBody
	// UnmarshalJSON decodes the body as JSON into v, as json.Unmarshal does.
	UnmarshalJSON func(v any) error
}

func newResponseFromPtr(ptr uintptr) *Response {
	if ptr == 0 {
		return nil
	}

	body := &responseBody{ptr: ptr}
	resp := &Response{ptr: ptr, body: body}
	// Capture body, never resp — see the responseBody doc comment.
	resp.UnmarshalJSON = func(v any) error {
		return json.Unmarshal(body.get(), v)
	}
	runtime.SetFinalizer(resp, (*Response).Close)
	return resp
}

// StatusCode returns the HTTP status code, or 0 if r is closed.
func (r *Response) StatusCode() int {
	if r == nil || r.ptr == 0 {
		return 0
	}
	return int(ffi_lk_response_status(r.ptr))
}

// Version returns the HTTP version of the response, or HttpVersionUnknown if it
// is not known.
func (r *Response) Version() HttpVersion {
	if r == nil || r.ptr == 0 {
		return HttpVersionUnknown
	}

	cell := acquireFFIOutCell()
	defer ffiOutCellPool.Put(cell)
	if ffi_lk_response_version(r.ptr, uintptr(unsafe.Pointer(&cell[0]))) != ffiStatusOK {
		return HttpVersionUnknown
	}

	return HttpVersion(int32(uint32(cell[0])))
}

// URL returns the URL the response came from, which after redirects is the last
// one followed.
func (r *Response) URL() string {
	defer runtime.KeepAlive(r)
	if r == nil || r.ptr == 0 {
		return ""
	}

	cell := acquireFFIOutCell()
	defer ffiOutCellPool.Put(cell)
	if ffi_lk_response_url(r.ptr, uintptr(unsafe.Pointer(&cell[0])), uintptr(unsafe.Pointer(&cell[1]))) != ffiStatusOK {
		return ""
	}

	return goStringN(unsafe.Pointer(cell[0]), cell[1])
}

// HeaderCount returns the number of response headers, counting each value of a
// repeated header.
func (r *Response) HeaderCount() int {
	if r == nil || r.ptr == 0 {
		return 0
	}
	return int(ffi_lk_response_header_count(r.ptr))
}

// HeaderAt returns the name, in lowercase, and the value of the header at
// index, from 0 to HeaderCount()-1, or two empty strings if index is out of
// range. The values of a repeated header sit next to each other.
func (r *Response) HeaderAt(index int) (name, value string) {
	defer runtime.KeepAlive(r)
	if r == nil || r.ptr == 0 || index < 0 {
		return "", ""
	}

	cell := acquireFFIOutCell()
	defer ffiOutCellPool.Put(cell)
	if ffi_lk_response_header_name_at(
		r.ptr,
		uintptr(index),
		uintptr(unsafe.Pointer(&cell[0])),
		uintptr(unsafe.Pointer(&cell[1])),
	) != ffiStatusOK {
		return "", ""
	}

	if ffi_lk_response_header_value_at(
		r.ptr,
		uintptr(index),
		uintptr(unsafe.Pointer(&cell[2])),
		uintptr(unsafe.Pointer(&cell[3])),
	) != ffiStatusOK {
		return "", ""
	}

	return goStringN(unsafe.Pointer(cell[0]), cell[1]), goStringN(unsafe.Pointer(cell[2]), cell[3])
}

// Header returns the first value of the header name, matched without regard to
// case, or "" if the response has none.
func (r *Response) Header(name string) string {
	defer runtime.KeepAlive(r)
	if r == nil || r.ptr == 0 {
		return ""
	}

	cell := acquireFFIOutCell()
	defer ffiOutCellPool.Put(cell)
	namePtr, nameBuf := stringToCString(name)
	status := ffi_lk_response_get_header_by_name(
		r.ptr,
		namePtr,
		uintptr(len(name)),
		uintptr(unsafe.Pointer(&cell[0])),
		uintptr(unsafe.Pointer(&cell[1])),
		uintptr(unsafe.Pointer(&cell[2])),
	)
	valuePtr, valueLen, outErr := unsafe.Pointer(cell[0]), cell[1], cell[2]
	runtime.KeepAlive(nameBuf)

	if outErr != 0 {
		ffi_lk_error_free(outErr)
	}
	if status != ffiStatusOK {
		return ""
	}

	return goStringN(valuePtr, valueLen)
}

// Headers returns all response headers as an http.Header.
func (r *Response) Headers() http.Header {
	headers := make(http.Header, r.HeaderCount())
	for i := 0; i < r.HeaderCount(); i++ {
		name, value := r.HeaderAt(i)
		if name == "" {
			continue
		}
		headers.Add(name, value)
	}
	return headers
}

// Body returns the response body, decompressed unless Request.SetAutoDecompress
// turned that off. Every call returns the same slice, so copy it before
// changing it. Body returns nil once r is closed.
func (r *Response) Body() []byte {
	if r == nil {
		return nil
	}
	return r.body.get()
}

// Bytes is Body.
func (r *Response) Bytes() []byte {
	return r.Body()
}

// String returns the body as a string, without checking that it is valid UTF-8;
// Text does check.
func (r *Response) String() string {
	return string(r.Body())
}

// ContentLength returns the value of the Content-Length header, or -1 if the
// response has none. A decompressed body can be longer. It returns 0 if r is
// closed.
func (r *Response) ContentLength() int64 {
	if r == nil || r.ptr == 0 {
		return 0
	}
	return ffi_lk_response_content_length(r.ptr)
}

// DiagnosticsJSON describes how the request went as a JSON object: the time
// each phase took in milliseconds ("dns_ms", "tcp_ms", "tls_ms", "quic_ms",
// "ttfb_ms" and "total_ms"), the remote address, the protocol and TLS cipher
// suite used and the trust anchor outcome.
func (r *Response) DiagnosticsJSON() string {
	defer runtime.KeepAlive(r)
	if r == nil || r.ptr == 0 {
		return ""
	}

	cell := acquireFFIOutCell()
	defer ffiOutCellPool.Put(cell)
	if ffi_lk_response_get_diagnostics_json(r.ptr, uintptr(unsafe.Pointer(&cell[0]))) != ffiStatusOK {
		return ""
	}

	return goCString(unsafe.Pointer(cell[0]))
}

// Text returns the body as a string, with an error if it is not valid UTF-8.
func (r *Response) Text() (string, error) {
	defer runtime.KeepAlive(r)
	if r == nil || r.ptr == 0 {
		return "", ErrNilHandle
	}

	cell := acquireFFIOutCell()
	defer ffiOutCellPool.Put(cell)
	status := ffi_lk_response_text(r.ptr, uintptr(unsafe.Pointer(&cell[0])), uintptr(unsafe.Pointer(&cell[1])), uintptr(unsafe.Pointer(&cell[2])))
	if err := extractError(cell[2]); err != nil {
		return "", err
	}
	if err := statusError(status, "response text"); err != nil {
		return "", err
	}
	return goStringN(unsafe.Pointer(cell[0]), cell[1]), nil
}

// ErrorForStatus returns an *LkError with code ErrStatus if the status code is
// 4xx or 5xx, and nil otherwise.
func (r *Response) ErrorForStatus() error {
	if r == nil || r.ptr == 0 {
		return ErrNilHandle
	}

	cell := acquireFFIOutCell()
	defer ffiOutCellPool.Put(cell)
	ffi_lk_response_error_for_status(r.ptr, uintptr(unsafe.Pointer(&cell[0])))
	return extractError(cell[0])
}

// CookieCount returns the number of Set-Cookie headers in the response.
func (r *Response) CookieCount() int {
	if r == nil || r.ptr == 0 {
		return 0
	}
	return int(ffi_lk_response_cookie_count(r.ptr))
}

// Cookies returns every Set-Cookie carried by the response, in wire order. It
// is the aggregate counterpart to CookieAt, mirroring how Headers relates to
// HeaderAt. Entries the library reports with an empty name are skipped.
func (r *Response) Cookies() []Cookie {
	count := r.CookieCount()
	if count == 0 {
		return nil
	}

	cookies := make([]Cookie, 0, count)
	for i := 0; i < count; i++ {
		name, value := r.CookieAt(i)
		if name == "" {
			continue
		}
		cookies = append(cookies, Cookie{Name: name, Value: value})
	}
	return cookies
}

// CookieAt returns the name and value of the response Set-Cookie at index, in
// wire order, or two empty strings if index is out of range.
func (r *Response) CookieAt(index int) (name, value string) {
	defer runtime.KeepAlive(r)
	if r == nil || r.ptr == 0 || index < 0 {
		return "", ""
	}

	cell := acquireFFIOutCell()
	defer ffiOutCellPool.Put(cell)
	if ffi_lk_response_cookie_at(r.ptr, uintptr(index), uintptr(unsafe.Pointer(&cell[0])), uintptr(unsafe.Pointer(&cell[1])), uintptr(unsafe.Pointer(&cell[2])), uintptr(unsafe.Pointer(&cell[3]))) != ffiStatusOK {
		return "", ""
	}
	return goStringN(unsafe.Pointer(cell[0]), cell[1]), goStringN(unsafe.Pointer(cell[2]), cell[3])
}

// NegotiatedVersion reports the HTTP version actually negotiated for the
// connection (via ALPN / Alt-Svc), which may differ from the version carried
// by the final response. Returns HttpVersionUnknown when the loaded library
// predates this accessor or the version is unavailable.
func (r *Response) NegotiatedVersion() HttpVersion {
	if r == nil || r.ptr == 0 || ffi_lk_response_negotiated_version == nil {
		return HttpVersionUnknown
	}

	cell := acquireFFIOutCell()
	defer ffiOutCellPool.Put(cell)
	if ffi_lk_response_negotiated_version(r.ptr, uintptr(unsafe.Pointer(&cell[0]))) != ffiStatusOK {
		return HttpVersionUnknown
	}
	return HttpVersion(int32(uint32(cell[0])))
}

// CookieNameAt returns the name of the response Set-Cookie at index, or "".
// It is the single-field counterpart to CookieAt.
func (r *Response) CookieNameAt(index int) string {
	defer runtime.KeepAlive(r)
	if r == nil || r.ptr == 0 || index < 0 || ffi_lk_response_cookie_name_at == nil {
		return ""
	}

	cell := acquireFFIOutCell()
	defer ffiOutCellPool.Put(cell)
	if ffi_lk_response_cookie_name_at(r.ptr, uintptr(index), uintptr(unsafe.Pointer(&cell[0])), uintptr(unsafe.Pointer(&cell[1]))) != ffiStatusOK {
		return ""
	}
	return goStringN(unsafe.Pointer(cell[0]), cell[1])
}

// CookieValueAt returns the value of the response Set-Cookie at index, or "".
// It is the single-field counterpart to CookieAt.
func (r *Response) CookieValueAt(index int) string {
	defer runtime.KeepAlive(r)
	if r == nil || r.ptr == 0 || index < 0 || ffi_lk_response_cookie_value_at == nil {
		return ""
	}

	cell := acquireFFIOutCell()
	defer ffiOutCellPool.Put(cell)
	if ffi_lk_response_cookie_value_at(r.ptr, uintptr(index), uintptr(unsafe.Pointer(&cell[0])), uintptr(unsafe.Pointer(&cell[1]))) != ffiStatusOK {
		return ""
	}
	return goStringN(unsafe.Pointer(cell[0]), cell[1])
}

// WasRedirected reports whether the request followed at least one redirect.
func (r *Response) WasRedirected() bool {
	if r == nil || r.ptr == 0 {
		return false
	}
	return ffiBool(ffi_lk_response_was_redirected(r.ptr))
}

// RedirectCount returns the number of redirects the request followed.
func (r *Response) RedirectCount() int {
	if r == nil || r.ptr == 0 {
		return 0
	}
	return int(ffi_lk_response_redirect_count(r.ptr))
}

// Redirects returns the response redirect chain, oldest hop first. It is the
// aggregate counterpart to RedirectAt. Hops the library reports with an empty
// URL are skipped.
func (r *Response) Redirects() []Redirect {
	count := r.RedirectCount()
	if count == 0 {
		return nil
	}

	hops := make([]Redirect, 0, count)
	for i := 0; i < count; i++ {
		url, status := r.RedirectAt(i)
		if url == "" {
			continue
		}
		hops = append(hops, Redirect{URL: url, Status: status})
	}
	return hops
}

// RedirectAt returns the URL that answered with the redirect at index, oldest
// first, together with its status code, or "" and 0 if index is out of range.
// URL returns where the redirects led.
func (r *Response) RedirectAt(index int) (url string, status int) {
	defer runtime.KeepAlive(r)
	if r == nil || r.ptr == 0 || index < 0 {
		return "", 0
	}

	cell := acquireFFIOutCell()
	defer ffiOutCellPool.Put(cell)
	if ffi_lk_response_redirect_at(r.ptr, uintptr(index), uintptr(unsafe.Pointer(&cell[0])), uintptr(unsafe.Pointer(&cell[1])), uintptr(unsafe.Pointer(&cell[2]))) != ffiStatusOK {
		return "", 0
	}
	return goStringN(unsafe.Pointer(cell[0]), cell[1]), int(uint16(cell[2]))
}

// RedirectURLAt returns the URL of the redirect hop at index, or "".
// It is the single-field counterpart to RedirectAt.
func (r *Response) RedirectURLAt(index int) string {
	defer runtime.KeepAlive(r)
	if r == nil || r.ptr == 0 || index < 0 || ffi_lk_response_redirect_url_at == nil {
		return ""
	}

	cell := acquireFFIOutCell()
	defer ffiOutCellPool.Put(cell)
	if ffi_lk_response_redirect_url_at(r.ptr, uintptr(index), uintptr(unsafe.Pointer(&cell[0])), uintptr(unsafe.Pointer(&cell[1]))) != ffiStatusOK {
		return ""
	}
	return goStringN(unsafe.Pointer(cell[0]), cell[1])
}

// RedirectStatusAt returns the HTTP status code of the redirect hop at index,
// or 0. It is the single-field counterpart to RedirectAt.
func (r *Response) RedirectStatusAt(index int) int {
	if r == nil || r.ptr == 0 || index < 0 || ffi_lk_response_redirect_status_at == nil {
		return 0
	}
	return int(ffi_lk_response_redirect_status_at(r.ptr, uintptr(index)))
}

// Close frees the response. Close may be called more than once.
func (r *Response) Close() {
	if r == nil {
		return
	}

	r.once.Do(func() {
		ptr := r.ptr
		r.ptr = 0
		r.body.release()
		runtime.SetFinalizer(r, nil)
		if ptr != 0 {
			ffi_lk_response_free(ptr)
		}
	})
}
