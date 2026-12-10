package lkrequest

import (
	"context"
	"fmt"
	"runtime"
	"sync"
	"sync/atomic"
	"unsafe"
)

// SessionPoolGuard represents a lease on a session from a SessionPool.
type SessionPoolGuard struct {
	ptr  uintptr
	once sync.Once
}

func newSessionPoolGuardFromPtr(ptr uintptr) *SessionPoolGuard {
	if ptr == 0 {
		return nil
	}

	g := &SessionPoolGuard{ptr: ptr}
	runtime.SetFinalizer(g, (*SessionPoolGuard).Close)
	return g
}

// NewRequest creates a new Request from this guard's session.
// The request holds an internal reference to the session; the guard may be freed independently.
func (g *SessionPoolGuard) NewRequest(method, url string) (*Request, error) {
	if g == nil || g.ptr == 0 {
		return nil, ErrNilHandle
	}

	cell := acquireFFIOutCell()
	defer ffiOutCellPool.Put(cell)
	methodPtr, methodBuf := stringToCString(method)
	urlPtr, urlBuf := stringToCString(url)
	status := ffi_lk_session_pool_guard_request_new(g.ptr, methodPtr, uintptr(len(method)), urlPtr, uintptr(len(url)), uintptr(unsafe.Pointer(&cell[0])), uintptr(unsafe.Pointer(&cell[1])))
	outRequest, outErr := cell[0], cell[1]
	runtime.KeepAlive(methodBuf)
	runtime.KeepAlive(urlBuf)
	runtime.KeepAlive(g)

	if err := extractError(outErr); err != nil {
		return nil, err
	}
	if err := statusError(status, "session pool guard request new"); err != nil {
		return nil, err
	}
	if outRequest == 0 {
		return nil, nilHandleError("session pool guard request new")
	}

	return newRequestFromPtr(outRequest, nil, method, url), nil
}

// Close returns the guard's session to the pool, or discards it if
// SessionPool.MarkBad was called on the guard. Requests already created from
// the guard keep working. Close may be called more than once.
func (g *SessionPoolGuard) Close() {
	if g == nil {
		return
	}

	g.once.Do(func() {
		ptr := g.ptr
		g.ptr = 0
		runtime.SetFinalizer(g, nil)
		if ptr != 0 {
			ffi_lk_session_pool_guard_free(ptr)
		}
	})
}

// SessionPool manages a pool of sessions, each backed by a different proxy.
type SessionPool struct {
	ptr  uintptr
	once sync.Once
}

func newSessionPoolFromPtr(ptr uintptr) *SessionPool {
	if ptr == 0 {
		return nil
	}

	p := &SessionPool{ptr: ptr}
	runtime.SetFinalizer(p, (*SessionPool).Close)
	return p
}

func (p *SessionPool) loadPtr() uintptr {
	if p == nil {
		return 0
	}
	return atomic.LoadUintptr(&p.ptr)
}

// Acquire leases a session: an idle one when there is one, otherwise a new
// session on a newly leased proxy. Leasing the proxy waits as
// ProxyPool.Acquire does, so while every proxy is cooling down or removed,
// Acquire blocks. Use AcquireAsync to bound the wait.
func (p *SessionPool) Acquire() (*SessionPoolGuard, error) {
	ptr := p.loadPtr()
	if ptr == 0 {
		return nil, ErrNilHandle
	}

	cell := acquireFFIOutCell()
	status := ffi_lk_session_pool_acquire(ptr, uintptr(unsafe.Pointer(&cell[0])), uintptr(unsafe.Pointer(&cell[1])))
	outGuard, outErr := cell[0], cell[1]
	ffiOutCellPool.Put(cell)
	runtime.KeepAlive(p)

	if err := extractError(outErr); err != nil {
		return nil, err
	}
	if err := statusError(status, "session pool acquire"); err != nil {
		return nil, err
	}
	if outGuard == 0 {
		return nil, nilHandleError("session pool acquire")
	}

	return newSessionPoolGuardFromPtr(outGuard), nil
}

