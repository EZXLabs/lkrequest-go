package lkrequest

import (
	"context"
	"fmt"
	"runtime"
	"sync"
	"sync/atomic"
	"unsafe"
)

// ProxyGuard represents a lease on a proxy from a ProxyPool.
type ProxyGuard struct {
	ptr  uintptr
	once sync.Once
}

func newProxyGuardFromPtr(ptr uintptr) *ProxyGuard {
	if ptr == 0 {
		return nil
	}

	g := &ProxyGuard{ptr: ptr}
	runtime.SetFinalizer(g, (*ProxyGuard).Close)
	return g
}

// URL returns the URL of the proxy the lease holds, or "" for a lease from a
// pool built without any proxy, which connects directly.
func (g *ProxyGuard) URL() string {
	defer runtime.KeepAlive(g)
	if g == nil || g.ptr == 0 {
		return ""
	}

	cell := acquireFFIOutCell()
	defer ffiOutCellPool.Put(cell)
	if ffi_lk_proxy_guard_url(g.ptr, uintptr(unsafe.Pointer(&cell[0])), uintptr(unsafe.Pointer(&cell[1]))) != ffiStatusOK {
		return ""
	}
	return goStringN(unsafe.Pointer(cell[0]), cell[1])
}

// MarkBad records a failure against the lease's proxy, as ProxyPool.MarkBad
// does. It does nothing for a direct lease or a proxy from a dynamic provider.
func (g *ProxyGuard) MarkBad() error {
	if g == nil || g.ptr == 0 {
		return ErrNilHandle
	}
	return statusError(ffi_lk_proxy_guard_mark_bad(g.ptr), "proxy guard mark bad")
}

// Close ends the lease, so that its permit can serve another Acquire. Close may
// be called more than once.
func (g *ProxyGuard) Close() {
	if g == nil {
		return
	}

	g.once.Do(func() {
		ptr := g.ptr
		g.ptr = 0
		runtime.SetFinalizer(g, nil)
		if ptr != 0 {
			ffi_lk_proxy_guard_free(ptr)
		}
	})
}

// ProxyPool manages a pool of proxies with rotation, health checking, etc.
type ProxyPool struct {
	ptr  uintptr
	once sync.Once
}

func newProxyPoolFromPtr(ptr uintptr) *ProxyPool {
	if ptr == 0 {
		return nil
	}

	p := &ProxyPool{ptr: ptr}
	runtime.SetFinalizer(p, (*ProxyPool).Close)
	return p
}

func (p *ProxyPool) loadPtr() uintptr {
	if p == nil {
		return 0
	}
	return atomic.LoadUintptr(&p.ptr)
}

// Acquire leases a proxy, blocking until the pool can hand one out. A pool
// with proxies never answers with a direct lease: while every proxy is cooling
// down, Acquire waits for one to recover, and once every proxy is removed for
// good it never returns. Use AcquireAsync to bound the wait.
func (p *ProxyPool) Acquire() (*ProxyGuard, error) {
	ptr := p.loadPtr()
	if ptr == 0 {
		return nil, ErrNilHandle
	}

	cell := acquireFFIOutCell()
	status := ffi_lk_proxy_pool_acquire(ptr, uintptr(unsafe.Pointer(&cell[0])), uintptr(unsafe.Pointer(&cell[1])))
	outGuard, outErr := cell[0], cell[1]
	ffiOutCellPool.Put(cell)
	runtime.KeepAlive(p)

	if err := extractError(outErr); err != nil {
		return nil, err
	}
	if err := statusError(status, "proxy pool acquire"); err != nil {
		return nil, err
	}
	if outGuard == 0 {
		return nil, nilHandleError("proxy pool acquire")
	}

	return newProxyGuardFromPtr(outGuard), nil
}

