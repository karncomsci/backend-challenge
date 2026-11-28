package mongo

import (
	"context"
	"errors"
	"os"
	"testing"
	"time"

	"go.mongodb.org/mongo-driver/v2/bson"
	mongodriver "go.mongodb.org/mongo-driver/v2/mongo"
	"go.mongodb.org/mongo-driver/v2/mongo/options"

	"github.com/karncomsci/backend-challenge/internal/application"
	"github.com/karncomsci/backend-challenge/internal/domain"
)

// These are integration tests: they run the repository against a real
// MongoDB, because what they check (the unique index, duplicate-key errors,
// ObjectID parsing, date precision, sort order) only exists in the database.
//
// They are skipped unless MONGO_TEST_URI is set, so `go test ./...` still
// needs no database. See "Tests" in README.md for how to run them.
const testURIEnv = "MONGO_TEST_URI"

// newTestRepository returns a repository on a fresh database that is dropped
// when the test ends, so tests never see each other's data.
func newTestRepository(t *testing.T) *UserRepository {
	t.Helper()
	uri := os.Getenv(testURIEnv)
	if uri == "" {
		t.Skipf("set %s to run MongoDB integration tests", testURIEnv)
	}

	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	client, err := mongodriver.Connect(options.Client().ApplyURI(uri))
	if err != nil {
		t.Fatalf("connect: %v", err)
	}
	if err := client.Ping(ctx, nil); err != nil {
		t.Fatalf("ping %s: %v", uri, err)
	}

	db := client.Database("test_" + bson.NewObjectID().Hex())
	t.Cleanup(func() {
		ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
		defer cancel()
		_ = db.Drop(ctx)
		_ = client.Disconnect(ctx)
	})

	repo, err := NewUserRepository(ctx, db)
	if err != nil {
		t.Fatalf("new repository: %v", err)
	}
	return repo
}

var createdAt = time.Date(2026, 1, 2, 3, 4, 5, 123456789, time.UTC)

func newUser(name, email string) domain.User {
	return domain.User{Name: name, Email: email, PasswordHash: "hash-of-" + name, CreatedAt: createdAt}
}

func mustCreate(t *testing.T, repo *UserRepository, user domain.User) domain.User {
	t.Helper()
	created, err := repo.Create(context.Background(), user)
	if err != nil {
		t.Fatalf("create %s: %v", user.Email, err)
	}
	return created
}

func assertErr(t *testing.T, got, want error) {
	t.Helper()
	if !errors.Is(got, want) {
		t.Errorf("got error %v, want %v", got, want)
	}
}

func TestUserRepository_Create(t *testing.T) {
	repo := newTestRepository(t)
	ctx := context.Background()

	created := mustCreate(t, repo, newUser("Alice", "alice@example.com"))

	t.Run("generates an ObjectID and keeps every field", func(t *testing.T) {
		if _, err := bson.ObjectIDFromHex(created.ID); err != nil {
			t.Errorf("ID %q is not an ObjectID: %v", created.ID, err)
		}
		if created.Name != "Alice" || created.Email != "alice@example.com" || created.PasswordHash != "hash-of-Alice" {
			t.Errorf("unexpected user: %+v", created)
		}
	})

	t.Run("returns the same CreatedAt that a later read returns", func(t *testing.T) {
		want := createdAt.Truncate(time.Millisecond)
		if !created.CreatedAt.Equal(want) {
			t.Errorf("created: got %v, want %v", created.CreatedAt, want)
		}
		found, err := repo.FindByID(ctx, created.ID)
		if err != nil {
			t.Fatalf("find: %v", err)
		}
		if found != created {
			t.Errorf("read back %+v, want %+v", found, created)
		}
	})

	t.Run("rejects a duplicate email through the unique index", func(t *testing.T) {
		_, err := repo.Create(ctx, newUser("Other", "alice@example.com"))
		assertErr(t, err, domain.ErrEmailTaken)
	})
}

func TestUserRepository_Find(t *testing.T) {
	repo := newTestRepository(t)
	ctx := context.Background()
	alice := mustCreate(t, repo, newUser("Alice", "alice@example.com"))

	t.Run("by ID", func(t *testing.T) {
		got, err := repo.FindByID(ctx, alice.ID)
		if err != nil || got != alice {
			t.Errorf("got (%+v, %v), want %+v", got, err, alice)
		}
	})

	t.Run("by email", func(t *testing.T) {
		got, err := repo.FindByEmail(ctx, "alice@example.com")
		if err != nil || got != alice {
			t.Errorf("got (%+v, %v), want %+v", got, err, alice)
		}
	})

	t.Run("reports a missing user as not found", func(t *testing.T) {
		_, err := repo.FindByID(ctx, bson.NewObjectID().Hex())
		assertErr(t, err, domain.ErrUserNotFound)
		_, err = repo.FindByEmail(ctx, "nobody@example.com")
		assertErr(t, err, domain.ErrUserNotFound)
	})

	t.Run("treats a malformed ID as not found", func(t *testing.T) {
		_, err := repo.FindByID(ctx, "not-an-object-id")
		assertErr(t, err, domain.ErrUserNotFound)
	})
}