// AcquireAsync is Acquire bounded by ctx. If ctx ends first, it gives up the
// wait and returns ctx's error.
func (p *SessionPool) AcquireAsync(ctx context.Context) (*SessionPoolGuard, error) {
	if ctx == nil {
		ctx = context.Background()
	}
	ptr := p.loadPtr()
	if ptr == 0 {
		return nil, ErrNilHandle
	}

	cell := acquireFFIOutCell()
	status := ffi_lk_session_pool_acquire_async(ptr, uintptr(unsafe.Pointer(&cell[0])), uintptr(unsafe.Pointer(&cell[1])))
	outOp, outErr := cell[0], cell[1]
	ffiOutCellPool.Put(cell)
	runtime.KeepAlive(p)

	if err := extractError(outErr); err != nil {
		return nil, err
	}
	if err := statusError(status, "session pool acquire async"); err != nil {
		return nil, err
	}
	if outOp == 0 {
		return nil, nilHandleError("session pool acquire async")
	}
	defer ffi_lk_op_free(outOp)

	state, err := waitForOp(ctx, outOp)
	if err != nil {
		return nil, err
	}

	return takeSessionPoolGuardFromOp(outOp, state)
}

// AcquireFresh marks badGuard as MarkBad does and acquires another session.
// badGuard keeps its proxy permit until it is closed, so with every permit in
// use, close badGuard and call Acquire instead.
func (p *SessionPool) AcquireFresh(badGuard *SessionPoolGuard) (*SessionPoolGuard, error) {
	ptr := p.loadPtr()
	if ptr == 0 {
		return nil, ErrNilHandle
	}

	var badPtr uintptr
	if badGuard != nil {
		badPtr = badGuard.ptr
	}

	cell := acquireFFIOutCell()
	status := ffi_lk_session_pool_acquire_fresh(ptr, badPtr, uintptr(unsafe.Pointer(&cell[0])), uintptr(unsafe.Pointer(&cell[1])))
	outGuard, outErr := cell[0], cell[1]
	ffiOutCellPool.Put(cell)
	runtime.KeepAlive(p)
	runtime.KeepAlive(badGuard)

	if err := extractError(outErr); err != nil {
		return nil, err
	}
	if err := statusError(status, "session pool acquire fresh"); err != nil {
		return nil, err
	}
	if outGuard == 0 {
		return nil, nilHandleError("session pool acquire fresh")
	}

	return newSessionPoolGuardFromPtr(outGuard), nil
}

// MarkBad records a failure against the proxy of guard's session, and makes
// closing guard discard that session rather than return it to the idle pool.
func (p *SessionPool) MarkBad(guard *SessionPoolGuard) error {
	ptr := p.loadPtr()
	if ptr == 0 {
		return ErrNilHandle
	}

	var guardPtr uintptr
	if guard != nil {
		guardPtr = guard.ptr
	}

	status := ffi_lk_session_pool_mark_bad(ptr, guardPtr)
	runtime.KeepAlive(p)
	runtime.KeepAlive(guard)
	return statusError(status, "session pool mark bad")
}

// SessionPoolStats holds the pool's idle and max session counts.
type SessionPoolStats struct {
	// Idle is the number of sessions waiting in the pool to be acquired.
	Idle uint
	// Max is the most sessions the pool may hold.
	Max uint
}

// Stats reports how many idle sessions the pool holds and how many sessions it
// may hold.
func (p *SessionPool) Stats() (SessionPoolStats, error) {
	var stats SessionPoolStats
	ptr := p.loadPtr()
	if ptr == 0 {
		return stats, ErrNilHandle
	}

	cell := acquireFFIOutCell()
	defer ffiOutCellPool.Put(cell)
	status := ffi_lk_session_pool_stats(ptr, uintptr(unsafe.Pointer(&cell[0])), uintptr(unsafe.Pointer(&cell[1])))
	idle, max := cell[0], cell[1]
	runtime.KeepAlive(p)

	if err := statusError(status, "session pool stats"); err != nil {
		return stats, err
	}
	stats.Idle = uint(idle)
	stats.Max = uint(max)
	return stats, nil
}

// Close frees the pool. Close may be called more than once.
func (p *SessionPool) Close() {
	if p == nil {
		return
	}

	p.once.Do(func() {
		ptr := atomic.SwapUintptr(&p.ptr, 0)
		runtime.SetFinalizer(p, nil)
		if ptr != 0 {
			ffi_lk_session_pool_free(ptr)
		}
	})
}

