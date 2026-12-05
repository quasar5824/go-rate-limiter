package ratelimit

import (
	"net/http"
	"net/http/httptest"
	"reflect"
	"testing"
)

func TestRateLimitMiddleware_NilLimiter(t *testing.T) {
	handler := RateLimitMiddleware(nil)(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusOK)
	}))

	req := httptest.NewRequest(http.MethodGet, "/", nil)
	rr := httptest.NewRecorder()
	handler.ServeHTTP(rr, req)

	if rr.Code != http.StatusOK {
		t.Fatalf("expected 200 OK, got %d", rr.Code)
	}
}

func TestRateLimitMiddlewareWithCost_NilLimiter(t *testing.T) {
	handler := RateLimitMiddlewareWithCost(nil, func(r *http.Request) float64 {
		return 5
	}, nil)(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusOK)
	}))

	req := httptest.NewRequest(http.MethodGet, "/", nil)
	rr := httptest.NewRecorder()
	handler.ServeHTTP(rr, req)

	if rr.Code != http.StatusOK {
		t.Fatalf("expected 200 OK, got %d", rr.Code)
	}
}

func TestKeyedRateLimitMiddleware_NilLimiter(t *testing.T) {
	handler := KeyedRateLimitMiddleware(nil, func(r *http.Request) string {
		return "user"
	})(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusOK)
	}))

	req := httptest.NewRequest(http.MethodGet, "/", nil)
	rr := httptest.NewRecorder()
	handler.ServeHTTP(rr, req)

	if rr.Code != http.StatusOK {
		t.Fatalf("expected 200 OK, got %d", rr.Code)
	}
}

func TestClampedAvailable_NilLimiter(t *testing.T) {
	if got := clampedAvailable(nil); got != 0 {
		t.Fatalf("expected 0, got %v", got)
	}
}

func TestMiddlewareHelpers_TypedNilLimiter(t *testing.T) {
	limiterType := reflect.TypeOf(NewLimiter(1, 1))
	typedNil := reflect.Zero(limiterType).Interface()
	l, ok := typedNil.(Limiter)
	if !ok {
		t.Fatalf("expected typed nil to implement Limiter")
	}
	if !isNilLimiter(l) {
		t.Fatalf("expected typed nil limiter to be reported as nil")
	}
	if got := clampedAvailable(l); got != 0 {
		t.Fatalf("expected 0 available tokens, got %v", got)
	}
}

func TestMiddlewareHelpers_TypedNilResponseWriter(t *testing.T) {
	var w *httptest.ResponseRecorder
	var rw http.ResponseWriter = w
	if !isNilResponseWriter(rw) {
		t.Fatalf("expected typed nil response writer to be reported as nil")
	}
}

func TestReportRateLimitLimit_TypedNilResponseWriter(t *testing.T) {
	l := NewLimiter(1, 1)
	var w *httptest.ResponseRecorder
	var rw http.ResponseWriter = w
	reportRateLimitLimit(rw, l)
}
