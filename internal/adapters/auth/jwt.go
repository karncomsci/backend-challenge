// Package auth implements the application's PasswordHasher and TokenProvider
// ports with bcrypt and HS256-signed JWTs.
package auth

import (
	"time"

	"github.com/golang-jwt/jwt/v5"

	"github.com/karncomsci/backend-challenge/internal/application"
	"github.com/karncomsci/backend-challenge/internal/domain"
)

// JWTProvider issues and verifies Access Tokens as JWTs signed with HS256.
// The User ID is carried in the "sub" claim.
type JWTProvider struct {
	secret []byte
	ttl    time.Duration
	now    func() time.Time
}

var _ application.TokenProvider = (*JWTProvider)(nil)

func NewJWTProvider(secret string, ttl time.Duration) *JWTProvider {
	return &JWTProvider{secret: []byte(secret), ttl: ttl, now: time.Now}
}

func (p *JWTProvider) Issue(userID string) (string, error) {
	now := p.now()
	claims := jwt.RegisteredClaims{
		Subject:   userID,
		IssuedAt:  jwt.NewNumericDate(now),
		ExpiresAt: jwt.NewNumericDate(now.Add(p.ttl)),
	}
	return jwt.NewWithClaims(jwt.SigningMethodHS256, claims).SignedString(p.secret)
}

// Verify accepts only HS256 tokens that carry an unexpired "exp" claim.
// Pinning the method blocks tokens signed with "none" or another algorithm.
func (p *JWTProvider) Verify(token string) (string, error) {
	var claims jwt.RegisteredClaims
	_, err := jwt.ParseWithClaims(
		token,
		&claims,
		func(*jwt.Token) (any, error) { return p.secret, nil },
		jwt.WithValidMethods([]string{jwt.SigningMethodHS256.Alg()}),
		jwt.WithExpirationRequired(),
		jwt.WithTimeFunc(p.now),
	)
	if err != nil || claims.Subject == "" {
		return "", domain.ErrInvalidToken
	}
	return claims.Subject, nil
}