func takeSessionPoolGuardFromOp(op uintptr, state OpState) (*SessionPoolGuard, error) {
	switch state {
	case OpCompletedOK:
		cell := acquireFFIOutCell()
		defer ffiOutCellPool.Put(cell)
		status := ffi_lk_op_take_session_pool_guard(op, uintptr(unsafe.Pointer(&cell[0])), uintptr(unsafe.Pointer(&cell[1])))
		outGuard, outErr := cell[0], cell[1]
		if err := extractError(outErr); err != nil {
			return nil, err
		}
		if err := statusError(status, "op take session pool guard"); err != nil {
			return nil, err
		}
		if outGuard == 0 {
			return nil, nilHandleError("op take session pool guard")
		}
		return newSessionPoolGuardFromPtr(outGuard), nil
	case OpCompletedErr:
		return nil, takeOperationError(op, "session pool acquire")
	case OpCancelled:
		return nil, context.Canceled
	case OpConsumed:
		return nil, fmt.Errorf("lk: op already consumed")
	default:
		return nil, fmt.Errorf("lk: unexpected op state %s", state)
	}
}

// SessionPoolBuilder builds a SessionPool with configuration.
type SessionPoolBuilder struct {
	ptr      uintptr
	firstErr error
	client   *Client
}

// NewSessionPoolBuilder returns a SessionPoolBuilder for a pool of sessions
// created from client, each going through a proxy of its own. A nil or closed
// client makes Build fail with ErrNilHandle.
func NewSessionPoolBuilder(client *Client) *SessionPoolBuilder {
	b := &SessionPoolBuilder{client: client}
	cp := client.loadPtr()
	if cp == 0 {
		b.firstErr = ErrNilHandle
		return b
	}

	b.ptr = ffi_lk_session_pool_builder_new(cp)
	if b.ptr == 0 {
		b.firstErr = nilHandleError("session pool builder new")
	}

	runtime.SetFinalizer(b, (*SessionPoolBuilder).finalize)
	runtime.KeepAlive(client)
	return b
}

func (b *SessionPoolBuilder) finalize() {
	b.release()
}

func (b *SessionPoolBuilder) release() {
	if b == nil {
		return
	}

	ptr := b.ptr
	b.ptr = 0
	runtime.SetFinalizer(b, nil)
	if ptr != 0 {
		ffi_lk_session_pool_builder_free(ptr)
	}
}

