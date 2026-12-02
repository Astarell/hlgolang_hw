package services

import (
	"context"
	"errors"
	"fmt"
	"sync"
	"testing"

	"go-microservice/models"
	"go-microservice/utils"
)

func TestUserServiceCRUD(t *testing.T) {
	service := NewUserService(nil, nil)
	ctx := context.Background()

	created, err := service.Create(ctx, models.UserInput{Name: "  Alice  ", Email: " Alice@Example.COM "})
	if err != nil {
		t.Fatalf("Create() error = %v", err)
	}
	if created.ID != 1 {
		t.Errorf("Create() ID = %d, want 1", created.ID)
	}
	if created.Name != "Alice" {
		t.Errorf("Create() Name = %q, want %q", created.Name, "Alice")
	}
	if created.Email != "alice@example.com" {
		t.Errorf("Create() Email = %q, want %q", created.Email, "alice@example.com")
	}
	if created.CreatedAt.IsZero() || created.UpdatedAt.IsZero() {
		t.Error("Create() must set timestamps")
	}

	got, ok := service.Get(created.ID)
	if !ok || got.Email != created.Email {
		t.Fatalf("Get() = (%+v, %v), want the created user", got, ok)
	}

	list := service.List()
	if len(list) != 1 || list[0].ID != created.ID {
		t.Fatalf("List() = %+v, want one user with ID %d", list, created.ID)
	}

	updated, err := service.Update(ctx, created.ID, models.UserInput{Name: "Bob", Email: "bob@example.com"})
	if err != nil {
		t.Fatalf("Update() error = %v", err)
	}
	if updated.Name != "Bob" || updated.Email != "bob@example.com" {
		t.Errorf("Update() = %+v, want updated fields", updated)
	}
	if updated.CreatedAt != created.CreatedAt {
		t.Error("Update() must not change created_at")
	}

	if err := service.Delete(ctx, created.ID); err != nil {
		t.Fatalf("Delete() error = %v", err)
	}
	if _, ok := service.Get(created.ID); ok {
		t.Error("Get() after Delete() returned a user")
	}
	if err := service.Delete(ctx, created.ID); !errors.Is(err, ErrUserNotFound) {
		t.Errorf("second Delete() error = %v, want ErrUserNotFound", err)
	}
}

func TestCreateValidation(t *testing.T) {
	service := NewUserService(nil, nil)
	ctx := context.Background()

	tests := []struct {
		name  string
		input models.UserInput
	}{
		{name: "empty name", input: models.UserInput{Name: "", Email: "a@example.com"}},
		{name: "empty email", input: models.UserInput{Name: "Alice", Email: ""}},
		{name: "email without at", input: models.UserInput{Name: "Alice", Email: "invalid"}},
		{name: "email without domain dot", input: models.UserInput{Name: "Alice", Email: "a@localhost"}},
		{name: "email with spaces", input: models.UserInput{Name: "Alice", Email: "a b@example.com"}},
		{name: "double dot", input: models.UserInput{Name: "Alice", Email: "a..b@example.com"}},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			_, err := service.Create(ctx, tc.input)
			var validation *models.ValidationError
			if !errors.As(err, &validation) {
				t.Fatalf("Create() error = %v, want ValidationError", err)
			}
		})
	}

	valid := []models.UserInput{
		{Name: "Иван Петров", Email: "ivan.petrov+tag@example.co.uk"},
		{Name: "A", Email: "a@b.io"},
	}
	for _, input := range valid {
		if _, err := service.Create(ctx, input); err != nil {
			t.Errorf("Create(%q, %q) error = %v, want nil", input.Name, input.Email, err)
		}
	}
}

func TestEmailUniqueness(t *testing.T) {
	service := NewUserService(nil, nil)
	ctx := context.Background()

	first, err := service.Create(ctx, models.UserInput{Name: "Alice", Email: "Alice@Example.com"})
	if err != nil {
		t.Fatalf("Create() error = %v", err)
	}
	second, err := service.Create(ctx, models.UserInput{Name: "Bob", Email: "bob@example.com"})
	if err != nil {
		t.Fatalf("Create() error = %v", err)
	}

	if _, err := service.Create(ctx, models.UserInput{Name: "Eve", Email: "alice@example.COM"}); !errors.Is(err, ErrEmailConflict) {
		t.Errorf("duplicate Create() error = %v, want ErrEmailConflict", err)
	}
	if _, err := service.Update(ctx, second.ID, models.UserInput{Name: "Bob", Email: first.Email}); !errors.Is(err, ErrEmailConflict) {
		t.Errorf("conflicting Update() error = %v, want ErrEmailConflict", err)
	}

	if _, err := service.Update(ctx, second.ID, models.UserInput{Name: "Bobby", Email: second.Email}); err != nil {
		t.Errorf("Update() with own email error = %v, want nil", err)
	}
}

