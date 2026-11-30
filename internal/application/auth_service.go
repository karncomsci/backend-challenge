package application

import (
	"context"
	"errors"

	"github.com/karncomsci/backend-challenge/internal/domain"
)

// AuthService implements Authentication and Access Token verification.
type AuthService struct {
	repo   UserRepository
	hasher PasswordHasher
	tokens TokenProvider
}

func NewAuthService(repo UserRepository, hasher PasswordHasher, tokens TokenProvider) *AuthService {
	return &AuthService{repo: repo, hasher: hasher, tokens: tokens}
}

// Authenticate checks the email and password and returns an Access Token.
// Any mismatch yields domain.ErrInvalidCredentials, without revealing whether
// the email exists.
func (s *AuthService) Authenticate(ctx context.Context, email, password string) (string, error) {
	email, err := domain.NormalizeEmail(email)
	if err != nil {
		return "", domain.ErrInvalidCredentials
	}
	// No User can have a password this long, and bcrypt refuses to hash one, so
	// hashing it below would return at once for an unknown email only. Answering
	// here, before the lookup, keeps the response time the same either way.
	if len(password) > domain.MaxPasswordBytes {
		return "", domain.ErrInvalidCredentials
	}
	user, err := s.repo.FindByEmail(ctx, email)
	if errors.Is(err, domain.ErrUserNotFound) {
		// Spend the same password-hashing time as a wrong password would, so the
		// response time does not reveal whether the email is registered.
		_, _ = s.hasher.Hash(password)
		return "", domain.ErrInvalidCredentials
	}
	if err != nil {
		return "", err
	}
	if err := s.hasher.Compare(user.PasswordHash, password); err != nil {
		return "", domain.ErrInvalidCredentials
	}
	return s.tokens.Issue(user.ID)
}

// VerifyToken returns the ID of the User an Access Token was issued to. It
// does not check that the User still exists: tokens are stateless and stay
// valid until they expire.
func (s *AuthService) VerifyToken(token string) (string, error) {
	return s.tokens.Verify(token)
}
