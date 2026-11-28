package grpc

import (
	"bytes"
	"context"
	"errors"
	"io"
	"log/slog"
	"net"
	"strings"
	"sync"
	"testing"
	"time"

	grpclib "google.golang.org/grpc"
	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/credentials/insecure"
	"google.golang.org/grpc/metadata"
	"google.golang.org/grpc/status"
	"google.golang.org/grpc/test/bufconn"

	userv1 "github.com/karncomsci/backend-challenge/gen/user/v1"
	"github.com/karncomsci/backend-challenge/internal/application"
	"github.com/karncomsci/backend-challenge/internal/domain"
)

const validToken = "valid-token"

var alice = domain.User{
	ID:           "64b7f0c2a1b2c3d4e5f60718",
	Name:         "Alice",
	Email:        "alice@example.com",
	PasswordHash: "super-secret-hash",
	CreatedAt:    time.Date(2026, 1, 2, 3, 4, 5, 0, time.UTC),
}

type mockUserService struct {
	user      domain.User
	err       error
	gotCreate application.CreateUserInput
	gotID     string
	calls     int
}

func (m *mockUserService) Create(_ context.Context, in application.CreateUserInput) (domain.User, error) {
	m.calls++
	m.gotCreate = in
	return m.user, m.err
}

func (m *mockUserService) Get(_ context.Context, id string) (domain.User, error) {
	m.calls++
	m.gotID = id
	return m.user, m.err
}

type mockVerifier struct{}

func (mockVerifier) VerifyToken(token string) (string, error) {
	if token != validToken {
		return "", domain.ErrInvalidToken
	}
	return alice.ID, nil
}

// newTestClient serves the gRPC server on an in-memory connection and
// returns a client connected to it.
func newTestClient(t *testing.T, users *mockUserService) userv1.UserServiceClient {
	t.Helper()
	return newTestClientLoggingTo(t, users, io.Discard)
}

func newTestClientLoggingTo(t *testing.T, users *mockUserService, logs io.Writer) userv1.UserServiceClient {
	t.Helper()
	listener := bufconn.Listen(1 << 20)
	server := NewServer(users, mockVerifier{}, slog.New(slog.NewTextHandler(logs, nil)))
	go func() { _ = server.Serve(listener) }()
	t.Cleanup(server.Stop)

	conn, err := grpclib.NewClient("passthrough:///bufnet",
		grpclib.WithContextDialer(func(ctx context.Context, _ string) (net.Conn, error) {
			return listener.DialContext(ctx)
		}),
		grpclib.WithTransportCredentials(insecure.NewCredentials()),
	)
	if err != nil {
		t.Fatalf("create client: %v", err)
	}
	t.Cleanup(func() { _ = conn.Close() })
	return userv1.NewUserServiceClient(conn)
}

func withAuth(header string) context.Context {
	return metadata.AppendToOutgoingContext(context.Background(), "authorization", header)
}

func assertCode(t *testing.T, err error, want codes.Code) {
	t.Helper()
	if got := status.Code(err); got != want {
		t.Fatalf("got code %v (%v), want %v", got, err, want)
	}
}

func TestCallsRequireToken(t *testing.T) {
	contexts := map[string]context.Context{
		"no metadata":   context.Background(),
		"wrong scheme":  withAuth("Basic " + validToken),
		"token only":    withAuth(validToken),
		"invalid token": withAuth("Bearer forged"),
		"empty token":   withAuth("Bearer "),
	}
	for name, ctx := range contexts {
		users := &mockUserService{user: alice}
		client := newTestClient(t, users)

		_, err := client.GetUser(ctx, &userv1.GetUserRequest{Id: alice.ID})
		if status.Code(err) != codes.Unauthenticated {
			t.Errorf("GetUser with %s: got %v, want Unauthenticated", name, err)
		}
		_, err = client.CreateUser(ctx, &userv1.CreateUserRequest{Name: "A", Email: "a@example.com", Password: "s3cret-pw"})
		if status.Code(err) != codes.Unauthenticated {
			t.Errorf("CreateUser with %s: got %v, want Unauthenticated", name, err)
		}
		if users.calls != 0 {
			t.Errorf("%s: service was called without a valid token", name)
		}
	}
}