// AcquireAsync is Acquire bounded by ctx. If ctx ends first, it gives up the
// wait, frees the permit the acquisition held, and returns ctx's error.
func (p *ProxyPool) AcquireAsync(ctx context.Context) (*ProxyGuard, error) {
	if ctx == nil {
		ctx = context.Background()
	}
	ptr := p.loadPtr()
	if ptr == 0 {
		return nil, ErrNilHandle
	}

	cell := acquireFFIOutCell()
	status := ffi_lk_proxy_pool_acquire_async(ptr, uintptr(unsafe.Pointer(&cell[0])), uintptr(unsafe.Pointer(&cell[1])))
	outOp, outErr := cell[0], cell[1]
	ffiOutCellPool.Put(cell)
	runtime.KeepAlive(p)

	if err := extractError(outErr); err != nil {
		return nil, err
	}
	if err := statusError(status, "proxy pool acquire async"); err != nil {
		return nil, err
	}
	if outOp == 0 {
		return nil, nilHandleError("proxy pool acquire async")
	}
	defer ffi_lk_op_free(outOp)

	state, err := waitForOp(ctx, outOp)
	if err != nil {
		return nil, err
	}

	return takeProxyGuardFromOp(outOp, state)
}

// AcquireFresh marks badGuard's proxy bad and leases a proxy again, waiting as
// Acquire does. badGuard keeps its permit until it is closed.
func (p *ProxyPool) AcquireFresh(badGuard *ProxyGuard) (*ProxyGuard, error) {
	ptr := p.loadPtr()
	if ptr == 0 {
		return nil, ErrNilHandle
	}

	var badPtr uintptr
	if badGuard != nil {
		badPtr = badGuard.ptr
	}

	cell := acquireFFIOutCell()
	status := ffi_lk_proxy_pool_acquire_fresh(ptr, badPtr, uintptr(unsafe.Pointer(&cell[0])), uintptr(unsafe.Pointer(&cell[1])))
	outGuard, outErr := cell[0], cell[1]
	ffiOutCellPool.Put(cell)
	runtime.KeepAlive(p)
	runtime.KeepAlive(badGuard)

	if err := extractError(outErr); err != nil {
		return nil, err
	}
	if err := statusError(status, "proxy pool acquire fresh"); err != nil {
		return nil, err
	}
	if outGuard == 0 {
		return nil, nilHandleError("proxy pool acquire fresh")
	}

	return newProxyGuardFromPtr(outGuard), nil
}

// MarkBad records a failure against the proxy with the given identity, as
// reported by ProxyConfig.Identity — not its URL, which matches nothing. A
// cooldown or removal the failure triggers is in effect when MarkBad returns.
func (p *ProxyPool) MarkBad(identity string) error {
	ptr := p.loadPtr()
	if ptr == 0 {
		return ErrNilHandle
	}

	idPtr, idBuf := stringToCString(identity)
	status := ffi_lk_proxy_pool_mark_bad(ptr, idPtr, uintptr(len(identity)))
	runtime.KeepAlive(idBuf)
	return statusError(status, "proxy pool mark bad")
}

// MaxConcurrent returns how many leases the pool may have out at once, as
// ProxyPoolBuilder.SetMaxProxies set it. It returns 0 if the pool is closed.
func (p *ProxyPool) MaxConcurrent() uint {
	ptr := p.loadPtr()
	if ptr == 0 {
		return 0
	}
	return uint(ffi_lk_proxy_pool_max_concurrent(ptr))
}

// Close frees the pool. Close may be called more than once.
func (p *ProxyPool) Close() {
	if p == nil {
		return
	}

	p.once.Do(func() {
		ptr := atomic.SwapUintptr(&p.ptr, 0)
		runtime.SetFinalizer(p, nil)
		if ptr != 0 {
			ffi_lk_proxy_pool_free(ptr)
		}
	})
}

