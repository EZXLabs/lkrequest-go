package lkrequest

import (
	"errors"
	"unsafe"
)

var (
	// ErrRequestConsumed is returned when a request that was already sent is
	// sent again. Request.Clone makes a copy that can be sent.
	ErrRequestConsumed = errors.New("lk: request already consumed")
	// ErrNilHandle is returned when a method is called on a nil or closed
	// value, or is given one.
	ErrNilHandle = errors.New("lk: nil handle")
)

// LkError is a failure the library reports. Besides the message it carries an
// ErrorCode, the Phase of the request that failed, whether trying again may
// succeed, the HTTP status the failure concerns and diagnostics. Use errors.As
// to get it from an error. Its methods are safe to call on a nil *LkError.
type LkError struct {
	msg         string
	code        ErrorCode
	phase       Phase
	retryable   bool
	httpStatus  int32
	diagnostics string
	// attemptSummary is copied with the rest, as the handle is freed at once.
	attemptSummary string
}

func extractError(errPtr uintptr) error {
	if errPtr == 0 {
		return nil
	}

	e := &LkError{}
	e.code = ErrorCode(ffi_lk_error_code(errPtr))
	e.phase = Phase(ffi_lk_error_phase(errPtr))
	e.retryable = ffiBool(ffi_lk_error_is_retryable(errPtr))
	e.httpStatus = ffi_lk_error_http_status(errPtr)

	cell := acquireFFIOutCell()
	defer ffiOutCellPool.Put(cell)
	if ffi_lk_error_message(
		errPtr,
		uintptr(unsafe.Pointer(&cell[0])),
		uintptr(unsafe.Pointer(&cell[1])),
	) == ffiStatusOK {
		e.msg = goStringN(unsafe.Pointer(cell[0]), cell[1])
	}
	if e.msg == "" {
		if e.code != 0 {
			e.msg = e.code.String()
		} else {
			e.msg = "lk: ffi error"
		}
	}

	if ffi_lk_error_get_diagnostics_json(errPtr, uintptr(unsafe.Pointer(&cell[2]))) == ffiStatusOK && cell[2] != 0 {
		e.diagnostics = goCString(unsafe.Pointer(cell[2]))
	}
	e.attemptSummary = copyAttemptSummary(ffi_lk_error_copy_attempt_summary_json, errPtr)

	ffi_lk_error_free(errPtr)
	return e
}

// Error returns the library's message.
func (e *LkError) Error() string {
	if e == nil {
		return ErrNilHandle.Error()
	}
	return e.msg
}

// Code returns the class of the failure, or 0 for a nil e.
func (e *LkError) Code() ErrorCode {
	if e == nil {
		return 0
	}
	return e.code
}

// Phase returns the stage of the request in which the failure occurred.
func (e *LkError) Phase() Phase {
	if e == nil {
		return 0
	}
	return e.phase
}

// IsRetryable reports whether the library considers the failure transient, so
// that trying again may succeed. The retry policies of SessionBuilder rely on
// it.
func (e *LkError) IsRetryable() bool {
	if e == nil {
		return false
	}
	return e.retryable
}

// HttpStatus returns the HTTP status code the failure concerns, such as the 4xx
// or 5xx status of an ErrStatus failure, or -1 if there is none.
func (e *LkError) HttpStatus() int32 {
	if e == nil {
		return 0
	}
	return e.httpStatus
}

// DiagnosticsJSON describes the failed request in the format of
// Response.DiagnosticsJSON, as far as it got, and the reason a preset was
// refused if that is what failed.
func (e *LkError) DiagnosticsJSON() string {
	if e == nil {
		return ""
	}
	return e.diagnostics
}

// Close is a no-op retained for backward compatibility.
// FFI resources are now freed eagerly when the error is created.
func (e *LkError) Close() {}
