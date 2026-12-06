package ratelimit

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"
)

func TestRuleFor(t *testing.T) {
	cases := []struct {
		method, path string
		want         *Rule
	}{
		{"GET", "/health", nil},
		{"GET", "/actuator/health", nil},
		{"GET", "/ws", nil},
		{"OPTIONS", "/likes", nil},
		{"POST", "/internal/notify/user_1", nil},
		{"GET", "/get-movie-details", &Read},
		{"HEAD", "/get-movie-details", &Read},
		{"GET", "/search-movies-matching-results/matrix", &Read},
		{"POST", "/search-movies", &Expensive},
		{"POST", "/search-series", &Expensive},
		{"POST", "/check-for-new-episodes", &Expensive},
		{"POST", "/add-movies-by-actor/nm0000206", &Expensive},
		// Not the order endpoint, just similar names.
		{"POST", "/search-movies-matching-results/x", &Write},
		{"POST", "/add-movies-by-actor", &Write},
		{"POST", "/post-movie-comment", &Write},
		{"PUT", "/watch-progress", &Write},
		{"DELETE", "/likes/abc", &Write},
		{"PATCH", "/playlists/1", &Write},
	}
	for _, c := range cases {
		if got := RuleFor(c.method, c.path); got != c.want {
			t.Errorf("RuleFor(%s %s) = %v, want %v", c.method, c.path, got, c.want)
		}
	}
}

func TestClientIP(t *testing.T) {
	r := httptest.NewRequest("GET", "/", nil)
	r.RemoteAddr = "172.18.0.9:5555"
	if got := ClientIP(r); got != "172.18.0.9" {
		t.Fatalf("peer: got %q", got)
	}
	// Render: the hosting proxy appends the real client last; anything earlier can be forged.
	r.Header.Set("X-Forwarded-For", "6.6.6.6, 5.5.5.5")
	if got := ClientIP(r); got != "5.5.5.5" {
		t.Fatalf("xff: got %q", got)
	}
	// Through the Cloudflare tunnel CF-Connecting-IP wins.
	r.Header.Set("CF-Connecting-IP", "1.2.3.4")
	if got := ClientIP(r); got != "1.2.3.4" {
		t.Fatalf("cf: got %q", got)
	}
}

func fixedLimiter(at *time.Time) *Limiter {
	l := New()
	l.now = func() time.Time { return *at }
	return l
}

func TestAllowBurstThenWaitThenRefill(t *testing.T) {
	now := time.Unix(1_000_000, 0)
	l := fixedLimiter(&now)
	for i := 0; i < Expensive.Limit; i++ {
		if ok, _ := l.Allow(&Expensive, "1.1.1.1"); !ok {
			t.Fatalf("request %d refused inside the burst", i+1)
		}
	}
	ok, wait := l.Allow(&Expensive, "1.1.1.1")
	if ok {
		t.Fatal("over the limit but allowed")
	}
	// 10 per minute refills one token every 6 s.
	if wait <= 0 || wait > 6*time.Second {
		t.Fatalf("wait = %v, want (0, 6s]", wait)
	}
	// A refused request must not eat a token: after the wait, exactly one goes through.
	now = now.Add(wait)
	if ok, _ := l.Allow(&Expensive, "1.1.1.1"); !ok {
		t.Fatal("still refused after the wait")
	}
	if ok, _ := l.Allow(&Expensive, "1.1.1.1"); ok {
		t.Fatal("two tokens after one refill")
	}
}

func TestBucketsArePerIPAndPerRule(t *testing.T) {
	now := time.Unix(1_000_000, 0)
	l := fixedLimiter(&now)
	for i := 0; i < Expensive.Limit; i++ {
		l.Allow(&Expensive, "1.1.1.1")
	}
	if ok, _ := l.Allow(&Expensive, "2.2.2.2"); !ok {
		t.Fatal("another IP was limited")
	}
	if ok, _ := l.Allow(&Write, "1.1.1.1"); !ok {
		t.Fatal("writes share the expensive budget")
	}
	if ok, _ := l.Allow(&Read, "1.1.1.1"); !ok {
		t.Fatal("reads share the expensive budget")
	}
}

func TestSweepForgetsIdleClients(t *testing.T) {
	now := time.Unix(1_000_000, 0)
	l := fixedLimiter(&now)
	l.Allow(&Read, "1.1.1.1")
	now = now.Add(8 * time.Minute)
	l.Allow(&Read, "2.2.2.2")
	now = now.Add(3 * time.Minute)
	if removed := l.Sweep(10 * time.Minute); removed != 1 || l.Size() != 1 {
		t.Fatalf("removed %d, left %d; want 1, 1", removed, l.Size())
	}
}

func okHandler() http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { w.WriteHeader(http.StatusNoContent) })
}

func call(h http.Handler, method, path, ip, key string) *httptest.ResponseRecorder {
	r := httptest.NewRequest(method, path, nil)
	r.Header.Set("CF-Connecting-IP", ip)
	if key != "" {
		r.Header.Set("X-Internal-Api-Key", key)
	}
	w := httptest.NewRecorder()
	h.ServeHTTP(w, r)
	return w
}

func TestMiddlewareAnswers429LikeTheWebsite(t *testing.T) {
	h := Middleware(New(), "s3cret")(okHandler())
	for i := 0; i < Expensive.Limit; i++ {
		if w := call(h, "POST", "/search-movies", "9.9.9.9", ""); w.Code != http.StatusNoContent {
			t.Fatalf("request %d: %d", i+1, w.Code)
		}
	}
	w := call(h, "POST", "/search-movies", "9.9.9.9", "")
	if w.Code != http.StatusTooManyRequests {
		t.Fatalf("got %d, want 429", w.Code)
	}
	if w.Header().Get("X-Rate-Limited") != "1" || w.Header().Get("Retry-After") == "" {
		t.Fatalf("headers: %v", w.Header())
	}
	var body struct {
		Error      string `json:"error"`
		RetryAfter int    `json:"retryAfter"`
	}
	if err := json.Unmarshal(w.Body.Bytes(), &body); err != nil || body.Error != "rate_limited" || body.RetryAfter < 1 {
		t.Fatalf("body %q (%v)", w.Body.String(), err)
	}
}

func TestMiddlewareLetsTheWebsiteAndHealthThrough(t *testing.T) {
	h := Middleware(New(), "s3cret")(okHandler())
	for i := 0; i < Expensive.Limit*3; i++ {
		if w := call(h, "POST", "/search-movies", "9.9.9.9", "s3cret"); w.Code != http.StatusNoContent {
			t.Fatalf("site call %d limited: %d", i+1, w.Code)
		}
		if w := call(h, "GET", "/health", "9.9.9.9", ""); w.Code != http.StatusNoContent {
			t.Fatalf("health limited: %d", w.Code)
		}
	}
	// A wrong key counts like no key.
	for i := 0; i < Expensive.Limit; i++ {
		call(h, "POST", "/search-movies", "8.8.8.8", "wrong")
	}
	if w := call(h, "POST", "/search-movies", "8.8.8.8", "wrong"); w.Code != http.StatusTooManyRequests {
		t.Fatalf("wrong key was let through: %d", w.Code)
	}
}

func TestEmptySecretNeverExempts(t *testing.T) {
	h := Middleware(New(), "")(okHandler())
	for i := 0; i < Expensive.Limit; i++ {
		call(h, "POST", "/search-series", "7.7.7.7", "")
	}
	if w := call(h, "POST", "/search-series", "7.7.7.7", ""); w.Code != http.StatusTooManyRequests {
		t.Fatalf("got %d, want 429", w.Code)
	}
}
