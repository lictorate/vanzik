package policy

import (
	"context"
	"errors"
	"fmt"
	"log"
	"sync"
	"sync/atomic"
	"time"
)

// PolicySource supplies per-tenant policy documents from a durable backend.
// Defined here (consumed by MultiTenantProvider) so pkg/policy does not depend
// on pkg/store — *store.SQLiteStore satisfies it structurally.
type PolicySource interface {
	// GetPolicyYAML returns the raw policy document for a tenant. ok=false when
	// the tenant has no stored policy (not an error).
	GetPolicyYAML(ctx context.Context, tenantID string) ([]byte, bool, error)
	// ListPolicyTenants returns every tenant id with a stored policy.
	ListPolicyTenants(ctx context.Context) ([]string, error)
}

// MultiTenantProvider serves the local tenant from a base PolicyProvider
// (typically a FilePolicyProvider reading --policy) and every OTHER tenant from
// a PolicySource (the durable store). Non-local policies are parsed, validated,
// and cached in memory, so Get is an in-memory map lookup after the boot-time
// eager load and never touches the store on the request hot path.
//
// It satisfies PolicyProvider, so Engine/Server consume it unchanged.
type MultiTenantProvider struct {
	base   PolicyProvider
	source PolicySource

	mu     sync.RWMutex
	cache  map[string]*Policy // non-local tenant -> parsed policy
	closed atomic.Bool

	// unknown is the negative cache: tenant ids the store reported as absent
	// since the last Refresh, so a repeated lookup of an unregistered tenant
	// does not read the store again. Guarded by mu, bounded by
	// maxUnknownTenants, and emptied by every Refresh. gen counts Refreshes so
	// a store read that raced a Refresh is neither cached nor served.
	// Only used while auto-refresh runs (negative): without a periodic Refresh
	// a cached miss would hide a tenant added later until restart.
	unknown  map[string]struct{}
	gen      uint64
	negative atomic.Bool

	// Auto-refresh state. refreshStop is created by StartAutoRefresh and
	// closed by it or by Close, whichever runs first; both are guarded so a
	// double stop cannot close it twice.
	refreshOnce sync.Once
	refreshStop chan struct{}
	stopOnce    sync.Once
	// lastRefresh is the wall-clock time of the last COMPLETED Refresh, in
	// unix nanoseconds. Written only by the refresh path, read lock-free.
	lastRefresh atomic.Int64
}

// NewMultiTenantProvider wraps base (local tenant) and source (other tenants),
// eager-loading every stored tenant policy so the hot path is cache-only.
func NewMultiTenantProvider(base PolicyProvider, source PolicySource) (*MultiTenantProvider, error) {
	if base == nil || source == nil {
		return nil, fmt.Errorf("policy: NewMultiTenantProvider requires non-nil base and source")
	}
	p := &MultiTenantProvider{base: base, source: source, cache: map[string]*Policy{}, unknown: map[string]struct{}{}}
	if err := p.Refresh(context.Background()); err != nil {
		return nil, err
	}
	return p, nil
}

// Refresh reloads every non-local tenant policy from the source into the cache.
// Called once at construction and may be re-invoked (e.g. by an admin endpoint
// or a periodic ticker) to pick up tenant policy changes.
//
// Fault isolation: a load or parse error for ONE tenant does not abort the
// refresh, so one tenant's bad edit cannot freeze policy propagation for
// every tenant. A failing tenant keeps its last-good cached policy (never a
// torn or empty entry) and every other tenant still updates. The accumulated
// errors are returned, so the construction-time call in
// NewMultiTenantProvider fails startup loudly on a bad policy while a
// periodic refresh degrades per-tenant.
func (p *MultiTenantProvider) Refresh(ctx context.Context) error {
	tenants, err := p.source.ListPolicyTenants(ctx)
	if err != nil {
		return fmt.Errorf("policy: list tenants: %w", err)
	}

	fresh := make(map[string]*Policy, len(tenants))
	var errs []error
	for _, t := range tenants {
		if t == LocalTenantID || t == "" {
			continue // local is the base provider's responsibility
		}
		raw, ok, err := p.source.GetPolicyYAML(ctx, t)
		if err != nil {
			errs = append(errs, fmt.Errorf("policy: load tenant %q: %w", t, err))
			p.keepLastGood(fresh, t)
			continue
		}
		if !ok {
			continue
		}
		pol, err := parsePolicyBytes(raw)
		if err != nil {
			errs = append(errs, fmt.Errorf("policy: tenant %q: %w", t, err))
			p.keepLastGood(fresh, t)
			continue
		}
		fresh[t] = pol
	}

	p.mu.Lock()
	p.cache = fresh
	clear(p.unknown)
	p.gen++
	p.mu.Unlock()
	p.lastRefresh.Store(time.Now().UnixNano())
	return errors.Join(errs...)
}

