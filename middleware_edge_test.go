package ratelimit

import (
	"math"
	"net/http"
	"net/http/httptest"
	"strconv"
	"testing"
)

func TestSanitizeCost_EdgeCases(t *testing.T) {
	cases := []struct {
		input float64
		want  float64
	}{
		{math.NaN(), 1},
		{math.Inf(1), 1},
		{math.Inf(-1), 1},
		{-1, 0},
		{-0.0, 0},
		{0, 0},
		{2.5, 2.5},
	}

	for _, tc := range cases {
		if got := sanitizeCost(tc.input); got != tc.want {
			t.Errorf("sanitizeCost(%v) = %v, want %v", tc.input, got, tc.want)
		}
	}
}

func TestRateLimitMiddleware_WithCost_NegativeZeroCost(t *testing.T) {
	l := NewLimiter(10, 3)
	costExtractor := func(r *http.Request) float64 {
		return -0.0
	}

	handler := RateLimitMiddlewareWithCost(l, costExtractor, nil)(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusOK)
	}))

	req := httptest.NewRequest("GET", "/", nil)
	tr := httptest.NewRecorder()
	handler.ServeHTTP(tr, req)

	if tr.Code != http.StatusOK {
		t.Fatalf("expected 200 OK, got %d", tr.Code)
	}
	if got := tr.Header().Get("X-RateLimit-Remaining"); got != "3" {
		t.Errorf("negative-zero cost should not consume tokens, got %s", got)
	}
}

func TestRateLimitMiddleware_WithCost_InfiniteCost(t *testing.T) {
	l := NewLimiter(10, 2)
	costExtractor := func(r *http.Request) float64 {
		return math.Inf(1)
	}

	handler := RateLimitMiddlewareWithCost(l, costExtractor, nil)(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusOK)
	}))

	req := httptest.NewRequest("GET", "/", nil)
	tr := httptest.NewRecorder()
	handler.ServeHTTP(tr, req)

	if tr.Code != http.StatusOK {
		t.Fatalf("expected 200 OK, got %d", tr.Code)
	}
	if got := tr.Header().Get("X-RateLimit-Remaining"); got != "1" {
		t.Errorf("infinite cost should fall back to one token, got %s", got)
	}
}

func TestClampedAvailable_NegativeZero(t *testing.T) {
	// clampedAvailable is package-private; exercise it through a real limiter by
	// ensuring a just-emptied bucket reports zero rather than negative zero.
	l := NewLimiter(10, 1)
	l.Allow()

	req := httptest.NewRequest("GET", "/", nil)
	_ = req
	handler := RateLimitMiddleware(l)(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusOK)
	}))
	tr := httptest.NewRecorder()
	handler.ServeHTTP(tr, req)

	if got := tr.Header().Get("X-RateLimit-Remaining"); got != "0" {
		t.Errorf("expected remaining count 0, got %s", got)
	}
	// Keep strconv referenced for future header assertions.
	_ = strconv.Itoa
}

func TestRateLimitMiddleware_WithCost_NegativeCost(t *testing.T) {
	l := NewLimiter(10, 3)
	costExtractor := func(r *http.Request) float64 {
		return -5
	}

	handler := RateLimitMiddlewareWithCost(l, costExtractor, nil)(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusOK)
	}))

	req := httptest.NewRequest("GET", "/", nil)
	tr := httptest.NewRecorder()
	handler.ServeHTTP(tr, req)

	if tr.Code != http.StatusOK {
		t.Fatalf("expected 200 OK, got %d", tr.Code)
	}
	if got := tr.Header().Get("X-RateLimit-Remaining"); got != "3" {
		t.Errorf("negative cost should be treated as free, got %s", got)
	}
}

func TestKeyedRateLimitMiddlewareWithCost_NegativeCost(t *testing.T) {
	factory := func() Limiter {
		return NewLimiter(10, 5)
	}
	kl := NewKeyedLimiter(factory)
	extractor := func(r *http.Request) string {
		return r.Header.Get("X-API-Key")
	}
	costExtractor := func(r *http.Request) float64 {
		return -2
	}

	handler := KeyedRateLimitMiddlewareWithCost(kl, extractor, costExtractor, nil)(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusOK)
	}))

	req := httptest.NewRequest("GET", "/", nil)
	req.Header.Set("X-API-Key", "user-a")
	tr := httptest.NewRecorder()
	handler.ServeHTTP(tr, req)

	if tr.Code != http.StatusOK {
		t.Fatalf("expected 200 OK, got %d", tr.Code)
	}
	if got := tr.Header().Get("X-RateLimit-Remaining"); got != "5" {
		t.Errorf("negative keyed cost should be treated as free, got %s", got)
	}
}

func TestClientIP(t *testing.T) {
	req := httptest.NewRequest("GET", "/", nil)
	req.RemoteAddr = "192.0.2.1:1234"
	if got := ClientIP(req); got != "192.0.2.1" {
		t.Fatalf("expected 192.0.2.1, got %s", got)
	}

	req2 := httptest.NewRequest("GET", "/", nil)
	req2.RemoteAddr = "192.0.2.2"
	if got := ClientIP(req2); got != "192.0.2.2" {
		t.Fatalf("expected 192.0.2.2, got %s", got)
	}

	if got := ClientIP(nil); got != "" {
		t.Fatalf("expected empty string for nil request, got %s", got)
	}
}

func TestIPRateLimitMiddleware(t *testing.T) {
	factory := func() Limiter {
		return NewLimiter(10, 1)
	}
	handler := IPRateLimitMiddleware(factory)(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusOK)
	}))

	req1 := httptest.NewRequest("GET", "/", nil)
	req1.RemoteAddr = "192.0.2.1:1234"
	tr1 := httptest.NewRecorder()
	handler.ServeHTTP(tr1, req1)
	if tr1.Code != http.StatusOK {
		t.Fatalf("expected 200 OK for first request, got %d", tr1.Code)
	}

	req2 := httptest.NewRequest("GET", "/", nil)
	req2.RemoteAddr = "192.0.2.1:1234"
	tr2 := httptest.NewRecorder()
	handler.ServeHTTP(tr2, req2)
	if tr2.Code != http.StatusTooManyRequests {
		t.Fatalf("expected 429 for second request from same IP, got %d", tr2.Code)
	}

	req3 := httptest.NewRequest("GET", "/", nil)
	req3.RemoteAddr = "192.0.2.2:1234"
	tr3 := httptest.NewRecorder()
	handler.ServeHTTP(tr3, req3)
	if tr3.Code != http.StatusOK {
		t.Fatalf("expected 200 OK for request from different IP, got %d", tr3.Code)
	}
}
