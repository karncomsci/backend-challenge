// Package domain holds the User Management business model. It depends on
// nothing but the standard library.
package domain

import (
	"net/mail"
	"strings"
	"time"
	"unicode/utf8"
)

const (
	maxNameLength     = 100
	minPasswordLength = 8
)

// MaxPasswordBytes is the longest password accepted. bcrypt ignores everything
// past 72 bytes, so longer passwords are rejected rather than silently truncated.
const MaxPasswordBytes = 72

// User is a person known to the system, identified by a unique email address.
type User struct {
	ID           string
	Name         string
	Email        string
	PasswordHash string
	CreatedAt    time.Time
}

// NewUser builds a User from raw input, normalizing and validating the name
// and email. The ID is assigned later by the repository.
func NewUser(name, email, passwordHash string, createdAt time.Time) (User, error) {
	name, err := NormalizeName(name)
	if err != nil {
		return User{}, err
	}
	email, err = NormalizeEmail(email)
	if err != nil {
		return User{}, err
	}
	return User{
		Name:         name,
		Email:        email,
		PasswordHash: passwordHash,
		CreatedAt:    createdAt,
	}, nil
}

// NormalizeName trims the name and checks it is present and not too long.
func NormalizeName(raw string) (string, error) {
	name := strings.TrimSpace(raw)
	if name == "" {
		return "", &ValidationError{Field: "name", Message: "is required"}
	}
	if utf8.RuneCountInString(name) > maxNameLength {
		return "", &ValidationError{Field: "name", Message: "must be at most 100 characters"}
	}
	return name, nil
}

// NormalizeEmail trims and lower-cases the email so that addresses differing
// only by case identify the same User, then checks its format.
func NormalizeEmail(raw string) (string, error) {
	email := strings.ToLower(strings.TrimSpace(raw))
	if email == "" {
		return "", &ValidationError{Field: "email", Message: "is required"}
	}
	addr, err := mail.ParseAddress(email)
	// ParseAddress also accepts forms like "Name <a@b.c>"; only a bare address is valid here.
	if err != nil || addr.Address != email {
		return "", &ValidationError{Field: "email", Message: "must be a valid email address"}
	}
	return email, nil
}

// ValidatePassword checks a plain-text password before it is hashed.
func ValidatePassword(password string) error {
	if password == "" {
		return &ValidationError{Field: "password", Message: "is required"}
	}
	if utf8.RuneCountInString(password) < minPasswordLength {
		return &ValidationError{Field: "password", Message: "must be at least 8 characters"}
	}
	if len(password) > MaxPasswordBytes {
		return &ValidationError{Field: "password", Message: "must be at most 72 bytes"}
	}
	return nil
}
