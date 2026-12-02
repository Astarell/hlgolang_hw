package services

import (
	"context"
	"errors"
	"fmt"
	"sync"
	"time"

	"go-microservice/metrics"
	"go-microservice/models"
	"go-microservice/utils"
)

var (
	ErrUserNotFound  = errors.New("user not found")
	ErrEmailConflict = errors.New("email already exists")
)

type AuditSink interface {
	Log(event utils.AuditEvent)
}

type NotificationSink interface {
	Notify(notification Notification)
}

type UserService struct {
	mu        sync.RWMutex
	users     map[int]models.User
	order     []int
	emailToID map[string]int
	nextID    int

	audit    AuditSink
	notifier NotificationSink
	now      func() time.Time
}

func NewUserService(audit AuditSink, notifier NotificationSink) *UserService {
	return &UserService{
		users:     make(map[int]models.User),
		order:     make([]int, 0, 64),
		emailToID: make(map[string]int),
		audit:     audit,
		notifier:  notifier,
		now:       time.Now,
	}
}

func (s *UserService) List() []models.User {
	s.mu.RLock()
	defer s.mu.RUnlock()

	users := make([]models.User, 0, len(s.order))
	for _, id := range s.order {
		users = append(users, s.users[id])
	}
	return users
}

func (s *UserService) Count() int {
	s.mu.RLock()
	defer s.mu.RUnlock()
	return len(s.users)
}

func (s *UserService) Get(id int) (models.User, bool) {
	s.mu.RLock()
	defer s.mu.RUnlock()

	user, ok := s.users[id]
	return user, ok
}

func (s *UserService) Exists(id int) bool {
	s.mu.RLock()
	defer s.mu.RUnlock()

	_, ok := s.users[id]
	return ok
}

func (s *UserService) Create(ctx context.Context, input models.UserInput) (models.User, error) {
	input.Normalize()
	if err := models.ValidateInput(input); err != nil {
		return models.User{}, err
	}

	s.mu.Lock()
	if _, exists := s.emailToID[input.Email]; exists {
		s.mu.Unlock()
		return models.User{}, ErrEmailConflict
	}

	now := s.now().UTC()
	s.nextID++
	user := models.User{
		ID:        s.nextID,
		Name:      input.Name,
		Email:     input.Email,
		CreatedAt: now,
		UpdatedAt: now,
	}

	s.users[user.ID] = user
	s.order = append(s.order, user.ID)
	s.emailToID[user.Email] = user.ID
	metrics.UsersGauge.Set(float64(len(s.users)))
	s.mu.Unlock()

	s.emitAudit(ctx, "CREATE", user)
	s.notify("user_created", user, fmt.Sprintf("Welcome, %s!", user.Name))

	return user, nil
}

func (s *UserService) Update(ctx context.Context, id int, input models.UserInput) (models.User, error) {
	input.Normalize()
	if err := models.ValidateInput(input); err != nil {
		return models.User{}, err
	}

	s.mu.Lock()
	user, exists := s.users[id]
	if !exists {
		s.mu.Unlock()
		return models.User{}, ErrUserNotFound
	}
	if owner, taken := s.emailToID[input.Email]; taken && owner != id {
		s.mu.Unlock()
		return models.User{}, ErrEmailConflict
	}

	if user.Email != input.Email {
		delete(s.emailToID, user.Email)
		s.emailToID[input.Email] = id
	}
	user.Name = input.Name
	user.Email = input.Email
	user.UpdatedAt = s.now().UTC()
	s.users[id] = user
	s.mu.Unlock()

	s.emitAudit(ctx, "UPDATE", user)
	s.notify("user_updated", user, fmt.Sprintf("Profile of user %d was updated", user.ID))

	return user, nil
}

func (s *UserService) Delete(ctx context.Context, id int) error {
	s.mu.Lock()
	user, exists := s.users[id]
	if !exists {
		s.mu.Unlock()
		return ErrUserNotFound
	}

	delete(s.users, id)
	delete(s.emailToID, user.Email)
	for i, orderID := range s.order {
		if orderID == id {
			s.order = append(s.order[:i], s.order[i+1:]...)
			break
		}
	}
	metrics.UsersGauge.Set(float64(len(s.users)))
	s.mu.Unlock()

	s.emitAudit(ctx, "DELETE", user)
	s.notify("user_deleted", user, fmt.Sprintf("Account of user %d was deleted", user.ID))

	return nil
}

func (s *UserService) emitAudit(ctx context.Context, action string, user models.User) {
	if s.audit == nil {
		return
	}
	s.audit.Log(utils.AuditEvent{
		Time:      s.now().UTC(),
		Action:    action,
		UserID:    user.ID,
		RequestID: utils.RequestIDFromContext(ctx),
		Details: map[string]any{
			"name":  user.Name,
			"email": user.Email,
		},
	})
}

func (s *UserService) notify(eventType string, user models.User, message string) {
	if s.notifier == nil {
		return
	}
	s.notifier.Notify(Notification{
		Type:      eventType,
		UserID:    user.ID,
		Email:     user.Email,
		Message:   message,
		CreatedAt: s.now().UTC(),
	})
}
