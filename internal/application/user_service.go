package application

import (
	"context"
	"math"
	"time"

	"github.com/karncomsci/backend-challenge/internal/domain"
)

// Pagination defaults for listing Users. There is no upper bound on the limit.
const (
	DefaultPage  = 1
	DefaultLimit = 20
)

// UserService implements the User use cases.
type UserService struct {
	repo   UserRepository
	hasher PasswordHasher
	now    func() time.Time
}

func NewUserService(repo UserRepository, hasher PasswordHasher) *UserService {
	return &UserService{repo: repo, hasher: hasher, now: time.Now}
}

// CreateUserInput is the raw input for Registration and User Creation.
type CreateUserInput struct {
	Name     string
	Email    string
	Password string
}

// Create validates the input, hashes the password, and stores a new User.
// Registration and User Creation both go through it.
func (s *UserService) Create(ctx context.Context, in CreateUserInput) (domain.User, error) {
	if err := domain.ValidatePassword(in.Password); err != nil {
		return domain.User{}, err
	}
	// Validate name and email before paying for the password hash.
	user, err := domain.NewUser(in.Name, in.Email, "", s.now().UTC())
	if err != nil {
		return domain.User{}, err
	}
	hash, err := s.hasher.Hash(in.Password)
	if err != nil {
		return domain.User{}, err
	}
	user.PasswordHash = hash
	return s.repo.Create(ctx, user)
}

func (s *UserService) Get(ctx context.Context, id string) (domain.User, error) {
	return s.repo.FindByID(ctx, id)
}

// UserPage is one page of Users plus the total number of Users.
type UserPage struct {
	Users []domain.User
	Page  int
	Limit int
	Total int64
}

// List returns the requested page of Users, oldest first.
func (s *UserService) List(ctx context.Context, page, limit int) (UserPage, error) {
	if page < 1 {
		return UserPage{}, &domain.ValidationError{Field: "page", Message: "must be at least 1"}
	}
	// A limit of 0 would mean "no limit" to MongoDB, so it is rejected.
	if limit < 1 {
		return UserPage{}, &domain.ValidationError{Field: "limit", Message: "must be at least 1"}
	}
	// Without an upper bound on limit, (page-1)*limit can overflow into a
	// negative offset, which the database would reject as a server error.
	if page-1 > math.MaxInt/limit {
		return UserPage{}, &domain.ValidationError{Field: "page", Message: "is too large for this limit"}
	}
	total, err := s.repo.Count(ctx)
	if err != nil {
		return UserPage{}, err
	}
	users, err := s.repo.List(ctx, (page-1)*limit, limit)
	if err != nil {
		return UserPage{}, err
	}
	return UserPage{Users: users, Page: page, Limit: limit, Total: total}, nil
}

// Update changes a User's name, email, or both.
func (s *UserService) Update(ctx context.Context, id string, in UserUpdate) (domain.User, error) {
	if in.Name == nil && in.Email == nil {
		return domain.User{}, &domain.ValidationError{Field: "name or email", Message: "is required"}
	}
	var update UserUpdate
	if in.Name != nil {
		name, err := domain.NormalizeName(*in.Name)
		if err != nil {
			return domain.User{}, err
		}
		update.Name = &name
	}
	if in.Email != nil {
		email, err := domain.NormalizeEmail(*in.Email)
		if err != nil {
			return domain.User{}, err
		}
		update.Email = &email
	}
	return s.repo.Update(ctx, id, update)
}

func (s *UserService) Delete(ctx context.Context, id string) error {
	return s.repo.Delete(ctx, id)
}

// Count returns the total number of Users.
func (s *UserService) Count(ctx context.Context) (int64, error) {
	return s.repo.Count(ctx)
}
