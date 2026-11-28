package domain

import (
	"errors"
	"strings"
	"testing"
	"time"
)

func TestNormalizeEmail(t *testing.T) {
	tests := []struct {
		name    string
		input   string
		want    string
		wantErr bool
	}{
		{name: "valid", input: "alice@example.com", want: "alice@example.com"},
		{name: "lower-cases and trims", input: "  Alice@Example.COM ", want: "alice@example.com"},
		{name: "empty", input: "   ", wantErr: true},
		{name: "missing domain", input: "alice@", wantErr: true},
		{name: "missing at sign", input: "alice.example.com", wantErr: true},
		{name: "display name form", input: "Alice <alice@example.com>", wantErr: true},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got, err := NormalizeEmail(tt.input)
			if tt.wantErr {
				assertValidationError(t, err, "email")
				return
			}
			if err != nil {
				t.Fatalf("unexpected error: %v", err)
			}
			if got != tt.want {
				t.Errorf("got %q, want %q", got, tt.want)
			}
		})
	}
}

func TestNormalizeName(t *testing.T) {
	if got, err := NormalizeName("  Alice  "); err != nil || got != "Alice" {
		t.Errorf("got (%q, %v), want (\"Alice\", nil)", got, err)
	}
	_, err := NormalizeName("   ")
	assertValidationError(t, err, "name")
	_, err = NormalizeName(strings.Repeat("a", 101))
	assertValidationError(t, err, "name")
}

func TestValidatePassword(t *testing.T) {
	if err := ValidatePassword("s3cret-pw"); err != nil {
		t.Errorf("unexpected error: %v", err)
	}
	for _, bad := range []string{"", "short", strings.Repeat("a", 73)} {
		assertValidationError(t, ValidatePassword(bad), "password")
	}
}

func TestNewUser(t *testing.T) {
	now := time.Date(2026, 1, 2, 3, 4, 5, 0, time.UTC)

	user, err := NewUser(" Alice ", "ALICE@example.com", "hash", now)
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	want := User{Name: "Alice", Email: "alice@example.com", PasswordHash: "hash", CreatedAt: now}
	if user != want {
		t.Errorf("got %+v, want %+v", user, want)
	}

	_, err = NewUser("", "alice@example.com", "hash", now)
	assertValidationError(t, err, "name")
	_, err = NewUser("Alice", "not-an-email", "hash", now)
	assertValidationError(t, err, "email")
}

func assertValidationError(t *testing.T, err error, field string) {
	t.Helper()
	var ve *ValidationError
	if !errors.As(err, &ve) {
		t.Fatalf("got error %v, want *ValidationError", err)
	}
	if ve.Field != field {
		t.Errorf("got field %q, want %q", ve.Field, field)
	}
}