// keepLastGood copies a failing tenant's cached policy, if it has one, into
// fresh so the tenant does not vanish from the swapped-in map. It takes the
// lock because Get adds entries to the current map while a Refresh runs.
func (p *MultiTenantProvider) keepLastGood(fresh map[string]*Policy, tenantID string) {
	p.mu.RLock()
	defer p.mu.RUnlock()
	if old, had := p.cache[tenantID]; had {
		fresh[tenantID] = old
	}
}

// LastRefresh reports when the last Refresh completed, or the zero time if
// none has. Lock-free (single atomic load), so it is safe to consult from any
// goroutine including a request path.
func (p *MultiTenantProvider) LastRefresh() time.Time {
	ns := p.lastRefresh.Load()
	if ns == 0 {
		return time.Time{}
	}
	return time.Unix(0, ns)
}

// minRefreshTimeout floors the per-tick refresh deadline so a very small
// interval cannot deadline a refresh before the store can answer.
const minRefreshTimeout = 5 * time.Second

// StartAutoRefresh runs Refresh on a ticker until the returned stop function
// (or Close) is called. It returns a no-op stop when interval <= 0, and is
// idempotent: a second call is ignored and returns a stop for the first.
//
// Without it, a tenant policy updated in the store (`vanzik tenant put`)
// never reaches a running server: Get serves the cached entry and Watch is a
// no-op for non-local tenants. The lazy-load miss path in Get is still the
// only way a tenant added since the last Refresh gets served, so treating a
// miss as an immediate ErrTenantNotFound would break tenant onboarding.
//
// HOT-PATH NOTE. Get is on the /v1/check hot path and reads p.cache under
// RLock. This adds a periodic writer to that same lock, so the contention is
// bounded deliberately: the replacement map is built entirely OUTSIDE the
// lock (see Refresh), and the write lock is held for one pointer assignment
// (plus clearing the negative cache), once per interval. No store I/O or
// parsing happens under the lock.
func (p *MultiTenantProvider) StartAutoRefresh(interval time.Duration) func() {
	if interval <= 0 {
		return func() {}
	}
	started := false
	p.refreshOnce.Do(func() {
		started = true
		p.negative.Store(true)
		p.refreshStop = make(chan struct{})
		timeout := interval
		if timeout < minRefreshTimeout {
			timeout = minRefreshTimeout
		}
		stop := p.refreshStop
		go func() {
			ticker := time.NewTicker(interval)
			defer ticker.Stop()
			for {
				select {
				case <-stop:
					return
				case <-ticker.C:
					// A refresh that outruns the interval simply drops ticks
					// (time.Ticker semantics), so passes never overlap.
					ctx, cancel := context.WithTimeout(context.Background(), timeout)
					err := p.Refresh(ctx)
					cancel()
					if err != nil {
						// Per-tenant failures do not abort the swap: healthy
						// tenants updated and failing ones kept last-good.
						// Log rather than retry-storm.
						log.Printf("WARNING: tenant policy refresh completed with errors: %v", err)
					}
				}
			}
		}()
	})
	if !started {
		log.Printf("WARNING: StartAutoRefresh called more than once; ignoring the later call")
	}
	return p.stopAutoRefresh
}

// stopAutoRefresh halts the ticker goroutine. Safe to call multiple times and
// safe when StartAutoRefresh was never called.
func (p *MultiTenantProvider) stopAutoRefresh() {
	p.stopOnce.Do(func() {
		if p.refreshStop != nil {
			close(p.refreshStop)
		}
	})
}