func TestConcurrentCreates(t *testing.T) {
	service := NewUserService(nil, nil)
	ctx := context.Background()

	const goroutines = 200
	var wg sync.WaitGroup
	ids := make(chan int, goroutines)
	errs := make(chan error, goroutines)

	wg.Add(goroutines)
	for i := 0; i < goroutines; i++ {
		go func(i int) {
			defer wg.Done()
			user, err := service.Create(ctx, models.UserInput{
				Name:  fmt.Sprintf("User %d", i),
				Email: fmt.Sprintf("user%d@example.com", i),
			})
			if err != nil {
				errs <- err
				return
			}
			ids <- user.ID
		}(i)
	}
	wg.Wait()
	close(ids)
	close(errs)

	for err := range errs {
		t.Fatalf("concurrent Create() error = %v", err)
	}

	seen := make(map[int]struct{}, goroutines)
	for id := range ids {
		if _, duplicate := seen[id]; duplicate {
			t.Fatalf("duplicate id assigned: %d", id)
		}
		seen[id] = struct{}{}
	}
	if len(seen) != goroutines {
		t.Fatalf("created %d users, want %d", len(seen), goroutines)
	}
	if service.Count() != goroutines {
		t.Fatalf("Count() = %d, want %d", service.Count(), goroutines)
	}
}

func TestConcurrentReadsAndWrites(t *testing.T) {
	service := NewUserService(nil, nil)
	ctx := context.Background()

	user, err := service.Create(ctx, models.UserInput{Name: "Alice", Email: "alice@example.com"})
	if err != nil {
		t.Fatalf("Create() error = %v", err)
	}

	var wg sync.WaitGroup
	for i := 0; i < 50; i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			for j := 0; j < 100; j++ {
				service.List()
				service.Get(user.ID)
				service.Count()
			}
		}()
	}
	for i := 0; i < 10; i++ {
		wg.Add(1)
		go func(i int) {
			defer wg.Done()
			_, _ = service.Update(ctx, user.ID, models.UserInput{
				Name:  fmt.Sprintf("Alice %d", i),
				Email: user.Email,
			})
		}(i)
	}
	wg.Wait()
}

type fakeAuditSink struct {
	events []utils.AuditEvent
}

func (f *fakeAuditSink) Log(event utils.AuditEvent) {
	f.events = append(f.events, event)
}

type fakeNotificationSink struct {
	notifications []Notification
}

func (f *fakeNotificationSink) Notify(notification Notification) {
	f.notifications = append(f.notifications, notification)
}

func TestAuditAndNotificationReceiveAssignedID(t *testing.T) {
	audit := &fakeAuditSink{}
	notifier := &fakeNotificationSink{}
	service := NewUserService(audit, notifier)

	ctx := utils.WithRequestID(context.Background(), "0123456789abcdef")
	user, err := service.Create(ctx, models.UserInput{Name: "Alice", Email: "alice@example.com"})
	if err != nil {
		t.Fatalf("Create() error = %v", err)
	}

	if len(audit.events) != 1 {
		t.Fatalf("audit events = %d, want 1", len(audit.events))
	}
	if audit.events[0].UserID != user.ID || audit.events[0].UserID == 0 {
		t.Errorf("audit UserID = %d, want %d and non-zero", audit.events[0].UserID, user.ID)
	}
	if audit.events[0].RequestID != "0123456789abcdef" {
		t.Errorf("audit RequestID = %q, want request id from context", audit.events[0].RequestID)
	}
	if len(notifier.notifications) != 1 || notifier.notifications[0].UserID != user.ID {
		t.Errorf("notifications = %+v, want one notification with user id %d", notifier.notifications, user.ID)
	}
}
