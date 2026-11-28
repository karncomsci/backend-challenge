// Package application holds the use cases of User Management and the ports
// (interfaces) they need from the outside world.
package application

import (
	"context"

	"github.com/karncomsci/backend-challenge/internal/domain"
)

// UserRepository persists Users.
//
// Implementations return domain.ErrUserNotFound when a User does not exist and
// domain.ErrEmailTaken when an email is already used by another User.
type UserRepository interface {
	// Create stores the User and returns it with its generated ID.
	Create(ctx context.Context, user domain.User) (domain.User, error)
	FindByID(ctx context.Context, id string) (domain.User, error)
	FindByEmail(ctx context.Context, email string) (domain.User, error)
	// List returns up to limit Users ordered oldest first, skipping offset.
	List(ctx context.Context, offset, limit int) ([]domain.User, error)
	Count(ctx context.Context) (int64, error)
	// Update applies the non-nil fields and returns the updated User.
	Update(ctx context.Context, id string, update UserUpdate) (domain.User, error)
	Delete(ctx context.Context, id string) error
}

// UserUpdate carries the fields of a User that may change. A nil field is left
// untouched.
type UserUpdate struct {
	Name  *string
	Email *string
}

// PasswordHasher hashes passwords and checks them against a stored hash.
type PasswordHasher interface {
	Hash(password string) (string, error)
	// Compare returns a non-nil error when the password does not match the hash.
	Compare(hash, password string) error
}

// TokenProvider issues and verifies Access Tokens.
type TokenProvider interface {
	Issue(userID string) (string, error)
	// Verify returns the ID of the User the token was issued to, or
	// domain.ErrInvalidToken.
	Verify(token string) (userID string, err error)
}
