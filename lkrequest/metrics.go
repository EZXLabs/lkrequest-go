package lkrequest

import (
	"unsafe"
)

// MetricsSnapshot is a read-only snapshot of process-level runtime metrics.
//
// Each field except ActiveConnections is a cumulative count since the process started. Note: It only actually accumulates when the underlying lkrequest
// library is built with the telemetry feature; otherwise, all fields are always 0 (the call itself will still return successfully).
//
// The field layout of this struct strictly corresponds to the C-side lk_metrics_snapshot_t (6 uint64 values) for direct FFI filling.
type MetricsSnapshot struct {
	// BytesIn counts the bytes received, TLS and HTTP framing included.
	BytesIn uint64
	// BytesOut counts the bytes sent.
	BytesOut uint64
	// RequestsTotal counts the requests completed.
	RequestsTotal uint64
	// RequestsFailed counts the completed requests that ended in an error.
	RequestsFailed uint64
	// ActiveConnections is the number of connections open now.
	ActiveConnections uint64
	// TotalConnections counts the connections opened.
	TotalConnections uint64
}

// Metrics reads a snapshot of current process-level runtime metrics for integration with monitoring pipelines such as
// Prometheus / OpenTelemetry. This call is read-only and has minimal overhead.
func Metrics() (MetricsSnapshot, error) {
	cell := acquireFFIOutCell()
	defer ffiOutCellPool.Put(cell)
	status := ffi_lk_metrics_snapshot(uintptr(unsafe.Pointer(&cell[0])))
	if err := statusError(status, "metrics snapshot"); err != nil {
		return MetricsSnapshot{}, err
	}
	return *(*MetricsSnapshot)(unsafe.Pointer(&cell[0])), nil
}