func (b *SessionPoolBuilder) check() bool {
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

func (b *SessionPoolBuilder) setStatus(status int32, action string) *SessionPoolBuilder {
	if err := statusError(status, action); err != nil && b.firstErr == nil {
		b.firstErr = err
	}
	return b
}

// AddProxy adds the proxy at url to the pool's list. A pool with neither
// proxies nor a provider creates sessions that connect directly.
func (b *SessionPoolBuilder) AddProxy(url string) *SessionPoolBuilder {
	if !b.check() {
		return b
	}

	urlPtr, urlBuf := stringToCString(url)
	status := ffi_lk_session_pool_builder_add_proxy(b.ptr, urlPtr, uintptr(len(url)))
	runtime.KeepAlive(urlBuf)
	return b.setStatus(status, "session pool builder add proxy")
}

// AddProxies adds each proxy in urls, as AddProxy does.
func (b *SessionPoolBuilder) AddProxies(urls []string) *SessionPoolBuilder {
	if !b.check() {
		return b
	}
	if len(urls) == 0 {
		return b
	}

	ptrs := make([]uintptr, len(urls))
	lens := make([]uintptr, len(urls))
	bufs := make([][]byte, len(urls))
	for i, u := range urls {
		p, buf := stringToCString(u)
		ptrs[i] = p
		lens[i] = uintptr(len(u))
		bufs[i] = buf
	}

	ptrsPtr, lensPtr := unsafe.Pointer(&ptrs[0]), unsafe.Pointer(&lens[0])
	escapeToHeap(ptrsPtr)
	escapeToHeap(lensPtr)
	status := ffi_lk_session_pool_builder_add_proxies(b.ptr, uintptr(ptrsPtr), uintptr(lensPtr), uintptr(len(urls)))
	runtime.KeepAlive(ptrs)
	runtime.KeepAlive(lens)
	runtime.KeepAlive(bufs)
	return b.setStatus(status, "session pool builder add proxies")
}

// SetRotation sets the order in which new sessions take proxies from the list;
// the default is RotationRoundRobin. It does not apply to a provider set with
// SetProvider.
func (b *SessionPoolBuilder) SetRotation(strategy RotationStrategy) *SessionPoolBuilder {
	if !b.check() {
		return b
	}
	return b.setStatus(ffi_lk_session_pool_builder_set_rotation(b.ptr, int32(strategy)), "session pool builder set rotation")
}

// SetProxyBuffer has a background thread fetch up to capacity proxies from the
// provider ahead of time, so that a new session does not wait for one. It suits
// providers that are slow to produce a proxy.
func (b *SessionPoolBuilder) SetProxyBuffer(capacity uint) *SessionPoolBuilder {
	if !b.check() {
		return b
	}
	return b.setStatus(ffi_lk_session_pool_builder_set_proxy_buffer(b.ptr, uintptr(capacity)), "session pool builder set proxy buffer")
}

// SetMaxSessions caps the sessions the pool holds; the default is 100.
func (b *SessionPoolBuilder) SetMaxSessions(n uint) *SessionPoolBuilder {
	if !b.check() {
		return b
	}
	return b.setStatus(ffi_lk_session_pool_builder_set_max_sessions(b.ptr, uintptr(n)), "session pool builder set max sessions")
}

// SetIdleTimeout discards sessions left idle in the pool longer than ms
// milliseconds; the default is 5 minutes.
func (b *SessionPoolBuilder) SetIdleTimeout(ms uint64) *SessionPoolBuilder {
	if !b.check() {
		return b
	}
	return b.setStatus(ffi_lk_session_pool_builder_set_idle_timeout(b.ptr, ms), "session pool builder set idle timeout")
}

// SetHealthCheck has the pool test each proxy in its list every intervalMs
// milliseconds by connecting through it to host:port, allowing timeoutMs
// milliseconds for each test. A proxy that fails a test counts a failure toward
// SetBadProxyConfig, and a cooling-down proxy that passes recovers early.
// Proxies from a provider and MASQUE proxies are not tested.
func (b *SessionPoolBuilder) SetHealthCheck(host string, port uint16, intervalMs, timeoutMs uint64) *SessionPoolBuilder {
	if !b.check() {
		return b
	}

	hostPtr, hostBuf := stringToCString(host)
	status := ffi_lk_session_pool_builder_set_health_check(b.ptr, hostPtr, uintptr(len(host)), port, intervalMs, timeoutMs)
	runtime.KeepAlive(hostBuf)
	return b.setStatus(status, "session pool builder set health check")
}

// SetProvider takes proxies from provider instead of from the list AddProxy
// builds.
func (b *SessionPoolBuilder) SetProvider(provider ProxyProvider) *SessionPoolBuilder {
	if !b.check() {
		return b
	}

	ffiProvider, release, err := newFFIProxyProvider(provider)
	if err != nil {
		if b.firstErr == nil {
			b.firstErr = err
		}
		return b
	}

	status := setSessionPoolProvider(b.ptr, ffiProvider)
	runtime.KeepAlive(ffiProvider)
	if status != ffiStatusOK {
		release()
	}
	return b.setStatus(status, "session pool builder set provider")
}

// SetBadProxyConfig sets when the pool stops using a proxy: after
// failureThreshold failures within windowMs milliseconds the proxy cools down
// for cooldownMs milliseconds, and after maxCooldowns cooldowns it is removed
// for good, unless maxCooldowns is math.MaxUint32. The defaults are 3 failures
// in 60 seconds, a 5-minute cooldown and 5 cooldowns. Failures come from
// MarkBad and the health check, and only proxies from a list keep a failure
// history.
func (b *SessionPoolBuilder) SetBadProxyConfig(failureThreshold uint32, windowMs, cooldownMs uint64, maxCooldowns uint32) *SessionPoolBuilder {
	if !b.check() {
		return b
	}
	return b.setStatus(ffi_lk_session_pool_builder_set_bad_proxy_config(b.ptr, failureThreshold, windowMs, cooldownMs, maxCooldowns), "session pool builder set bad proxy config")
}

// Build creates the pool, or returns the first error a setter recorded. Either
// way it releases the builder, which cannot be used again.
func (b *SessionPoolBuilder) Build() (*SessionPool, error) {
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
	status := ffi_lk_session_pool_builder_build(b.ptr, uintptr(unsafe.Pointer(&cell[0])), uintptr(unsafe.Pointer(&cell[1])))
	outPool, outErr := cell[0], cell[1]
	runtime.KeepAlive(b.client)

	if err := extractError(outErr); err != nil {
		return nil, err
	}
	if err := statusError(status, "session pool builder build"); err != nil {
		return nil, err
	}
	if outPool == 0 {
		return nil, nilHandleError("session pool builder build")
	}

	return newSessionPoolFromPtr(outPool), nil
}