func TestCreateUser(t *testing.T) {
	users := &mockUserService{user: alice}
	client := newTestClient(t, users)

	resp, err := client.CreateUser(withAuth("Bearer "+validToken), &userv1.CreateUserRequest{
		Name: "Alice", Email: "alice@example.com", Password: "s3cret-pw",
	})
	assertCode(t, err, codes.OK)

	want := application.CreateUserInput{Name: "Alice", Email: "alice@example.com", Password: "s3cret-pw"}
	if users.gotCreate != want {
		t.Errorf("service got %+v, want %+v", users.gotCreate, want)
	}
	got := resp.GetUser()
	if got.GetId() != alice.ID || got.GetName() != alice.Name || got.GetEmail() != alice.Email ||
		!got.GetCreatedAt().AsTime().Equal(alice.CreatedAt) {
		t.Errorf("unexpected user: %v", got)
	}
}

func TestGetUser(t *testing.T) {
	users := &mockUserService{user: alice}
	client := newTestClient(t, users)

	resp, err := client.GetUser(withAuth("bearer "+validToken), &userv1.GetUserRequest{Id: alice.ID})
	assertCode(t, err, codes.OK)
	if users.gotID != alice.ID || resp.GetUser().GetEmail() != alice.Email {
		t.Errorf("got id %q and user %v", users.gotID, resp.GetUser())
	}
}

// syncBuffer is a bytes.Buffer that is safe to write from the server
// goroutine and read from the test.
type syncBuffer struct {
	mu  sync.Mutex
	buf bytes.Buffer
}

func (b *syncBuffer) Write(p []byte) (int, error) {
	b.mu.Lock()
	defer b.mu.Unlock()
	return b.buf.Write(p)
}

func (b *syncBuffer) String() string {
	b.mu.Lock()
	defer b.mu.Unlock()
	return b.buf.String()
}

func TestCallsAreLoggedWithoutSecrets(t *testing.T) {
	logs := &syncBuffer{}
	client := newTestClientLoggingTo(t, &mockUserService{user: alice}, logs)

	_, err := client.CreateUser(withAuth("Bearer "+validToken), &userv1.CreateUserRequest{
		Name: "Alice", Email: "alice@example.com", Password: "s3cret-pw",
	})
	assertCode(t, err, codes.OK)
	_, err = client.GetUser(withAuth("Bearer forged"), &userv1.GetUserRequest{Id: alice.ID})
	assertCode(t, err, codes.Unauthenticated)

	got := logs.String()
	for _, want := range []string{
		"method=/user.v1.UserService/CreateUser code=OK",
		"method=/user.v1.UserService/GetUser code=Unauthenticated",
		"duration=",
	} {
		if !strings.Contains(got, want) {
			t.Errorf("logs lack %q:\n%s", want, got)
		}
	}
	for _, secret := range []string{validToken, "forged", "s3cret-pw", "alice@example.com"} {
		if strings.Contains(got, secret) {
			t.Errorf("logs leak %q:\n%s", secret, got)
		}
	}
}

func TestErrorMapping(t *testing.T) {
	tests := []struct {
		name        string
		err         error
		wantCode    codes.Code
		wantMessage string
	}{
		{"validation", &domain.ValidationError{Field: "email", Message: "is required"}, codes.InvalidArgument, "email is required"},
		{"not found", domain.ErrUserNotFound, codes.NotFound, "user not found"},
		{"email taken", domain.ErrEmailTaken, codes.AlreadyExists, "email already in use"},
		{"unexpected errors are hidden", errors.New("mongo: connection refused"), codes.Internal, "internal server error"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			client := newTestClient(t, &mockUserService{err: tt.err})
			_, err := client.GetUser(withAuth("Bearer "+validToken), &userv1.GetUserRequest{Id: alice.ID})
			assertCode(t, err, tt.wantCode)
			if got := status.Convert(err).Message(); got != tt.wantMessage {
				t.Errorf("got message %q, want %q", got, tt.wantMessage)
			}
		})
	}
}
