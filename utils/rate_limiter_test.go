package utils

import (
	"context"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"golang.org/x/time/rate"
)

func TestRateLimitMiddleware(t *testing.T) {
	limiter := rate.NewLimiter(rate.Limit(1), 1)
	handler := RateLimitMiddleware(limiter)(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		w.WriteHeader(http.StatusOK)
	}))

	first := httptest.NewRecorder()
	handler.ServeHTTP(first, httptest.NewRequest(http.MethodGet, "/api/users", nil))
	if first.Code != http.StatusOK {
		t.Fatalf("first request status = %d, want 200", first.Code)
	}

	second := httptest.NewRecorder()
	handler.ServeHTTP(second, httptest.NewRequest(http.MethodGet, "/api/users", nil))
	if second.Code != http.StatusTooManyRequests {
		t.Fatalf("second request status = %d, want 429", second.Code)
	}
	if retryAfter := second.Header().Get("Retry-After"); retryAfter != "1" {
		t.Errorf("Retry-After = %q, want 1", retryAfter)
	}
	if !strings.Contains(second.Body.String(), "rate_limited") {
		t.Errorf("body = %q, want rate_limited error", second.Body.String())
	}
}

func TestRateLimitMiddlewareNilLimiter(t *testing.T) {
	called := false
	handler := RateLimitMiddleware(nil)(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		called = true
		w.WriteHeader(http.StatusNoContent)
	}))

	recorder := httptest.NewRecorder()
	handler.ServeHTTP(recorder, httptest.NewRequest(http.MethodGet, "/", nil))
	if !called || recorder.Code != http.StatusNoContent {
		t.Errorf("nil limiter must pass requests through, called=%v status=%d", called, recorder.Code)
	}
}

func TestRequestIDMiddleware(t *testing.T) {
	t.Run("generates id", func(t *testing.T) {
		var seen string
		handler := RequestIDMiddleware(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			seen = RequestIDFromContext(r.Context())
		}))
		recorder := httptest.NewRecorder()
		handler.ServeHTTP(recorder, httptest.NewRequest(http.MethodGet, "/", nil))

		if len(seen) != 16 {
			t.Errorf("request id = %q, want 16 characters", seen)
		}
		if recorder.Header().Get("X-Request-ID") != seen {
			t.Errorf("response header = %q, want %q", recorder.Header().Get("X-Request-ID"), seen)
		}
	})

	t.Run("reuses valid id", func(t *testing.T) {
		var seen string
		handler := RequestIDMiddleware(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			seen = RequestIDFromContext(r.Context())
		}))
		req := httptest.NewRequest(http.MethodGet, "/", nil)
		req.Header.Set("X-Request-ID", "0123456789abcdef")
		handler.ServeHTTP(httptest.NewRecorder(), req)

		if seen != "0123456789abcdef" {
			t.Errorf("request id = %q, want the incoming id", seen)
		}
	})
}

func TestRecoverer(t *testing.T) {
	logger := slog.New(slog.NewTextHandler(io.Discard, nil))
	handler := Recoverer(logger)(http.HandlerFunc(func(http.ResponseWriter, *http.Request) {
		panic("boom")
	}))

	recorder := httptest.NewRecorder()
	handler.ServeHTTP(recorder, httptest.NewRequest(http.MethodGet, "/panic", nil))

	if recorder.Code != http.StatusInternalServerError {
		t.Fatalf("status = %d, want 500", recorder.Code)
	}
	if !strings.Contains(recorder.Body.String(), "internal_error") {
		t.Errorf("body = %q, want internal_error JSON", recorder.Body.String())
	}
}

func TestAuditLoggerShutdownIsIdempotent(t *testing.T) {
	audit := NewAuditLogger(slog.New(slog.NewTextHandler(io.Discard, nil)), 1, 1)
	if err := audit.Shutdown(context.Background()); err != nil {
		t.Fatalf("first Shutdown() error = %v", err)
	}
	if err := audit.Shutdown(context.Background()); err != nil {
		t.Fatalf("second Shutdown() error = %v", err)
	}
}
