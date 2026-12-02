package main

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"net/http"
	"os"
	"os/signal"
	"syscall"
	"time"

	"github.com/gorilla/mux"
	"golang.org/x/time/rate"

	"go-microservice/config"
	"go-microservice/handlers"
	"go-microservice/metrics"
	"go-microservice/services"
	"go-microservice/utils"
)

var version = "dev"

func main() {
	if err := run(); err != nil {
		fmt.Fprintf(os.Stderr, "fatal: %v\n", err)
		os.Exit(1)
	}
}

func run() error {
	cfg, err := config.Load()
	if err != nil {
		return err
	}

	logger := utils.NewLogger(cfg.LogLevel)
	slog.SetDefault(logger)

	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()

	audit := utils.NewAuditLogger(logger, cfg.AuditWorkers, cfg.AuditQueueSize)
	notifier := services.NewNotificationService(logger, cfg.NotifyWorkers, cfg.NotifyQueueSize)
	users := services.NewUserService(audit, notifier)

	storage, err := services.NewIntegrationService(services.MinIOConfig{
		Endpoint:       cfg.MinIO.Endpoint,
		PublicEndpoint: cfg.MinIO.PublicEndpoint,
		AccessKey:      cfg.MinIO.AccessKey,
		SecretKey:      cfg.MinIO.SecretKey,
		Bucket:         cfg.MinIO.Bucket,
		Region:         cfg.MinIO.Region,
		UseSSL:         cfg.MinIO.UseSSL,
	}, logger)
	if err != nil {
		return fmt.Errorf("configure object storage: %w", err)
	}
	go storage.Start(ctx)

	metrics.SetBuildInfo(version)
	metrics.SetRateLimit(cfg.RateLimitRPS, cfg.RateLimitBurst)
	metrics.UsersGauge.Set(float64(users.Count()))

	limiter := rate.NewLimiter(rate.Limit(cfg.RateLimitRPS), cfg.RateLimitBurst)

	router := mux.NewRouter()
	router.Use(utils.RequestIDMiddleware, metrics.Middleware, utils.Recoverer(logger))

	router.HandleFunc("/healthz", handlers.Health).Methods(http.MethodGet)
	router.HandleFunc("/readyz", handlers.Ready(storage)).Methods(http.MethodGet)
	router.Handle("/metrics", metrics.Handler()).Methods(http.MethodGet)

	api := router.PathPrefix("/api").Subrouter()
	api.Use(utils.RateLimitMiddleware(limiter))
	handlers.NewUserHandler(users, logger).Register(api)
	handlers.NewIntegrationHandler(storage, users, logger).Register(api)

	server := &http.Server{
		Addr:              cfg.HTTPAddr,
		Handler:           router,
		ReadHeaderTimeout: 5 * time.Second,
		ReadTimeout:       10 * time.Second,
		WriteTimeout:      15 * time.Second,
		IdleTimeout:       120 * time.Second,
		MaxHeaderBytes:    1 << 20,
		ErrorLog:          slog.NewLogLogger(logger.Handler(), slog.LevelError),
	}

	serverErr := make(chan error, 1)
	go func() {
		logger.Info("http server started",
			"addr", cfg.HTTPAddr,
			"version", version,
			"rate_limit_rps", cfg.RateLimitRPS,
			"rate_limit_burst", cfg.RateLimitBurst,
			"minio_enabled", storage.Enabled(),
		)
		if err := server.ListenAndServe(); err != nil && !errors.Is(err, http.ErrServerClosed) {
			serverErr <- err
		}
	}()

	var runErr error
	select {
	case <-ctx.Done():
		logger.Info("shutdown signal received")
	case runErr = <-serverErr:
		logger.Error("http server failed", "error", runErr)
		stop()
	}

	shutdownCtx, cancel := context.WithTimeout(context.Background(), cfg.ShutdownAfter)
	defer cancel()

	var shutdownErr error
	if err := server.Shutdown(shutdownCtx); err != nil {
		shutdownErr = errors.Join(shutdownErr, fmt.Errorf("shutdown http server: %w", err))
	}
	if err := audit.Shutdown(shutdownCtx); err != nil {
		shutdownErr = errors.Join(shutdownErr, fmt.Errorf("shutdown audit logger: %w", err))
	}
	if err := notifier.Shutdown(shutdownCtx); err != nil {
		shutdownErr = errors.Join(shutdownErr, fmt.Errorf("shutdown notifications: %w", err))
	}

	logger.Info("shutdown complete", "dropped_audit_events", audit.Dropped())
	return errors.Join(runErr, shutdownErr)
}
