package lkrequest

import (
	"io"
	"net/http"
	"runtime"
	"sync"
	"unsafe"
)

// StreamingResponse is a response whose body is read as it arrives, as
// Request.SendStreaming returns it. It implements io.ReadCloser. A
// StreamingResponse is not safe for concurrent use. Close it when done.
type StreamingResponse struct {
	ptr    uintptr
	buf    []byte
	offset int
	done   bool
	once   sync.Once
}

type chunkView struct {
	data    uintptr
	len     uintptr
	isFinal bool
}

func newStreamingResponseFromPtr(ptr uintptr) *StreamingResponse {
	if ptr == 0 {
		return nil
	}

	stream := &StreamingResponse{ptr: ptr}
	runtime.SetFinalizer(stream, (*StreamingResponse).finalize)
	return stream
}

func (s *StreamingResponse) finalize() {
	_ = s.Close()
}

// Read reads the next bytes of the body into p, returning io.EOF at its end. It
// blocks until more of the body arrives, the body ends or a timeout expires:
// the total timeout still applies, and so does the read-idle timeout if one is
// set.
func (s *StreamingResponse) Read(p []byte) (int, error) {
	if len(p) == 0 {
		return 0, nil
	}
	if s == nil || s.ptr == 0 {
		return 0, io.EOF
	}

	if s.offset < len(s.buf) {
		n := copy(p, s.buf[s.offset:])
		s.offset += n
		if s.offset >= len(s.buf) {
			s.buf = nil
			s.offset = 0
		}
		return n, nil
	}

	if s.done {
		return 0, io.EOF
	}

	// Reuse one cell for the loop: slots 0-2 match chunkView, slot 3 stores
	// outErr, and slot 4 stores readLen.
	cell := acquireFFIOutCell()
	defer ffiOutCellPool.Put(cell)
	for {
		*cell = [8]uintptr{}

		status := ffi_lk_stream_read(
			s.ptr,
			uintptr(unsafe.Pointer(&cell[0])),
			uintptr(unsafe.Pointer(&cell[3])),
		)
		chunk := *(*chunkView)(unsafe.Pointer(&cell[0]))
		if err := extractError(cell[3]); err != nil {
			return 0, err
		}
		if err := statusError(status, "stream read"); err != nil {
			return 0, err
		}

		if chunk.len == 0 {
			if chunk.isFinal {
				s.done = true
				return 0, io.EOF
			}
			continue
		}

		s.buf = make([]byte, int(chunk.len))
		s.offset = 0

		copyStatus := ffi_lk_stream_copy_chunk(
			s.ptr,
			bytesPtr(s.buf),
			uintptr(len(s.buf)),
			uintptr(unsafe.Pointer(&cell[4])),
		)
		readLen := cell[4]
		if err := statusError(copyStatus, "stream copy chunk"); err != nil {
			s.buf = nil
			return 0, err
		}

		s.buf = s.buf[:readLen]
		s.done = chunk.isFinal

		n := copy(p, s.buf)
		s.offset = n
		if s.offset >= len(s.buf) {
			s.buf = nil
			s.offset = 0
		}
		if n > 0 {
			return n, nil
		}
		if s.done {
			return 0, io.EOF
		}
	}
}

// Close stops reading and frees the response, discarding any body not yet read.
// It returns the error, if any, the library reports while closing. Close may be
// called more than once.
func (s *StreamingResponse) Close() error {
	if s == nil {
		return nil
	}

	var closeErr error
	s.once.Do(func() {
		ptr := s.ptr
		s.ptr = 0
		s.buf = nil
		s.offset = 0
		s.done = true
		runtime.SetFinalizer(s, nil)

		if ptr == 0 {
			return
		}

		if err := statusError(ffi_lk_stream_close(ptr), "stream close"); err != nil {
			closeErr = err
		}
		ffi_lk_streaming_response_free(ptr)
	})

	return closeErr
}

// StatusCode returns the HTTP status code, or 0 if s is closed.
func (s *StreamingResponse) StatusCode() int {
	if s == nil || s.ptr == 0 {
		return 0
	}
	return int(ffi_lk_streaming_response_status(s.ptr))
}

// HeaderCount returns the number of response headers, counting each value of a
// repeated header.
func (s *StreamingResponse) HeaderCount() int {
	if s == nil || s.ptr == 0 {
		return 0
	}
	return int(ffi_lk_streaming_response_header_count(s.ptr))
}

// HeaderAt returns the name, in lowercase, and the value of the header at
// index, from 0 to HeaderCount()-1, or two empty strings if index is out of
// range. The values of a repeated header sit next to each other.
func (s *StreamingResponse) HeaderAt(index int) (name, value string) {
	defer runtime.KeepAlive(s)
	if s == nil || s.ptr == 0 || index < 0 {
		return "", ""
	}

	cell := acquireFFIOutCell()
	defer ffiOutCellPool.Put(cell)
	if ffi_lk_streaming_response_header_name_at(
		s.ptr,
		uintptr(index),
		uintptr(unsafe.Pointer(&cell[0])),
		uintptr(unsafe.Pointer(&cell[1])),
	) != ffiStatusOK {
		return "", ""
	}

	if ffi_lk_streaming_response_header_value_at(
		s.ptr,
		uintptr(index),
		uintptr(unsafe.Pointer(&cell[2])),
		uintptr(unsafe.Pointer(&cell[3])),
	) != ffiStatusOK {
		return "", ""
	}

	return goStringN(unsafe.Pointer(cell[0]), cell[1]), goStringN(unsafe.Pointer(cell[2]), cell[3])
}

// Headers returns all response headers as an http.Header.
func (s *StreamingResponse) Headers() http.Header {
	headers := make(http.Header, s.HeaderCount())
	for i := 0; i < s.HeaderCount(); i++ {
		name, value := s.HeaderAt(i)
		if name == "" {
			continue
		}
		headers.Add(name, value)
	}
	return headers
}

// DiagnosticsJSON describes how the request went, as Response.DiagnosticsJSON
// does.
func (s *StreamingResponse) DiagnosticsJSON() string {
	defer runtime.KeepAlive(s)
	if s == nil || s.ptr == 0 {
		return ""
	}

	cell := acquireFFIOutCell()
	defer ffiOutCellPool.Put(cell)
	if ffi_lk_streaming_response_get_diagnostics_json(s.ptr, uintptr(unsafe.Pointer(&cell[0]))) != ffiStatusOK {
		return ""
	}
	return goCString(unsafe.Pointer(cell[0]))
}

// Header returns the first value of the header name, matched without regard to
// case, or "" if the response has none.
func (s *StreamingResponse) Header(name string) string {
	defer runtime.KeepAlive(s)
	if s == nil || s.ptr == 0 {
		return ""
	}

	cell := acquireFFIOutCell()
	defer ffiOutCellPool.Put(cell)
	namePtr, nameBuf := stringToCString(name)
	status := ffi_lk_streaming_response_get_header_by_name(s.ptr, namePtr, uintptr(len(name)), uintptr(unsafe.Pointer(&cell[0])), uintptr(unsafe.Pointer(&cell[1])), uintptr(unsafe.Pointer(&cell[2])))
	runtime.KeepAlive(nameBuf)
	if cell[2] != 0 {
		ffi_lk_error_free(cell[2])
	}
	if status != ffiStatusOK {
		return ""
	}
	return goStringN(unsafe.Pointer(cell[0]), cell[1])
}