func takeProxyGuardFromOp(op uintptr, state OpState) (*ProxyGuard, error) {
	switch state {
	case OpCompletedOK:
		cell := acquireFFIOutCell()
		defer ffiOutCellPool.Put(cell)
		status := ffi_lk_op_take_proxy_guard(op, uintptr(unsafe.Pointer(&cell[0])), uintptr(unsafe.Pointer(&cell[1])))
		outGuard, outErr := cell[0], cell[1]
		if err := extractError(outErr); err != nil {
			return nil, err
		}
		if err := statusError(status, "op take proxy guard"); err != nil {
			return nil, err
		}
		if outGuard == 0 {
			return nil, nilHandleError("op take proxy guard")
		}
		return newProxyGuardFromPtr(outGuard), nil
	case OpCompletedErr:
		return nil, takeOperationError(op, "proxy pool acquire")
	case OpCancelled:
		return nil, context.Canceled
	case OpConsumed:
		return nil, fmt.Errorf("lk: op already consumed")
	default:
		return nil, fmt.Errorf("lk: unexpected op state %s", state)
	}
}

// ProxyPoolBuilder builds a ProxyPool with configuration.
type ProxyPoolBuilder struct {
	ptr      uintptr
	firstErr error
}

// NewProxyPoolBuilder returns a ProxyPoolBuilder for a pool with no proxies
// yet, round-robin rotation and up to 100 leases out at once.
func NewProxyPoolBuilder() *ProxyPoolBuilder {
	b := &ProxyPoolBuilder{ptr: ffi_lk_proxy_pool_builder_new()}
	if b.ptr == 0 {
		b.firstErr = nilHandleError("proxy pool builder new")
	}

	runtime.SetFinalizer(b, (*ProxyPoolBuilder).finalize)
	return b
}

func (b *ProxyPoolBuilder) finalize() {
	b.release()
}

func (b *ProxyPoolBuilder) release() {
	if b == nil {
		return
	}

	ptr := b.ptr
	b.ptr = 0
	runtime.SetFinalizer(b, nil)
	if ptr != 0 {
		ffi_lk_proxy_pool_builder_free(ptr)
	}
}

