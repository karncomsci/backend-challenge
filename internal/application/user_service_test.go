package application

import (
	"context"
	"errors"
	"fmt"
	"math"
	"testing"
	"time"

	"github.com/karncomsci/backend-challenge/internal/domain"
)

var fixedTime = time.Date(2026, 1, 2, 3, 4, 5, 0, time.UTC)

func newTestUserService(repo *mockUserRepository) *UserService {
	s := NewUserService(repo, mockHasher{})
	s.now = func() time.Time { return fixedTime }
	return s
}

func validInput() CreateUserInput {
	return CreateUserInput{Name: "Alice", Email: "alice@example.com", Password: "s3cret-pw"}
}

func TestUserService_Create(t *testing.T) {
	ctx := context.Background()

	t.Run("stores a normalized user with a hashed password", func(t *testing.T) {
		repo := &mockUserRepository{}
		s := newTestUserService(repo)

		user, err := s.Create(ctx, CreateUserInput{Name: " Alice ", Email: "ALICE@Example.com", Password: "s3cret-pw"})
		if err != nil {
			t.Fatalf("unexpected error: %v", err)
		}
		want := domain.User{
			ID:           "1",
			Name:         "Alice",
			Email:        "alice@example.com",
			PasswordHash: "hashed:s3cret-pw",
			CreatedAt:    fixedTime,
		}
		if user != want {
			t.Errorf("got %+v, want %+v", user, want)
		}
		if len(repo.users) != 1 || repo.users[0] != want {
			t.Errorf("repository holds %+v, want [%+v]", repo.users, want)
		}
	})

	t.Run("rejects an email that differs only by case", func(t *testing.T) {
		s := newTestUserService(&mockUserRepository{})
		if _, err := s.Create(ctx, validInput()); err != nil {
			t.Fatalf("unexpected error: %v", err)
		}
		in := validInput()
		in.Email = "Alice@EXAMPLE.com"
		if _, err := s.Create(ctx, in); !errors.Is(err, domain.ErrEmailTaken) {
			t.Errorf("got error %v, want ErrEmailTaken", err)
		}
	})

	t.Run("rejects invalid input without touching the repository", func(t *testing.T) {
		tests := []struct {
			field  string
			mutate func(*CreateUserInput)
		}{
			{"name", func(in *CreateUserInput) { in.Name = "" }},
			{"email", func(in *CreateUserInput) { in.Email = "nope" }},
			{"password", func(in *CreateUserInput) { in.Password = "short" }},
		}
		for _, tt := range tests {
			repo := &mockUserRepository{}
			in := validInput()
			tt.mutate(&in)
			_, err := newTestUserService(repo).Create(ctx, in)
			assertValidationField(t, err, tt.field)
			if len(repo.users) != 0 {
				t.Errorf("%s: user was stored despite invalid input", tt.field)
			}
		}
	})

	t.Run("propagates repository failures", func(t *testing.T) {
		boom := errors.New("database down")
		s := newTestUserService(&mockUserRepository{err: boom})
		if _, err := s.Create(ctx, validInput()); !errors.Is(err, boom) {
			t.Errorf("got error %v, want %v", err, boom)
		}
	})
}

func TestUserService_Get(t *testing.T) {
	ctx := context.Background()
	s := newTestUserService(&mockUserRepository{})
	created, _ := s.Create(ctx, validInput())

	got, err := s.Get(ctx, created.ID)
	if err != nil || got != created {
		t.Errorf("got (%+v, %v), want (%+v, nil)", got, err, created)
	}
	if _, err := s.Get(ctx, "missing"); !errors.Is(err, domain.ErrUserNotFound) {
		t.Errorf("got error %v, want ErrUserNotFound", err)
	}
}

