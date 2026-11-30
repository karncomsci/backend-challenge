package application

import (
	"context"
	"errors"
	"strings"
	"testing"

	"github.com/karncomsci/backend-challenge/internal/domain"
)

func TestAuthService_Authenticate(t *testing.T) {
	ctx := context.Background()
	repo := &mockUserRepository{}
	user, err := newTestUserService(repo).Create(ctx, validInput())
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	auth := NewAuthService(repo, mockHasher{}, mockTokenProvider{})

	t.Run("issues a token for correct credentials", func(t *testing.T) {
		token, err := auth.Authenticate(ctx, " ALICE@example.com ", "s3cret-pw")
		if err != nil {
			t.Fatalf("unexpected error: %v", err)
		}
		if want := "token-for-" + user.ID; token != want {
			t.Errorf("got token %q, want %q", token, want)
		}
	})

	t.Run("gives the same error for every kind of mismatch", func(t *testing.T) {
		tests := []struct{ name, email, password string }{
			{"wrong password", "alice@example.com", "wrong-password"},
			{"unknown email", "nobody@example.com", "s3cret-pw"},
			{"malformed email", "not-an-email", "s3cret-pw"},
			{"empty input", "", ""},
		}
		for _, tt := range tests {
			token, err := auth.Authenticate(ctx, tt.email, tt.password)
			if !errors.Is(err, domain.ErrInvalidCredentials) || token != "" {
				t.Errorf("%s: got (%q, %v), want (\"\", ErrInvalidCredentials)", tt.name, token, err)
			}
		}
	})

	t.Run("hashes the password even when the email is unknown", func(t *testing.T) {
		// Without this, an unknown email answers faster than a wrong password,
		// and the response time reveals which emails are registered.
		hasher := &countingHasher{}
		timed := NewAuthService(repo, hasher, mockTokenProvider{})
		if _, err := timed.Authenticate(ctx, "nobody@example.com", "s3cret-pw"); !errors.Is(err, domain.ErrInvalidCredentials) {
			t.Fatalf("got error %v, want ErrInvalidCredentials", err)
		}
		if hasher.calls != 1 {
			t.Errorf("got %d hashing calls, want 1", hasher.calls)
		}
	})

	t.Run("rejects an over-long password without hashing, whether or not the email exists", func(t *testing.T) {
		// bcrypt refuses passwords over 72 bytes immediately, so hashing one for
		// an unknown email would not take the time a real comparison takes.
		tooLong := strings.Repeat("a", domain.MaxPasswordBytes+1)
		for _, email := range []string{"alice@example.com", "nobody@example.com"} {
			hasher := &countingHasher{}
			timed := NewAuthService(repo, hasher, mockTokenProvider{})
			if _, err := timed.Authenticate(ctx, email, tooLong); !errors.Is(err, domain.ErrInvalidCredentials) {
				t.Errorf("%s: got error %v, want ErrInvalidCredentials", email, err)
			}
			if hasher.calls != 0 {
				t.Errorf("%s: got %d hashing calls, want 0", email, hasher.calls)
			}
		}
	})

	t.Run("propagates repository failures instead of hiding them", func(t *testing.T) {
		boom := errors.New("database down")
		broken := NewAuthService(&mockUserRepository{err: boom}, mockHasher{}, mockTokenProvider{})
		if _, err := broken.Authenticate(ctx, "alice@example.com", "s3cret-pw"); !errors.Is(err, boom) {
			t.Errorf("got error %v, want %v", err, boom)
		}
	})
}

// countingHasher counts calls to Hash and Compare, the two calls that cost
// bcrypt time in production.
type countingHasher struct {
	mockHasher
	calls int
}

func (h *countingHasher) Hash(password string) (string, error) {
	h.calls++
	return h.mockHasher.Hash(password)
}

func (h *countingHasher) Compare(hash, password string) error {
	h.calls++
	return h.mockHasher.Compare(hash, password)
}

func TestAuthService_VerifyToken(t *testing.T) {
	auth := NewAuthService(&mockUserRepository{}, mockHasher{}, mockTokenProvider{})

	if id, err := auth.VerifyToken("token-for-42"); err != nil || id != "42" {
		t.Errorf("got (%q, %v), want (\"42\", nil)", id, err)
	}
	if _, err := auth.VerifyToken("garbage"); !errors.Is(err, domain.ErrInvalidToken) {
		t.Errorf("got error %v, want ErrInvalidToken", err)
	}
}
