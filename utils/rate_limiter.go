package utils

import (
	"io"
	"net/http"

	"golang.org/x/time/rate"

	"go-microservice/metrics"
)

const tooManyRequestsBody = `{"error":{"code":"rate_limited","message":"too many requests"}}` + "\n"

func RateLimitMiddleware(limiter *rate.Limiter) func(http.Handler) http.Handler {
	return func(next http.Handler) http.Handler {
		return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			if limiter == nil || limiter.Allow() {
				next.ServeHTTP(w, r)
				return
			}

			metrics.RateLimitedRequests.Inc()
			w.Header().Set("Content-Type", "application/json; charset=utf-8")
			w.Header().Set("Retry-After", "1")
			w.WriteHeader(http.StatusTooManyRequests)
			_, _ = io.WriteString(w, tooManyRequestsBody)
		})
	}
}