func TestUserService_List(t *testing.T) {
	ctx := context.Background()
	s := newTestUserService(&mockUserRepository{})
	for i := 1; i <= 5; i++ {
		in := validInput()
		in.Email = fmt.Sprintf("user%d@example.com", i)
		if _, err := s.Create(ctx, in); err != nil {
			t.Fatalf("unexpected error: %v", err)
		}
	}

	t.Run("returns the requested page and the total", func(t *testing.T) {
		page, err := s.List(ctx, 2, 2)
		if err != nil {
			t.Fatalf("unexpected error: %v", err)
		}
		if page.Page != 2 || page.Limit != 2 || page.Total != 5 {
			t.Errorf("got page=%d limit=%d total=%d, want 2, 2, 5", page.Page, page.Limit, page.Total)
		}
		if len(page.Users) != 2 || page.Users[0].Email != "user3@example.com" || page.Users[1].Email != "user4@example.com" {
			t.Errorf("got users %+v, want user3 and user4", page.Users)
		}
	})

	t.Run("returns an empty page past the end", func(t *testing.T) {
		page, err := s.List(ctx, 4, 2)
		if err != nil {
			t.Fatalf("unexpected error: %v", err)
		}
		if len(page.Users) != 0 || page.Total != 5 {
			t.Errorf("got %d users and total %d, want 0 and 5", len(page.Users), page.Total)
		}
	})

	t.Run("rejects out-of-range paging", func(t *testing.T) {
		tests := []struct {
			page, limit int
			field       string
		}{
			{0, 20, "page"},
			{-1, 20, "page"},
			{1, 0, "limit"},
			{1, -1, "limit"},
			{math.MaxInt, 2, "page"}, // offset would overflow
		}
		for _, tt := range tests {
			_, err := s.List(ctx, tt.page, tt.limit)
			assertValidationField(t, err, tt.field)
		}
	})

	t.Run("accepts a limit above 100", func(t *testing.T) {
		page, err := s.List(ctx, 1, 1000)
		if err != nil {
			t.Fatalf("unexpected error: %v", err)
		}
		if page.Limit != 1000 || len(page.Users) != 5 {
			t.Errorf("got limit %d and %d users, want 1000 and 5", page.Limit, len(page.Users))
		}
	})
}

func TestUserService_Update(t *testing.T) {
	ctx := context.Background()

	setup := func(t *testing.T) (*UserService, domain.User) {
		t.Helper()
		s := newTestUserService(&mockUserRepository{})
		user, err := s.Create(ctx, validInput())
		if err != nil {
			t.Fatalf("unexpected error: %v", err)
		}
		return s, user
	}

	t.Run("updates only the name", func(t *testing.T) {
		s, user := setup(t)
		got, err := s.Update(ctx, user.ID, UserUpdate{Name: new(" Alicia ")})
		if err != nil {
			t.Fatalf("unexpected error: %v", err)
		}
		if got.Name != "Alicia" || got.Email != user.Email {
			t.Errorf("got name=%q email=%q, want Alicia and unchanged email", got.Name, got.Email)
		}
	})

	t.Run("updates and normalizes the email", func(t *testing.T) {
		s, user := setup(t)
		got, err := s.Update(ctx, user.ID, UserUpdate{Email: new("NEW@Example.com")})
		if err != nil {
			t.Fatalf("unexpected error: %v", err)
		}
		if got.Email != "new@example.com" || got.Name != user.Name {
			t.Errorf("got name=%q email=%q, want unchanged name and new@example.com", got.Name, got.Email)
		}
	})

	t.Run("rejects an email used by another user", func(t *testing.T) {
		s, user := setup(t)
		other := validInput()
		other.Email = "bob@example.com"
		if _, err := s.Create(ctx, other); err != nil {
			t.Fatalf("unexpected error: %v", err)
		}
		_, err := s.Update(ctx, user.ID, UserUpdate{Email: new("bob@example.com")})
		if !errors.Is(err, domain.ErrEmailTaken) {
			t.Errorf("got error %v, want ErrEmailTaken", err)
		}
	})

	t.Run("rejects an empty update and invalid fields", func(t *testing.T) {
		s, user := setup(t)
		_, err := s.Update(ctx, user.ID, UserUpdate{})
		assertValidationField(t, err, "name or email")
		_, err = s.Update(ctx, user.ID, UserUpdate{Name: new("  ")})
		assertValidationField(t, err, "name")
		_, err = s.Update(ctx, user.ID, UserUpdate{Email: new("nope")})
		assertValidationField(t, err, "email")
	})

	t.Run("reports a missing user", func(t *testing.T) {
		s, _ := setup(t)
		_, err := s.Update(ctx, "missing", UserUpdate{Name: new("X")})
		if !errors.Is(err, domain.ErrUserNotFound) {
			t.Errorf("got error %v, want ErrUserNotFound", err)
		}
	})
}

func TestUserService_DeleteAndCount(t *testing.T) {
	ctx := context.Background()
	s := newTestUserService(&mockUserRepository{})
	user, _ := s.Create(ctx, validInput())

	if n, err := s.Count(ctx); err != nil || n != 1 {
		t.Errorf("got count (%d, %v), want (1, nil)", n, err)
	}
	if err := s.Delete(ctx, user.ID); err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if n, _ := s.Count(ctx); n != 0 {
		t.Errorf("got count %d after delete, want 0", n)
	}
	if err := s.Delete(ctx, user.ID); !errors.Is(err, domain.ErrUserNotFound) {
		t.Errorf("got error %v, want ErrUserNotFound", err)
	}
}

func assertValidationField(t *testing.T, err error, field string) {
	t.Helper()
	var ve *domain.ValidationError
	if !errors.As(err, &ve) {
		t.Fatalf("got error %v, want *domain.ValidationError for %q", err, field)
	}
	if ve.Field != field {
		t.Errorf("got field %q, want %q", ve.Field, field)
	}
}