func TestUserRepository_ListAndCount(t *testing.T) {
	repo := newTestRepository(t)
	ctx := context.Background()

	emails := []string{"u1@example.com", "u2@example.com", "u3@example.com", "u4@example.com", "u5@example.com"}
	for _, e := range emails {
		mustCreate(t, repo, newUser("User", e))
	}

	n, err := repo.Count(ctx)
	if err != nil || n != int64(len(emails)) {
		t.Fatalf("count: got (%d, %v), want %d", n, err, len(emails))
	}

	tests := []struct {
		name          string
		offset, limit int
		want          []string
	}{
		{"first page, oldest first", 0, 2, emails[0:2]},
		{"middle page", 2, 2, emails[2:4]},
		{"last, partial page", 4, 2, emails[4:]},
		{"past the end", 10, 2, nil},
		{"limit larger than the collection", 0, 1000, emails},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			users, err := repo.List(ctx, tt.offset, tt.limit)
			if err != nil {
				t.Fatalf("list: %v", err)
			}
			if len(users) != len(tt.want) {
				t.Fatalf("got %d users, want %d", len(users), len(tt.want))
			}
			for i, u := range users {
				if u.Email != tt.want[i] {
					t.Errorf("user %d: got %s, want %s", i, u.Email, tt.want[i])
				}
			}
		})
	}
}

func TestUserRepository_Update(t *testing.T) {
	repo := newTestRepository(t)
	ctx := context.Background()
	alice := mustCreate(t, repo, newUser("Alice", "alice@example.com"))
	mustCreate(t, repo, newUser("Bob", "bob@example.com"))

	t.Run("changes only the given fields and returns the updated user", func(t *testing.T) {
		got, err := repo.Update(ctx, alice.ID, application.UserUpdate{Name: new("Alicia")})
		if err != nil {
			t.Fatalf("update: %v", err)
		}
		if got.Name != "Alicia" || got.Email != alice.Email || got.PasswordHash != alice.PasswordHash || !got.CreatedAt.Equal(alice.CreatedAt) {
			t.Errorf("unexpected user: %+v", got)
		}

		got, err = repo.Update(ctx, alice.ID, application.UserUpdate{Email: new("alicia@example.com")})
		if err != nil {
			t.Fatalf("update: %v", err)
		}
		if got.Name != "Alicia" || got.Email != "alicia@example.com" {
			t.Errorf("unexpected user: %+v", got)
		}
		stored, _ := repo.FindByEmail(ctx, "alicia@example.com")
		if stored != got {
			t.Errorf("stored %+v, want %+v", stored, got)
		}
	})

	t.Run("rejects an email another user has", func(t *testing.T) {
		_, err := repo.Update(ctx, alice.ID, application.UserUpdate{Email: new("bob@example.com")})
		assertErr(t, err, domain.ErrEmailTaken)
	})

	t.Run("with no fields returns the user unchanged", func(t *testing.T) {
		before, _ := repo.FindByID(ctx, alice.ID)
		got, err := repo.Update(ctx, alice.ID, application.UserUpdate{})
		if err != nil || got != before {
			t.Errorf("got (%+v, %v), want %+v", got, err, before)
		}
	})

	t.Run("reports a missing or malformed ID as not found", func(t *testing.T) {
		_, err := repo.Update(ctx, bson.NewObjectID().Hex(), application.UserUpdate{Name: new("X")})
		assertErr(t, err, domain.ErrUserNotFound)
		_, err = repo.Update(ctx, "bad-id", application.UserUpdate{Name: new("X")})
		assertErr(t, err, domain.ErrUserNotFound)
	})
}

func TestUserRepository_Delete(t *testing.T) {
	repo := newTestRepository(t)
	ctx := context.Background()
	alice := mustCreate(t, repo, newUser("Alice", "alice@example.com"))

	if err := repo.Delete(ctx, alice.ID); err != nil {
		t.Fatalf("delete: %v", err)
	}
	_, err := repo.FindByID(ctx, alice.ID)
	assertErr(t, err, domain.ErrUserNotFound)

	t.Run("deleting again reports not found", func(t *testing.T) {
		assertErr(t, repo.Delete(ctx, alice.ID), domain.ErrUserNotFound)
	})

	t.Run("a malformed ID reports not found", func(t *testing.T) {
		assertErr(t, repo.Delete(ctx, "bad-id"), domain.ErrUserNotFound)
	})

	t.Run("frees the email for a new user", func(t *testing.T) {
		if _, err := repo.Create(ctx, newUser("Alice again", "alice@example.com")); err != nil {
			t.Errorf("create after delete: %v", err)
		}
	})
}
