package models

import (
	"fmt"
	"net/mail"
	"regexp"
	"strings"
	"time"
	"unicode"
	"unicode/utf8"
)

const (
	MaxNameLength = 100
	MaxEmailLength = 254
	MaxLocalPartLength = 64
)

var emailPattern = regexp.MustCompile(`^[a-zA-Z0-9.!#$%&'*+/=?^_|~-]+@[a-zA-Z0-9](?:[a-zA-Z0-9-]{0,61}[a-zA-Z0-9])?(?:\.[a-zA-Z0-9](?:[a-zA-Z0-9-]{0,61}[a-zA-Z0-9])?)+$`)

type User struct {
	ID        int       `json:"id"`
	Name      string    `json:"name"`
	Email     string    `json:"email"`
	CreatedAt time.Time `json:"created_at"`
	UpdatedAt time.Time `json:"updated_at"`
}

type UserInput struct {
	Name  string `json:"name"`
	Email string `json:"email"`
}

func (in *UserInput) Normalize() {
	in.Name = strings.TrimSpace(in.Name)
	in.Email = strings.ToLower(strings.TrimSpace(in.Email))
}

type ValidationError struct {
	Field   string `json:"field"`
	Message string `json:"message"`
}

func (e *ValidationError) Error() string {
	return fmt.Sprintf("%s: %s", e.Field, e.Message)
}

func ValidateInput(in UserInput) error {
	if err := ValidateName(in.Name); err != nil {
		return err
	}
	return ValidateEmail(in.Email)
}

func ValidateName(name string) error {
	if name == "" {
		return &ValidationError{Field: "name", Message: "name is required"}
	}
	if utf8.RuneCountInString(name) > MaxNameLength {
		return &ValidationError{
			Field:   "name",
			Message: fmt.Sprintf("name must be at most %d characters", MaxNameLength),
		}
	}
	if strings.IndexFunc(name, unicode.IsControl) >= 0 {
		return &ValidationError{Field: "name", Message: "name must not contain control characters"}
	}
	return nil
}

func ValidateEmail(email string) error {
	if email == "" {
		return &ValidationError{Field: "email", Message: "email is required"}
	}
	if len(email) > MaxEmailLength {
		return &ValidationError{
			Field:   "email",
			Message: fmt.Sprintf("email must be at most %d characters", MaxEmailLength),
		}
	}
	if strings.Contains(email, "..") {
		return &ValidationError{Field: "email", Message: "email is not valid"}
	}

	at := strings.LastIndexByte(email, '@')
	if at <= 0 || at == len(email)-1 {
		return &ValidationError{Field: "email", Message: "email is not valid"}
	}
	if len(email[:at]) > MaxLocalPartLength {
		return &ValidationError{Field: "email", Message: "email local part is too long"}
	}

	if !emailPattern.MatchString(email) {
		return &ValidationError{Field: "email", Message: "email is not valid"}
	}

	addr, err := mail.ParseAddress(email)
	if err != nil || !strings.EqualFold(addr.Address, email) {
		return &ValidationError{Field: "email", Message: "email is not valid"}
	}
	return nil
}