// maxUnknownTenants bounds the negative cache. When it is full it is emptied
// rather than grown, so a flood of random tenant ids costs at most one store
// read per id and never unbounded memory.
const maxUnknownTenants = 10000

// maxLookupReads bounds the store reads of one Get. The second read happens
// only when a Refresh completed during the first and left the tenant out.
const maxLookupReads = 2

// Get returns the policy for tenantID. Local goes to the base provider; other
// tenants are served from the in-memory cache. A cache miss (a tenant added
// after the last Refresh) lazily loads it — the only path that touches the
// store, and never for an already-known tenant. With auto-refresh running, an
// id the store does not have is remembered until the next Refresh, so an
// unknown tenant costs at most one store read per refresh interval.
//
// A Refresh that completes during that load takes precedence over it: its
// policy is returned if it has one, and otherwise the store is read once more,
// since the tenant was either removed or created after the Refresh listed it.
// If another Refresh leaves it out again, Get reports it as not found.
func (p *MultiTenantProvider) Get(tenantID string) (*Policy, error) {
	if tenantID == "" || tenantID == LocalTenantID {
		return p.base.Get(tenantID)
	}
	for range maxLookupReads {
		p.mu.RLock()
		pol, ok := p.cache[tenantID]
		_, absent := p.unknown[tenantID]
		gen := p.gen
		p.mu.RUnlock()
		if ok {
			return pol, nil
		}
		if absent {
			return nil, ErrTenantNotFound
		}
		pol, err := p.load(tenantID)
		if pol, done, err := p.settle(tenantID, gen, pol, err); done {
			return pol, err
		}
	}
	return nil, ErrTenantNotFound
}

// load reads and parses one tenant's policy from the store. It returns
// ErrTenantNotFound when the store has none.
func (p *MultiTenantProvider) load(tenantID string) (*Policy, error) {
	raw, found, err := p.source.GetPolicyYAML(context.Background(), tenantID)
	if err != nil {
		return nil, err
	}
	if !found {
		return nil, ErrTenantNotFound
	}
	return parsePolicyBytes(raw)
}

// settle turns the result of a load that started at generation gen into Get's
// answer, caching it if no Refresh completed since. done is false when one did
// and left the tenant out, so the loaded policy may be a removed tenant's.
func (p *MultiTenantProvider) settle(tenantID string, gen uint64, loaded *Policy, loadErr error) (pol *Policy, done bool, err error) {
	p.mu.Lock()
	defer p.mu.Unlock()
	if current, ok := p.cache[tenantID]; ok {
		return current, true, nil
	}
	if loadErr == nil {
		if p.gen != gen {
			return nil, false, nil
		}
		p.cache[tenantID] = loaded
		return loaded, true, nil
	}
	if loadErr == ErrTenantNotFound && p.gen == gen && p.negative.Load() {
		if len(p.unknown) >= maxUnknownTenants {
			clear(p.unknown)
		}
		p.unknown[tenantID] = struct{}{}
	}
	return nil, true, loadErr
}

// Watch delegates local-tenant watching to the base provider (so file
// hot-reload still works). Non-local tenants have no push channel — their
// changes are picked up by the StartAutoRefresh ticker rebuilding the cache
// (the engine re-Gets the tenant policy on every Check) — so a no-op stop is
// returned to satisfy the interface. NOTE: without StartAutoRefresh wired,
// non-local policy updates never reach a running process at all; see that
// method's doc comment.
func (p *MultiTenantProvider) Watch(tenantID string, cb func(*Policy)) (func(), error) {
	if tenantID == "" || tenantID == LocalTenantID {
		return p.base.Watch(tenantID, cb)
	}
	if cb == nil {
		return nil, fmt.Errorf("policy: Watch callback must not be nil")
	}
	return func() {}, nil
}

// Validate parses+validates raw YAML without committing it.
func (p *MultiTenantProvider) Validate(policyBytes []byte) error {
	return validatePolicyBytes(policyBytes)
}

// Close stops the auto-refresh ticker (if running) and closes the base
// provider. The PolicySource (store) lifecycle is owned by whoever opened it.
// Idempotent.
func (p *MultiTenantProvider) Close() error {
	if p.closed.CompareAndSwap(false, true) {
		p.stopAutoRefresh()
		return p.base.Close()
	}
	return nil
}
