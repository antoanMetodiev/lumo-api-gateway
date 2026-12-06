// Package ratelimit caps how often one client IP may call this gateway.
//
// The website's own calls are already limited in its Cloudflare Worker
// (my-app lib/rate-limit.ts) and carry the internal secret, so they pass
// through untouched. What this guards is everything that reaches the gateway
// directly at origin.auroraflix.cloud: the mobile app and anyone who found the
// URL. The gateway runs as one process, so the counters live in memory (token
// buckets from golang.org/x/time/rate); no Redis.
//
// A limited request gets the same answer as the website's limiter: 429,
// {"error":"rate_limited","retryAfter":N}, Retry-After and X-Rate-Limited: 1,
// which the mobile app turns into the same notice with a countdown.
package ratelimit

import (
	"crypto/subtle"
	"encoding/json"
	"math"
	"net"
	"net/http"
	"strconv"
	"strings"
	"sync"
	"time"

	"golang.org/x/time/rate"
)

// Rule is "Limit requests per Period", as a token bucket of Limit tokens
// refilled evenly over Period (so a client may burst up to Limit at once).
type Rule struct {
	Name   string
	Limit  int
	Period time.Duration
}

var (
	// Expensive starts real work elsewhere: generators, TMDB, the subtitle hunt.
	Expensive = Rule{Name: "expensive", Limit: 10, Period: time.Minute}
	// Write is every other change: comments, likes, playlists, friends, progress.
	Write = Rule{Name: "write", Limit: 60, Period: time.Minute}
	// Read is generous; it only stops scraping and runaway loops.
	Read = Rule{Name: "read", Limit: 150, Period: 10 * time.Second}
)

var expensivePosts = []string{"/search-movies", "/search-series", "/check-for-new-episodes", "/add-movies-by-actor/"}

// RuleFor picks the limit for a request, or nil when none applies.
func RuleFor(method, path string) *Rule {
	switch {
	case method == http.MethodOptions:
		return nil
	case path == "/health" || path == "/actuator/health" || path == "/ws":
		return nil
	case strings.HasPrefix(path, "/internal/"):
		return nil
	case method == http.MethodGet || method == http.MethodHead:
		return &Read
	}
	if method == http.MethodPost {
		for _, p := range expensivePosts {
			if path == p || (strings.HasSuffix(p, "/") && strings.HasPrefix(path, p)) {
				return &Expensive
			}
		}
	}
	return &Write
}

// ClientIP is the visitor's address: Cloudflare's CF-Connecting-IP when the
// request came through the tunnel, else the last X-Forwarded-For hop (the one
// the hosting proxy added, e.g. Render), else the TCP peer.
func ClientIP(r *http.Request) string {
	if ip := strings.TrimSpace(r.Header.Get("CF-Connecting-IP")); ip != "" {
		return ip
	}
	if xff := r.Header.Get("X-Forwarded-For"); xff != "" {
		parts := strings.Split(xff, ",")
		if ip := strings.TrimSpace(parts[len(parts)-1]); ip != "" {
			return ip
		}
	}
	host, _, err := net.SplitHostPort(r.RemoteAddr)
	if err != nil {
		return r.RemoteAddr
	}
	return host
}

type bucket struct {
	limiter  *rate.Limiter
	lastSeen time.Time
}

// Limiter holds one token bucket per (rule, IP).
type Limiter struct {
	mu      sync.Mutex
	buckets map[string]*bucket
	now     func() time.Time
}

// New returns an empty limiter. Call Sweep now and then to forget idle clients.
func New() *Limiter {
	return &Limiter{buckets: map[string]*bucket{}, now: time.Now}
}

// Allow takes one token for this client under this rule. When there is none
// it returns false and how long until there will be.
func (l *Limiter) Allow(rule *Rule, ip string) (bool, time.Duration) {
	key := rule.Name + "|" + ip
	now := l.now()
	l.mu.Lock()
	b, ok := l.buckets[key]
	if !ok {
		every := rule.Period / time.Duration(rule.Limit)
		b = &bucket{limiter: rate.NewLimiter(rate.Every(every), rule.Limit)}
		l.buckets[key] = b
	}
	b.lastSeen = now
	l.mu.Unlock()

	res := b.limiter.ReserveN(now, 1)
	if !res.OK() {
		return false, rule.Period
	}
	if delay := res.DelayFrom(now); delay > 0 {
		res.CancelAt(now)
		return false, delay
	}
	return true, 0
}

// Sweep forgets clients idle for longer than idle (their buckets are full again anyway).
func (l *Limiter) Sweep(idle time.Duration) int {
	cutoff := l.now().Add(-idle)
	l.mu.Lock()
	defer l.mu.Unlock()
	removed := 0
	for key, b := range l.buckets {
		if b.lastSeen.Before(cutoff) {
			delete(l.buckets, key)
			removed++
		}
	}
	return removed
}

// Size is how many buckets are held (for tests and logs).
func (l *Limiter) Size() int {
	l.mu.Lock()
	defer l.mu.Unlock()
	return len(l.buckets)
}

// WriteLimited answers a limited request the way the website's limiter does.
func WriteLimited(w http.ResponseWriter, wait time.Duration) {
	seconds := int(math.Ceil(wait.Seconds()))
	if seconds < 1 {
		seconds = 1
	}
	h := w.Header()
	h.Set("Content-Type", "application/json")
	h.Set("Retry-After", strconv.Itoa(seconds))
	h.Set("X-Rate-Limited", "1")
	h.Set("Cache-Control", "no-store")
	w.WriteHeader(http.StatusTooManyRequests)
	_ = json.NewEncoder(w).Encode(map[string]any{"error": "rate_limited", "retryAfter": seconds})
}

// Middleware limits every request except the ones RuleFor skips and calls
// that carry the internal secret (the website's Worker and our services).
// An empty secret never matches, so a misconfigured env limits everyone
// rather than no one.
func Middleware(l *Limiter, internalSecret string) func(http.Handler) http.Handler {
	secret := []byte(internalSecret)
	return func(next http.Handler) http.Handler {
		return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			rule := RuleFor(r.Method, r.URL.Path)
			if rule == nil {
				next.ServeHTTP(w, r)
				return
			}
			if provided := r.Header.Get("X-Internal-Api-Key"); len(secret) > 0 && provided != "" &&
				subtle.ConstantTimeCompare([]byte(provided), secret) == 1 {
				next.ServeHTTP(w, r)
				return
			}
			if ok, wait := l.Allow(rule, ClientIP(r)); !ok {
				WriteLimited(w, wait)
				return
			}
			next.ServeHTTP(w, r)
		})
	}
}
