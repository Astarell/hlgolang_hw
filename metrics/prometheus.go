package metrics

import (
	"net/http"
	"runtime"
	"strconv"
	"time"

	"github.com/gorilla/mux"
	"github.com/prometheus/client_golang/prometheus"
	"github.com/prometheus/client_golang/prometheus/promhttp"
)

var (
	HTTPRequestsTotal = prometheus.NewCounterVec(prometheus.CounterOpts{
		Name: "http_requests_total",
		Help: "Total number of HTTP requests.",
	}, []string{"method", "endpoint", "status"})

	HTTPRequestDuration = prometheus.NewHistogramVec(prometheus.HistogramOpts{
		Name:    "http_request_duration_seconds",
		Help:    "HTTP request latency in seconds.",
		Buckets: []float64{0.0001, 0.00025, 0.0005, 0.001, 0.0025, 0.005, 0.01, 0.025, 0.05, 0.1, 0.25, 0.5, 1, 2.5, 5, 10},
	}, []string{"method", "endpoint"})

	HTTPErrorsTotal = prometheus.NewCounterVec(prometheus.CounterOpts{
		Name: "http_errors_total",
		Help: "Total number of HTTP error responses.",
	}, []string{"method", "endpoint", "status"})

	HTTPRequestsInFlight = prometheus.NewGauge(prometheus.GaugeOpts{
		Name: "http_requests_in_flight",
		Help: "Current number of HTTP requests being processed.",
	})

	RateLimitedRequests = prometheus.NewCounter(prometheus.CounterOpts{
		Name: "rate_limited_requests_total",
		Help: "Total number of requests rejected by the rate limiter.",
	})

	PanicsRecovered = prometheus.NewCounter(prometheus.CounterOpts{
		Name: "panics_recovered_total",
		Help: "Total number of recovered panics.",
	})

	AuditEventsTotal = prometheus.NewCounter(prometheus.CounterOpts{
		Name: "audit_events_total",
		Help: "Total number of audit events processed.",
	})

	AuditEventsDropped = prometheus.NewCounter(prometheus.CounterOpts{
		Name: "audit_events_dropped_total",
		Help: "Total number of audit events dropped due to a full queue.",
	})

	NotificationsSent = prometheus.NewCounter(prometheus.CounterOpts{
		Name: "notifications_sent_total",
		Help: "Total number of notifications processed.",
	})

	NotificationsDropped = prometheus.NewCounter(prometheus.CounterOpts{
		Name: "notifications_dropped_total",
		Help: "Total number of notifications dropped due to a full queue.",
	})

	UsersGauge = prometheus.NewGauge(prometheus.GaugeOpts{
		Name: "users_total",
		Help: "Current number of users stored in memory.",
	})

	RateLimitRPS = prometheus.NewGauge(prometheus.GaugeOpts{
		Name: "rate_limiter_rps",
		Help: "Configured rate limiter requests per second.",
	})

	RateLimitBurst = prometheus.NewGauge(prometheus.GaugeOpts{
		Name: "rate_limiter_burst",
		Help: "Configured rate limiter burst size.",
	})

	BuildInfo = prometheus.NewGaugeVec(prometheus.GaugeOpts{
		Name: "app_build_info",
		Help: "Application build information.",
	}, []string{"version", "go_version"})

	collectors = []prometheus.Collector{
		HTTPRequestsTotal,
		HTTPRequestDuration,
		HTTPErrorsTotal,
		HTTPRequestsInFlight,
		RateLimitedRequests,
		PanicsRecovered,
		AuditEventsTotal,
		AuditEventsDropped,
		NotificationsSent,
		NotificationsDropped,
		UsersGauge,
		RateLimitRPS,
		RateLimitBurst,
		BuildInfo,
	}
)

func init() {
	prometheus.MustRegister(collectors...)
}

func SetRateLimit(rps float64, burst int) {
	RateLimitRPS.Set(rps)
	RateLimitBurst.Set(float64(burst))
}

func SetBuildInfo(version string) {
	BuildInfo.WithLabelValues(version, runtime.Version()).Set(1)
}

func Handler() http.Handler {
	return promhttp.Handler()
}

func Middleware(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		start := time.Now()

		endpoint := "unmatched"
		if route := mux.CurrentRoute(r); route != nil {
			if template, err := route.GetPathTemplate(); err == nil && template != "" {
				endpoint = template
			}
		}

		HTTPRequestsInFlight.Inc()
		recorder := &statusRecorder{ResponseWriter: w}

		next.ServeHTTP(recorder, r)

		HTTPRequestsInFlight.Dec()

		status := recorder.status
		if status == 0 {
			status = http.StatusOK
		}
		statusLabel := strconv.Itoa(status)

		HTTPRequestsTotal.WithLabelValues(r.Method, endpoint, statusLabel).Inc()
		HTTPRequestDuration.WithLabelValues(r.Method, endpoint).Observe(time.Since(start).Seconds())
		if status >= http.StatusBadRequest {
			HTTPErrorsTotal.WithLabelValues(r.Method, endpoint, statusLabel).Inc()
		}
	})
}

type statusRecorder struct {
	http.ResponseWriter
	status int
	bytes  int
}

func (r *statusRecorder) WriteHeader(status int) {
	if r.status == 0 {
		r.status = status
	}
	r.ResponseWriter.WriteHeader(status)
}

func (r *statusRecorder) Write(b []byte) (int, error) {
	if r.status == 0 {
		r.status = http.StatusOK
	}
	n, err := r.ResponseWriter.Write(b)
	r.bytes += n
	return n, err
}

func (r *statusRecorder) Flush() {
	if flusher, ok := r.ResponseWriter.(http.Flusher); ok {
		flusher.Flush()
	}
}
