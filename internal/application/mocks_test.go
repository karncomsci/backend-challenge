package application

import (
	"context"
	"errors"
	"strconv"

	"github.com/karncomsci/backend-challenge/internal/domain"
)

// mockUserRepository is an in-memory UserRepository. Set err to make every
// call fail, simulating a database outage.
type mockUserRepository struct {
	users  []domain.User
	nextID int
	err    error
}

func (m *mockUserRepository) Create(_ context.Context, user domain.User) (domain.User, error) {
	if m.err != nil {
		return domain.User{}, m.err
	}
	for _, u := range m.users {
		if u.Email == user.Email {
			return domain.User{}, domain.ErrEmailTaken
		}
	}
	m.nextID++
	user.ID = strconv.Itoa(m.nextID)
	m.users = append(m.users, user)
	return user, nil
}

func (m *mockUserRepository) FindByID(_ context.Context, id string) (domain.User, error) {
	if m.err != nil {
		return domain.User{}, m.err
	}
	for _, u := range m.users {
		if u.ID == id {
			return u, nil
		}
	}
	return domain.User{}, domain.ErrUserNotFound
}

func (m *mockUserRepository) FindByEmail(_ context.Context, email string) (domain.User, error) {
	if m.err != nil {
		return domain.User{}, m.err
	}
	for _, u := range m.users {
		if u.Email == email {
			return u, nil
		}
	}
	return domain.User{}, domain.ErrUserNotFound
}

func (m *mockUserRepository) List(_ context.Context, offset, limit int) ([]domain.User, error) {
	if m.err != nil {
		return nil, m.err
	}
	if offset >= len(m.users) {
		return []domain.User{}, nil
	}
	end := min(offset+limit, len(m.users))
	return m.users[offset:end], nil
}

func (m *mockUserRepository) Count(_ context.Context) (int64, error) {
	if m.err != nil {
		return 0, m.err
	}
	return int64(len(m.users)), nil
}

func (m *mockUserRepository) Update(_ context.Context, id string, update UserUpdate) (domain.User, error) {
	if m.err != nil {
		return domain.User{}, m.err
	}
	for i := range m.users {
		if m.users[i].ID != id {
			continue
		}
		if update.Email != nil {
			for _, other := range m.users {
				if other.ID != id && other.Email == *update.Email {
					return domain.User{}, domain.ErrEmailTaken
				}
			}
			m.users[i].Email = *update.Email
		}
		if update.Name != nil {
			m.users[i].Name = *update.Name
		}
		return m.users[i], nil
	}
	return domain.User{}, domain.ErrUserNotFound
}

func (m *mockUserRepository) Delete(_ context.Context, id string) error {
	if m.err != nil {
		return m.err
	}
	for i, u := range m.users {
		if u.ID == id {
			m.users = append(m.users[:i], m.users[i+1:]...)
			return nil
		}
	}
	return domain.ErrUserNotFound
}

// mockHasher "hashes" by prefixing, so tests can tell a hash from plain text.
type mockHasher struct{}

func (mockHasher) Hash(password string) (string, error) {
	return "hashed:" + password, nil
}

func (mockHasher) Compare(hash, password string) error {
	if hash != "hashed:"+password {
		return errors.New("password mismatch")
	}
	return nil
}

// mockTokenProvider issues "token-for-<userID>".
type mockTokenProvider struct{}

func (mockTokenProvider) Issue(userID string) (string, error) {
	return "token-for-" + userID, nil
}

func (mockTokenProvider) Verify(token string) (string, error) {
	const prefix = "token-for-"
	if len(token) <= len(prefix) || token[:len(prefix)] != prefix {
		return "", domain.ErrInvalidToken
	}
	return token[len(prefix):], nil
}
