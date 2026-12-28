package ratelimit

import (
	"net/http"
	"net/http/httptest"
	"testing"
)

func TestIPRateLimitMiddlewareWithHandler(t *testing.T) {
	factory := func() Limiter {
		return NewLimiter(10, 1)
	}
	customCalled := false
	handler := IPRateLimitMiddlewareWithHandler(factory, func(w http.ResponseWriter, r *http.Request) {
		customCalled = true
		w.Header().Set("X-Custom-Limit", "true")
		w.WriteHeader(http.StatusForbidden)
	})(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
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
	if !customCalled {
		t.Fatal("expected custom onLimit handler to be called")
	}
	if tr2.Code != http.StatusForbidden {
		t.Fatalf("expected 403 from custom handler, got %d", tr2.Code)
	}
	if tr2.Header().Get("X-Custom-Limit") != "true" {
		t.Error("expected custom header from onLimit handler")
	}
}

func TestIPRateLimitMiddlewareWithCost(t *testing.T) {
	factory := func() Limiter {
		return NewLimiter(10, 5)
	}
	costExtractor := func(r *http.Request) float64 {
		if r.Header.Get("X-Cost") == "heavy" {
			return 5.0
		}
		return 1.0
	}
	handler := IPRateLimitMiddlewareWithCost(factory, costExtractor, nil)(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusOK)
	}))

	req1 := httptest.NewRequest("GET", "/", nil)
	req1.RemoteAddr = "192.0.2.1:1234"
	req1.Header.Set("X-Cost", "heavy")
	tr1 := httptest.NewRecorder()
	handler.ServeHTTP(tr1, req1)
	if tr1.Code != http.StatusOK {
		t.Fatalf("expected 200 OK for heavy request, got %d", tr1.Code)
	}

	req2 := httptest.NewRequest("GET", "/", nil)
	req2.RemoteAddr = "192.0.2.1:1234"
	tr2 := httptest.NewRecorder()
	handler.ServeHTTP(tr2, req2)
	if tr2.Code != http.StatusTooManyRequests {
		t.Fatalf("expected 429 after heavy request exhausted bucket, got %d", tr2.Code)
	}

	req3 := httptest.NewRequest("GET", "/", nil)
	req3.RemoteAddr = "192.0.2.2:1234"
	tr3 := httptest.NewRecorder()
	handler.ServeHTTP(tr3, req3)
	if tr3.Code != http.StatusOK {
		t.Fatalf("expected 200 OK for request from different IP, got %d", tr3.Code)
	}
}

func TestIPRateLimitMiddlewareWithCost_NilFactory(t *testing.T) {
	handler := IPRateLimitMiddlewareWithCost(nil, func(r *http.Request) float64 { return 2 }, nil)(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusOK)
	}))

	req := httptest.NewRequest("GET", "/", nil)
	req.RemoteAddr = "192.0.2.1:1234"
	tr := httptest.NewRecorder()
	handler.ServeHTTP(tr, req)
	if tr.Code != http.StatusOK {
		t.Fatalf("expected 200 OK with nil factory, got %d", tr.Code)
	}
}
