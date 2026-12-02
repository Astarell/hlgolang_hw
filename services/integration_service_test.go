package services

import (
	"bytes"
	"context"
	"errors"
	"log/slog"
	"strings"
	"testing"
	"time"

	"go-microservice/utils"
)

func TestAuditLoggerDrainsOnShutdown(t *testing.T) {
	var buffer bytes.Buffer
	logger := slog.New(slog.NewJSONHandler(&buffer, nil))
	audit := utils.NewAuditLogger(logger, 2, 16)

	for i := 0; i < 10; i++ {
		audit.Log(utils.AuditEvent{Action: "CREATE", UserID: i})
	}

	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	if err := audit.Shutdown(ctx); err != nil {
		t.Fatalf("Shutdown() error = %v", err)
	}

	if got := strings.Count(buffer.String(), `"msg":"audit"`); got != 10 {
		t.Errorf("audit log entries = %d, want 10; output: %s", got, buffer.String())
	}

	audit.Log(utils.AuditEvent{Action: "DELETE", UserID: 1})
}

func TestAuditLoggerDropsWhenQueueIsFull(t *testing.T) {
	logger := slog.New(slowHandler{delay: 5 * time.Millisecond})
	audit := utils.NewAuditLogger(logger, 1, 1)

	for i := 0; i < 50; i++ {
		audit.Log(utils.AuditEvent{Action: "CREATE", UserID: i})
	}

	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	if err := audit.Shutdown(ctx); err != nil {
		t.Fatalf("Shutdown() error = %v", err)
	}
	if audit.Dropped() == 0 {
		t.Error("Dropped() = 0, want at least one dropped event")
	}
}

type slowHandler struct {
	delay time.Duration
}

func (h slowHandler) Enabled(context.Context, slog.Level) bool { return true }

func (h slowHandler) Handle(context.Context, slog.Record) error {
	time.Sleep(h.delay)
	return nil
}

func (h slowHandler) WithAttrs([]slog.Attr) slog.Handler { return h }
func (h slowHandler) WithGroup(string) slog.Handler      { return h }

func TestIntegrationServiceDisabled(t *testing.T) {
	service, err := NewIntegrationService(MinIOConfig{}, nil)
	if err != nil {
		t.Fatalf("NewIntegrationService() error = %v", err)
	}
	if service.Enabled() {
		t.Error("Enabled() = true, want false")
	}
	if !service.Ready() {
		t.Error("Ready() = false, want true for a disabled optional integration")
	}
	if _, err := service.Upload(context.Background(), 1, "image/png", bytes.NewReader(nil), 0); !errors.Is(err, ErrStorageDisabled) {
		t.Errorf("Upload() error = %v, want ErrStorageDisabled", err)
	}
}

func TestIntegrationServiceRejectsIncompleteConfig(t *testing.T) {
	_, err := NewIntegrationService(MinIOConfig{Endpoint: "localhost:9000", Bucket: "avatars"}, nil)
	if err == nil {
		t.Fatal("NewIntegrationService() error = nil, want validation error")
	}
}

func TestIntegrationServiceUsesPublicEndpointForPresigning(t *testing.T) {
	service, err := NewIntegrationService(MinIOConfig{
		Endpoint:       "http://minio:9000/",
		PublicEndpoint: "http://localhost:9000/",
		AccessKey:      "key",
		SecretKey:      "secret",
		Bucket:         "avatars",
		Region:         "us-east-1",
	}, nil)
	if err != nil {
		t.Fatalf("NewIntegrationService() error = %v", err)
	}
	if !service.Enabled() {
		t.Fatal("Enabled() = false, want true")
	}
	if service.publicClient == nil || service.publicClient == service.client {
		t.Error("public client must be a separate client for a different public endpoint")
	}
}

func TestNormalizeEndpoint(t *testing.T) {
	tests := map[string]string{
		"http://localhost:9000/": "localhost:9000",
		"https://minio:9000":     "minio:9000",
		"  minio:9000  ":         "minio:9000",
		"":                       "",
	}
	for input, want := range tests {
		if got := normalizeEndpoint(input); got != want {
			t.Errorf("normalizeEndpoint(%q) = %q, want %q", input, got, want)
		}
	}
}
