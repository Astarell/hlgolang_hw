package services

import (
	"context"
	"log/slog"
	"sync"
	"time"

	"go-microservice/metrics"
)

type Notification struct {
	Type      string    `json:"type"`
	UserID    int       `json:"user_id"`
	Email     string    `json:"email"`
	Message   string    `json:"message"`
	CreatedAt time.Time `json:"created_at"`
}

type NotificationService struct {
	logger *slog.Logger
	events chan Notification
	wg     sync.WaitGroup
	mu     sync.RWMutex
	closed bool
}

func NewNotificationService(logger *slog.Logger, workers, queueSize int) *NotificationService {
	if logger == nil {
		logger = slog.Default()
	}
	if workers < 1 {
		workers = 1
	}
	if queueSize < 1 {
		queueSize = 1
	}

	n := &NotificationService{
		logger: logger,
		events: make(chan Notification, queueSize),
	}
	for i := 0; i < workers; i++ {
		n.wg.Add(1)
		go n.worker()
	}
	return n
}

func (n *NotificationService) worker() {
	defer n.wg.Done()
	for event := range n.events {
		metrics.NotificationsSent.Inc()
		n.logger.Info("notification",
			"time", event.CreatedAt.UTC().Format(time.RFC3339Nano),
			"type", event.Type,
			"user_id", event.UserID,
			"email", event.Email,
			"message", event.Message,
		)
	}
}

func (n *NotificationService) Notify(notification Notification) {
	if notification.CreatedAt.IsZero() {
		notification.CreatedAt = time.Now().UTC()
	}

	n.mu.RLock()
	defer n.mu.RUnlock()
	if n.closed {
		return
	}

	select {
	case n.events <- notification:
	default:
		metrics.NotificationsDropped.Inc()
	}
}

func (n *NotificationService) Shutdown(ctx context.Context) error {
	n.mu.Lock()
	if !n.closed {
		n.closed = true
		close(n.events)
	}
	n.mu.Unlock()

	done := make(chan struct{})
	go func() {
		n.wg.Wait()
		close(done)
	}()

	select {
	case <-done:
		return nil
	case <-ctx.Done():
		return ctx.Err()
	}
}
