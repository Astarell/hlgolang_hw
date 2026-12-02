package services

import (
	"context"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"net/http"
	"net/url"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"github.com/minio/minio-go/v7"
	"github.com/minio/minio-go/v7/pkg/credentials"
)

var (
	ErrStorageDisabled = errors.New("object storage integration is disabled")
	ErrAvatarNotFound  = errors.New("avatar not found")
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

type IntegrationService struct {
	client       *minio.Client
	publicClient *minio.Client
	bucket       string
	enabled      bool
	logger       *slog.Logger

	mu    sync.Mutex
	ready atomic.Bool
}

func NewIntegrationService(cfg MinIOConfig, logger *slog.Logger) (*IntegrationService, error) {
	if logger == nil {
		logger = slog.Default()
	}

	service := &IntegrationService{bucket: cfg.Bucket, logger: logger}
	endpoint := normalizeEndpoint(cfg.Endpoint)
	if endpoint == "" {
		logger.Warn("minio integration disabled: MINIO_ENDPOINT is empty")
		return service, nil
	}
	if cfg.Bucket == "" {
		return nil, errors.New("minio bucket must not be empty")
	}
	if cfg.AccessKey == "" || cfg.SecretKey == "" {
		return nil, errors.New("minio access key and secret key must not be empty")
	}

	client, err := minio.New(endpoint, &minio.Options{
		Creds:  credentials.NewStaticV4(cfg.AccessKey, cfg.SecretKey, ""),
		Secure: cfg.UseSSL,
		Region: cfg.Region,
	})
	if err != nil {
		return nil, fmt.Errorf("create minio client: %w", err)
	}

	service.client = client
	service.publicClient = client

	publicEndpoint := normalizeEndpoint(cfg.PublicEndpoint)
	if publicEndpoint != "" && publicEndpoint != endpoint {
		publicClient, err := minio.New(publicEndpoint, &minio.Options{
			Creds:  credentials.NewStaticV4(cfg.AccessKey, cfg.SecretKey, ""),
			Secure: cfg.UseSSL,
			Region: cfg.Region,
		})
		if err != nil {
			return nil, fmt.Errorf("create public minio client: %w", err)
		}
		service.publicClient = publicClient
	}

	service.enabled = true
	return service, nil
}

func (s *IntegrationService) Start(ctx context.Context) {
	if !s.enabled {
		return
	}

	delay := time.Second
	for {
		if err := s.ensureReady(ctx); err == nil {
			s.logger.Info("minio bucket is ready", "bucket", s.bucket)
			return
		} else if ctx.Err() != nil {
			return
		} else {
			s.logger.Warn("minio is not ready, retrying", "error", err, "retry_in", delay)
		}

		timer := time.NewTimer(delay)
		select {
		case <-ctx.Done():
			timer.Stop()
			return
		case <-timer.C:
		}
		if delay < 30*time.Second {
			delay *= 2
		}
	}
}

func normalizeEndpoint(endpoint string) string {
	endpoint = strings.TrimSpace(endpoint)
	endpoint = strings.TrimPrefix(endpoint, "http://")
	endpoint = strings.TrimPrefix(endpoint, "https://")
	return strings.TrimSuffix(endpoint, "/")
}

func (s *IntegrationService) Enabled() bool {
	return s.enabled
}

func (s *IntegrationService) Ready() bool {
	return !s.enabled || s.ready.Load()
}

func (s *IntegrationService) ensureReady(ctx context.Context) error {
	if !s.enabled {
		return ErrStorageDisabled
	}
	if s.ready.Load() {
		return nil
	}

	s.mu.Lock()
	defer s.mu.Unlock()
	if s.ready.Load() {
		return nil
	}

	opCtx, cancel := context.WithTimeout(ctx, 5*time.Second)
	defer cancel()

	exists, err := s.client.BucketExists(opCtx, s.bucket)
	if err != nil {
		return fmt.Errorf("check bucket %q: %w", s.bucket, err)
	}
	if !exists {
		err = s.client.MakeBucket(opCtx, s.bucket, minio.MakeBucketOptions{})
		if err != nil {
			resp := minio.ToErrorResponse(err)
			if resp.Code != "BucketAlreadyOwnedByYou" && resp.Code != "BucketAlreadyExists" {
				return fmt.Errorf("create bucket %q: %w", s.bucket, err)
			}
		}
	}

	s.ready.Store(true)
	return nil
}

func (s *IntegrationService) Upload(ctx context.Context, userID int, contentType string, reader io.Reader, size int64) (string, error) {
	if err := s.ensureReady(ctx); err != nil {
		return "", err
	}

	opCtx, cancel := context.WithTimeout(ctx, 30*time.Second)
	defer cancel()

	key := avatarKey(userID)
	_, err := s.client.PutObject(opCtx, s.bucket, key, reader, size, minio.PutObjectOptions{
		ContentType: contentType,
	})
	if err != nil {
		s.ready.Store(false)
		return "", fmt.Errorf("put avatar object: %w", err)
	}
	return key, nil
}

func (s *IntegrationService) PresignedGetURL(ctx context.Context, userID int, expiry time.Duration) (string, error) {
	if err := s.ensureReady(ctx); err != nil {
		return "", err
	}
	if expiry <= 0 {
		expiry = 15 * time.Minute
	}

	key := avatarKey(userID)
	statCtx, cancel := context.WithTimeout(ctx, 10*time.Second)
	defer cancel()

	if _, err := s.client.StatObject(statCtx, s.bucket, key, minio.StatObjectOptions{}); err != nil {
		if isObjectNotFound(err) {
			return "", ErrAvatarNotFound
		}
		return "", fmt.Errorf("stat avatar object: %w", err)
	}

	url, err := s.publicClient.PresignedGetObject(ctx, s.bucket, key, expiry, url.Values{})
	if err != nil {
		return "", fmt.Errorf("presign avatar object: %w", err)
	}
	return url.String(), nil
}

func (s *IntegrationService) Delete(ctx context.Context, userID int) error {
	if err := s.ensureReady(ctx); err != nil {
		return err
	}

	opCtx, cancel := context.WithTimeout(ctx, 30*time.Second)
	defer cancel()

	if err := s.client.RemoveObject(opCtx, s.bucket, avatarKey(userID), minio.RemoveObjectOptions{}); err != nil {
		s.ready.Store(false)
		return fmt.Errorf("remove avatar object: %w", err)
	}
	return nil
}

func avatarKey(userID int) string {
	return fmt.Sprintf("avatars/%d", userID)
}

func isObjectNotFound(err error) bool {
	resp := minio.ToErrorResponse(err)
	return resp.Code == "NoSuchKey" ||
		resp.Code == "NotFound" ||
		resp.StatusCode == http.StatusNotFound
}
