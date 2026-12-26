package auth

import (
	"net/http"
	"net/netip"
	"sync"
	"time"
)

// failureLimiter counts failed sign-ins per key in a fixed window. It lives in
// memory, which is enough for the single API process and resets on restart.
type failureLimiter struct {
	max    int
	window time.Duration
	now    func() time.Time

	mu      sync.Mutex
	entries map[string]*failures
	// pruneAt is how many entries there are when the old ones are next cleared
	// out. It grows with what's left, or a flood of made-up usernames would have
	// every call look through all of them.
	pruneAt int
}

const minPrune = 10_000

type failures struct {
	count int
	reset time.Time
}

func newFailureLimiter(maxFailures int, window time.Duration) *failureLimiter {
	return &failureLimiter{max: maxFailures, window: window, now: time.Now, entries: map[string]*failures{}, pruneAt: minPrune}
}

// blocked reports whether key has used up its failures, and how long until it
// may try again.
func (l *failureLimiter) blocked(key string) (bool, time.Duration) {
	l.mu.Lock()
	defer l.mu.Unlock()
	return l.check(key)
}

// attempt counts a failure before the outcome is known, unless key is blocked,
// so that many attempts at once can't get past the limit. Call clear or forgive
// if it succeeds.
func (l *failureLimiter) attempt(key string) (blocked bool, wait time.Duration) {
	l.mu.Lock()
	defer l.mu.Unlock()
	if blocked, wait = l.check(key); !blocked {
		l.add(key)
	}
	return blocked, wait
}

func (l *failureLimiter) check(key string) (bool, time.Duration) {
	e, ok := l.entries[key]
	if !ok {
		return false, 0
	}
	now := l.now()
	if !now.Before(e.reset) {
		delete(l.entries, key)
		return false, 0
	}
	return e.count >= l.max, e.reset.Sub(now)
}

func (l *failureLimiter) fail(key string) {
	l.mu.Lock()
	defer l.mu.Unlock()
	l.add(key)
}

func (l *failureLimiter) add(key string) {
	now := l.now()
	e, ok := l.entries[key]
	if !ok || !now.Before(e.reset) {
		if len(l.entries) >= l.pruneAt {
			l.prune(now)
			l.pruneAt = max(minPrune, 2*len(l.entries))
		}
		e = &failures{reset: now.Add(l.window)}
		l.entries[key] = e
	}
	e.count++
}

// forgive takes back one attempt.
func (l *failureLimiter) forgive(key string) {
	l.mu.Lock()
	defer l.mu.Unlock()
	if e, ok := l.entries[key]; ok {
		if e.count--; e.count <= 0 {
			delete(l.entries, key)
		}
	}
}

func (l *failureLimiter) clear(key string) {
	l.mu.Lock()
	defer l.mu.Unlock()
	delete(l.entries, key)
}

func (l *failureLimiter) prune(now time.Time) {
	for k, e := range l.entries {
		if !now.Before(e.reset) {
			delete(l.entries, k)
		}
	}
}

type limit struct {
	*failureLimiter
	key string
}

// attemptAll counts an attempt against every limit, or against none if one of
// them blocks it. Limits with keys the caller can't make up go first.
func attemptAll(limits ...limit) (blocked bool, wait time.Duration) {
	for i, l := range limits {
		if blocked, wait = l.attempt(l.key); blocked {
			for _, counted := range limits[:i] {
				counted.forgive(counted.key)
			}
			return blocked, wait
		}
	}
	return false, 0
}

// limitKey is what an address is limited by. One IPv6 customer has at least a
// whole /64 to pick addresses from.
func limitKey(ip string) string {
	addr, err := netip.ParseAddr(ip)
	if err != nil || addr.Unmap().Is4() {
		return ip
	}
	network, err := addr.WithZone("").Prefix(64)
	if err != nil {
		return ip
	}
	return network.String()
}

// RequestLimit limits how many requests one address can make to an endpoint
// that isn't an RPC.
type RequestLimit struct {
	seen   *failureLimiter
	header func() string
}

// NewRequestLimit allows maxRequests in each window. header names the one
// trusted for the client's address, and can be nil.
func NewRequestLimit(maxRequests int, window time.Duration, header func() string) *RequestLimit {
	if header == nil {
		header = func() string { return "" }
	}
	return &RequestLimit{seen: newFailureLimiter(maxRequests, window), header: header}
}

// Allow counts r, unless its address has used up the limit.
func (l *RequestLimit) Allow(r *http.Request) bool {
	return l.AllowKey(limitKey(clientIP(r.RemoteAddr, r.Header, l.header())))
}

// AllowKey is Allow for whoever key names instead of an address.
func (l *RequestLimit) AllowKey(key string) bool {
	blocked, _ := l.seen.attempt(key)
	return !blocked
}
