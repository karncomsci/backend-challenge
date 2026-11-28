package auth

import (
	"errors"
	"testing"
	"time"

	"github.com/golang-jwt/jwt/v5"
	"golang.org/x/crypto/bcrypt"

	"github.com/karncomsci/backend-challenge/internal/domain"
)

const testSecret = "test-secret"

var issuedAt = time.Date(2026, 1, 2, 3, 4, 5, 0, time.UTC)

// newTestProvider returns a provider whose clock the test controls.
func newTestProvider(secret string, clock *time.Time) *JWTProvider {
	p := NewJWTProvider(secret, 15*time.Minute)
	p.now = func() time.Time { return *clock }
	return p
}

func TestJWTProvider_IssueAndVerify(t *testing.T) {
	clock := issuedAt
	p := newTestProvider(testSecret, &clock)

	token, err := p.Issue("user-1")
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}

	clock = issuedAt.Add(14 * time.Minute)
	if id, err := p.Verify(token); err != nil || id != "user-1" {
		t.Errorf("before expiry: got (%q, %v), want (\"user-1\", nil)", id, err)
	}

	clock = issuedAt.Add(16 * time.Minute)
	if _, err := p.Verify(token); !errors.Is(err, domain.ErrInvalidToken) {
		t.Errorf("after expiry: got error %v, want ErrInvalidToken", err)
	}
}

func TestJWTProvider_VerifyRejects(t *testing.T) {
	clock := issuedAt
	p := newTestProvider(testSecret, &clock)

	sign := func(method jwt.SigningMethod, claims jwt.RegisteredClaims, key any) string {
		t.Helper()
		token, err := jwt.NewWithClaims(method, claims).SignedString(key)
		if err != nil {
			t.Fatalf("sign test token: %v", err)
		}
		return token
	}
	valid := jwt.RegisteredClaims{
		Subject:   "user-1",
		ExpiresAt: jwt.NewNumericDate(issuedAt.Add(time.Hour)),
	}
	otherSecret, _ := newTestProvider("another-secret", &clock).Issue("user-1")

	tests := []struct{ name, token string }{
		{"empty", ""},
		{"garbage", "not.a.jwt"},
		{"signed with another secret", otherSecret},
		{"unsigned (alg none)", sign(jwt.SigningMethodNone, valid, jwt.UnsafeAllowNoneSignatureType)},
		{"other HMAC algorithm", sign(jwt.SigningMethodHS512, valid, []byte(testSecret))},
		{"no expiry claim", sign(jwt.SigningMethodHS256, jwt.RegisteredClaims{Subject: "user-1"}, []byte(testSecret))},
		{"no subject claim", sign(jwt.SigningMethodHS256, jwt.RegisteredClaims{ExpiresAt: valid.ExpiresAt}, []byte(testSecret))},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			if id, err := p.Verify(tt.token); !errors.Is(err, domain.ErrInvalidToken) || id != "" {
				t.Errorf("got (%q, %v), want (\"\", ErrInvalidToken)", id, err)
			}
		})
	}
}

func TestBcryptHasher(t *testing.T) {
	h := BcryptHasher{cost: bcrypt.MinCost} // minimum cost keeps the test fast

	hash, err := h.Hash("s3cret-pw")
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if hash == "s3cret-pw" {
		t.Fatal("hash equals the plain-text password")
	}
	if err := h.Compare(hash, "s3cret-pw"); err != nil {
		t.Errorf("correct password rejected: %v", err)
	}
	if err := h.Compare(hash, "wrong-password"); err == nil {
		t.Error("wrong password accepted")
	}
}