func (b *ProxyPoolBuilder) check() bool {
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

func (b *ProxyPoolBuilder) setStatus(status int32, action string) *ProxyPoolBuilder {
	if err := statusError(status, action); err != nil && b.firstErr == nil {
		b.firstErr = err
	}
	return b
}

// AddProxy adds the proxy at url to the pool's list. A pool with neither
// proxies nor a provider hands out direct leases, whose URL is empty.
func (b *ProxyPoolBuilder) AddProxy(url string) *ProxyPoolBuilder {
	if !b.check() {
		return b
	}

	urlPtr, urlBuf := stringToCString(url)
	status := ffi_lk_proxy_pool_builder_add_proxy(b.ptr, urlPtr, uintptr(len(url)))
	runtime.KeepAlive(urlBuf)
	return b.setStatus(status, "proxy pool builder add proxy")
}

// AddProxies adds each proxy in urls, as AddProxy does.
func (b *ProxyPoolBuilder) AddProxies(urls []string) *ProxyPoolBuilder {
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
	status := ffi_lk_proxy_pool_builder_add_proxies(b.ptr, uintptr(ptrsPtr), uintptr(lensPtr), uintptr(len(urls)))
	runtime.KeepAlive(ptrs)
	runtime.KeepAlive(lens)
	runtime.KeepAlive(bufs)
	return b.setStatus(status, "proxy pool builder add proxies")
}

// SetRotation sets the order in which the pool hands out the proxies of its
// list; the default is RotationRoundRobin. It does not apply to a provider set
// with SetProvider.
func (b *ProxyPoolBuilder) SetRotation(strategy RotationStrategy) *ProxyPoolBuilder {
	if !b.check() {
		return b
	}
	return b.setStatus(ffi_lk_proxy_pool_builder_set_rotation(b.ptr, int32(strategy)), "proxy pool builder set rotation")
}

// SetProxyBuffer has a background thread fetch up to capacity proxies from the
// provider ahead of time, so that Acquire does not wait for one. It suits
// providers that are slow to produce a proxy.
func (b *ProxyPoolBuilder) SetProxyBuffer(capacity uint) *ProxyPoolBuilder {
	if !b.check() {
		return b
	}
	return b.setStatus(ffi_lk_proxy_pool_builder_set_proxy_buffer(b.ptr, uintptr(capacity)), "proxy pool builder set proxy buffer")
}

// SetHealthCheck has the pool test each proxy in its list every intervalMs
// milliseconds by connecting through it to host:port, allowing timeoutMs
// milliseconds for each test. A proxy that fails a test counts a failure toward
// SetBadProxyConfig, and a cooling-down proxy that passes recovers early.
// Proxies from a provider and MASQUE proxies are not tested.
func (b *ProxyPoolBuilder) SetHealthCheck(host string, port uint16, intervalMs, timeoutMs uint64) *ProxyPoolBuilder {
	if !b.check() {
		return b
	}

	hostPtr, hostBuf := stringToCString(host)
	status := ffi_lk_proxy_pool_builder_set_health_check(b.ptr, hostPtr, uintptr(len(host)), port, intervalMs, timeoutMs)
	runtime.KeepAlive(hostBuf)
	return b.setStatus(status, "proxy pool builder set health check")
}

// SetProvider takes proxies from provider instead of from the list AddProxy
// builds.
func (b *ProxyPoolBuilder) SetProvider(provider ProxyProvider) *ProxyPoolBuilder {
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

	status := setProxyPoolProvider(b.ptr, ffiProvider)
	runtime.KeepAlive(ffiProvider)
	if status != ffiStatusOK {
		release()
	}
	return b.setStatus(status, "proxy pool builder set provider")
}

// SetBadProxyConfig sets when the pool stops using a proxy: after
// failureThreshold failures within windowMs milliseconds the proxy cools down
// for cooldownMs milliseconds, and after maxCooldowns cooldowns it is removed
// for good, unless maxCooldowns is math.MaxUint32. The defaults are 3 failures
// in 60 seconds, a 5-minute cooldown and 5 cooldowns. Failures come from
// MarkBad and the health check, and only proxies from a list keep a failure
// history.
func (b *ProxyPoolBuilder) SetBadProxyConfig(failureThreshold uint32, windowMs, cooldownMs uint64, maxCooldowns uint32) *ProxyPoolBuilder {
	if !b.check() {
		return b
	}
	return b.setStatus(ffi_lk_proxy_pool_builder_set_bad_proxy_config(b.ptr, failureThreshold, windowMs, cooldownMs, maxCooldowns), "proxy pool builder set bad proxy config")
}

// SetMaxProxies caps the leases the pool has out at once; the default is 100.
// Once the cap is reached, Acquire waits for a lease to be closed.
func (b *ProxyPoolBuilder) SetMaxProxies(n uint) *ProxyPoolBuilder {
	if !b.check() {
		return b
	}
	return b.setStatus(ffi_lk_proxy_pool_builder_set_max_proxies(b.ptr, uintptr(n)), "proxy pool builder set max proxies")
}

// Build creates the pool, or returns the first error a setter recorded. Either
// way it releases the builder, which cannot be used again.
func (b *ProxyPoolBuilder) Build() (*ProxyPool, error) {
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
	status := ffi_lk_proxy_pool_builder_build(b.ptr, uintptr(unsafe.Pointer(&cell[0])), uintptr(unsafe.Pointer(&cell[1])))
	outPool, outErr := cell[0], cell[1]

	if err := extractError(outErr); err != nil {
		return nil, err
	}
	if err := statusError(status, "proxy pool builder build"); err != nil {
		return nil, err
	}
	if outPool == 0 {
		return nil, nilHandleError("proxy pool builder build")
	}

	return newProxyPoolFromPtr(outPool), nil
}
