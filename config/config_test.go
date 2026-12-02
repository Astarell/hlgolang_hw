package config

import (
	"testing"
	"time"
)

func TestLoadDefaults(t *testing.T) {
	for _, key := range []string{
		"HTTP_ADDR", "LOG_LEVEL", "RATE_LIMIT", "RATE_BURST",
		"RATE_LIMIT_RPS", "RATE_LIMIT_BURST",
		"AUDIT_WORKERS", "AUDIT_QUEUE_SIZE", "NOTIFY_WORKERS", "NOTIFY_QUEUE_SIZE",
		"SHUTDOWN_TIMEOUT", "MINIO_ENDPOINT", "MINIO_ACCESS_KEY", "MINIO_SECRET_KEY",
		"MINIO_BUCKET", "MINIO_USE_SSL",
	} {
		t.Setenv(key, "")
	}

	cfg, err := Load()
	if err != nil {
		t.Fatalf("Load() error = %v", err)
	}

	if cfg.HTTPAddr != ":8080" {
		t.Errorf("HTTPAddr = %q, want :8080", cfg.HTTPAddr)
	}
	if cfg.RateLimitRPS != 1000 {
		t.Errorf("RateLimitRPS = %v, want 1000", cfg.RateLimitRPS)
	}
	if cfg.RateLimitBurst != 100 {
		t.Errorf("RateLimitBurst = %d, want 100", cfg.RateLimitBurst)
	}
	if cfg.MinIO.Endpoint != "" {
		t.Errorf("MinIO.Endpoint = %q, want empty (disabled) by default", cfg.MinIO.Endpoint)
	}
	if cfg.MinIO.PublicEndpoint != "" {
		t.Errorf("MinIO.PublicEndpoint = %q, want empty by default", cfg.MinIO.PublicEndpoint)
	}
	if cfg.MinIO.Region != "us-east-1" {
		t.Errorf("MinIO.Region = %q, want us-east-1", cfg.MinIO.Region)
	}
	if cfg.ShutdownAfter != 10*time.Second {
		t.Errorf("ShutdownAfter = %v, want 10s", cfg.ShutdownAfter)
	}
}

func TestLoadOverrides(t *testing.T) {
	t.Setenv("HTTP_ADDR", ":9090")
	t.Setenv("RATE_LIMIT", "2500.5")
	t.Setenv("RATE_BURST", "6000")
	t.Setenv("RATE_LIMIT_RPS", "")
	t.Setenv("RATE_LIMIT_BURST", "")
	t.Setenv("LOG_LEVEL", "debug")
	t.Setenv("MINIO_ENDPOINT", "minio:9000")
	t.Setenv("MINIO_PUBLIC_ENDPOINT", "localhost:9000")
	t.Setenv("MINIO_ACCESS_KEY", "key")
	t.Setenv("MINIO_SECRET_KEY", "secret")
	t.Setenv("MINIO_BUCKET", "avatars")
	t.Setenv("MINIO_USE_SSL", "true")
	t.Setenv("SHUTDOWN_TIMEOUT", "3s")

	cfg, err := Load()
	if err != nil {
		t.Fatalf("Load() error = %v", err)
	}

	if cfg.HTTPAddr != ":9090" || cfg.RateLimitRPS != 2500.5 || cfg.RateLimitBurst != 6000 {
		t.Errorf("unexpected config: %+v", cfg)
	}
	if !cfg.MinIO.UseSSL || cfg.MinIO.Bucket != "avatars" {
		t.Errorf("unexpected MinIO config: %+v", cfg.MinIO)
	}
	if cfg.MinIO.PublicEndpoint != "localhost:9000" {
		t.Errorf("MinIO.PublicEndpoint = %q, want localhost:9000", cfg.MinIO.PublicEndpoint)
	}
	if cfg.ShutdownAfter != 3*time.Second {
		t.Errorf("ShutdownAfter = %v, want 3s", cfg.ShutdownAfter)
	}
}

func TestLoadRejectsInvalidValues(t *testing.T) {
	t.Run("invalid rate", func(t *testing.T) {
		t.Setenv("RATE_LIMIT", "not-a-number")
		if _, err := Load(); err == nil {
			t.Fatal("Load() error = nil, want parse error")
		}
	})

	t.Run("zero rate", func(t *testing.T) {
		t.Setenv("RATE_LIMIT", "0")
		if _, err := Load(); err == nil {
			t.Fatal("Load() error = nil, want validation error")
		}
	})

	t.Run("invalid burst", func(t *testing.T) {
		t.Setenv("RATE_BURST", "0")
		if _, err := Load(); err == nil {
			t.Fatal("Load() error = nil, want validation error")
		}
	})

	t.Run("partial minio config", func(t *testing.T) {
		t.Setenv("MINIO_ENDPOINT", "minio:9000")
		t.Setenv("MINIO_ACCESS_KEY", "")
		t.Setenv("MINIO_SECRET_KEY", "")
		if _, err := Load(); err == nil {
			t.Fatal("Load() error = nil, want validation error")
		}
	})
}

func TestLoadLegacyRateLimitNames(t *testing.T) {
	t.Setenv("RATE_LIMIT", "")
	t.Setenv("RATE_BURST", "")
	t.Setenv("RATE_LIMIT_RPS", "1500")
	t.Setenv("RATE_LIMIT_BURST", "250")
	t.Setenv("MINIO_ENDPOINT", "")
	t.Setenv("MINIO_ACCESS_KEY", "")
	t.Setenv("MINIO_SECRET_KEY", "")

	cfg, err := Load()
	if err != nil {
		t.Fatalf("Load() error = %v", err)
	}
	if cfg.RateLimitRPS != 1500 || cfg.RateLimitBurst != 250 {
		t.Errorf("legacy rate config = (%v, %d), want (1500, 250)", cfg.RateLimitRPS, cfg.RateLimitBurst)
	}
}
