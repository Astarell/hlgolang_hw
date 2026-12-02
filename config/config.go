package config

import (
	"fmt"
	"os"
	"strconv"
	"strings"
	"time"
)

type MinIOConfig struct {
	Endpoint       string
	PublicEndpoint string
	AccessKey      string
	SecretKey      string
	Bucket         string
	Region         string
	UseSSL         bool
}

type Config struct {
	HTTPAddr      string
	LogLevel      string
	ShutdownAfter time.Duration

	RateLimitRPS   float64
	RateLimitBurst int

	AuditWorkers   int
	AuditQueueSize int

	NotifyWorkers   int
	NotifyQueueSize int

	MinIO MinIOConfig
}

func Load() (Config, error) {
	cfg := Config{
		HTTPAddr:      envString("HTTP_ADDR", ":8080"),
		LogLevel:      envString("LOG_LEVEL", "info"),
		ShutdownAfter: 10 * time.Second,
	}

	var err error
	if cfg.RateLimitRPS, err = envFloatAlias("RATE_LIMIT", "RATE_LIMIT_RPS", 1000); err != nil {
		return Config{}, err
	}
	if cfg.RateLimitBurst, err = envIntAlias("RATE_BURST", "RATE_LIMIT_BURST", 100); err != nil {
		return Config{}, err
	}
	if cfg.AuditWorkers, err = envInt("AUDIT_WORKERS", 4); err != nil {
		return Config{}, err
	}
	if cfg.AuditQueueSize, err = envInt("AUDIT_QUEUE_SIZE", 8192); err != nil {
		return Config{}, err
	}
	if cfg.NotifyWorkers, err = envInt("NOTIFY_WORKERS", 4); err != nil {
		return Config{}, err
	}
	if cfg.NotifyQueueSize, err = envInt("NOTIFY_QUEUE_SIZE", 8192); err != nil {
		return Config{}, err
	}
	if cfg.ShutdownAfter, err = envDuration("SHUTDOWN_TIMEOUT", 10*time.Second); err != nil {
		return Config{}, err
	}

	cfg.MinIO = MinIOConfig{
		Endpoint:       envString("MINIO_ENDPOINT", ""),
		PublicEndpoint: envString("MINIO_PUBLIC_ENDPOINT", ""),
		AccessKey:      envString("MINIO_ACCESS_KEY", ""),
		SecretKey:      envString("MINIO_SECRET_KEY", ""),
		Bucket:         envString("MINIO_BUCKET", "users-avatars"),
		Region:         envString("MINIO_REGION", "us-east-1"),
	}
	if cfg.MinIO.UseSSL, err = envBool("MINIO_USE_SSL", false); err != nil {
		return Config{}, err
	}

	if err := cfg.validate(); err != nil {
		return Config{}, err
	}
	return cfg, nil
}

func (c Config) validate() error {
	if c.RateLimitRPS <= 0 {
		return errorsf("RATE_LIMIT must be greater than zero")
	}
	if c.RateLimitBurst < 1 {
		return errorsf("RATE_BURST must be at least 1")
	}
	if c.AuditWorkers < 1 {
		return errorsf("AUDIT_WORKERS must be at least 1")
	}
	if c.AuditQueueSize < 1 {
		return errorsf("AUDIT_QUEUE_SIZE must be at least 1")
	}
	if c.NotifyWorkers < 1 {
		return errorsf("NOTIFY_WORKERS must be at least 1")
	}
	if c.NotifyQueueSize < 1 {
		return errorsf("NOTIFY_QUEUE_SIZE must be at least 1")
	}
	if c.ShutdownAfter <= 0 {
		return errorsf("SHUTDOWN_TIMEOUT must be greater than zero")
	}
	if c.MinIO.Endpoint != "" {
		if c.MinIO.AccessKey == "" || c.MinIO.SecretKey == "" {
			return errorsf("MINIO_ACCESS_KEY and MINIO_SECRET_KEY are required when MINIO_ENDPOINT is set")
		}
		if c.MinIO.Bucket == "" {
			return errorsf("MINIO_BUCKET must not be empty")
		}
	}
	return nil
}

func envString(key, fallback string) string {
	if value, ok := os.LookupEnv(key); ok && strings.TrimSpace(value) != "" {
		return strings.TrimSpace(value)
	}
	return fallback
}

func envInt(key string, fallback int) (int, error) {
	value, ok := os.LookupEnv(key)
	if !ok || strings.TrimSpace(value) == "" {
		return fallback, nil
	}
	parsed, err := strconv.Atoi(strings.TrimSpace(value))
	if err != nil {
		return 0, fmt.Errorf("parse %s: %w", key, err)
	}
	return parsed, nil
}

func envFloat(key string, fallback float64) (float64, error) {
	value, ok := os.LookupEnv(key)
	if !ok || strings.TrimSpace(value) == "" {
		return fallback, nil
	}
	parsed, err := strconv.ParseFloat(strings.TrimSpace(value), 64)
	if err != nil {
		return 0, fmt.Errorf("parse %s: %w", key, err)
	}
	return parsed, nil
}

func envFloatAlias(primary, legacy string, fallback float64) (float64, error) {
	if value, ok := os.LookupEnv(primary); ok && strings.TrimSpace(value) != "" {
		parsed, err := strconv.ParseFloat(strings.TrimSpace(value), 64)
		if err != nil {
			return 0, fmt.Errorf("parse %s: %w", primary, err)
		}
		return parsed, nil
	}
	return envFloat(legacy, fallback)
}

func envIntAlias(primary, legacy string, fallback int) (int, error) {
	if value, ok := os.LookupEnv(primary); ok && strings.TrimSpace(value) != "" {
		parsed, err := strconv.Atoi(strings.TrimSpace(value))
		if err != nil {
			return 0, fmt.Errorf("parse %s: %w", primary, err)
		}
		return parsed, nil
	}
	return envInt(legacy, fallback)
}

func envBool(key string, fallback bool) (bool, error) {
	value, ok := os.LookupEnv(key)
	if !ok || strings.TrimSpace(value) == "" {
		return fallback, nil
	}
	parsed, err := strconv.ParseBool(strings.TrimSpace(value))
	if err != nil {
		return false, fmt.Errorf("parse %s: %w", key, err)
	}
	return parsed, nil
}

func envDuration(key string, fallback time.Duration) (time.Duration, error) {
	value, ok := os.LookupEnv(key)
	if !ok || strings.TrimSpace(value) == "" {
		return fallback, nil
	}
	parsed, err := time.ParseDuration(strings.TrimSpace(value))
	if err != nil {
		return 0, fmt.Errorf("parse %s: %w", key, err)
	}
	return parsed, nil
}

func errorsf(message string) error {
	return fmt.Errorf("invalid configuration: %s", message)
}
