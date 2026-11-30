// Package rest exposes the User Management use cases as a JSON REST API.
package rest

import (
	"context"
	"log/slog"
	"net/http"

	"github.com/karncomsci/backend-challenge/internal/application"
	"github.com/karncomsci/backend-challenge/internal/domain"
)

// UserService is what the handlers need from the User use cases.
type UserService interface {
	Create(ctx context.Context, in application.CreateUserInput) (domain.User, error)
	Get(ctx context.Context, id string) (domain.User, error)
	List(ctx context.Context, page, limit int) (application.UserPage, error)
	Update(ctx context.Context, id string, in application.UserUpdate) (domain.User, error)
	Delete(ctx context.Context, id string) error
}

// AuthService is what the handlers and middleware need for Authentication.
type AuthService interface {
	Authenticate(ctx context.Context, email, password string) (string, error)
	VerifyToken(token string) (string, error)
}

type handler struct {
	users  UserService
	auth   AuthService
	logger *slog.Logger
}

// NewRouter wires every route. Registration and Authentication are public;
// all /users routes require an Access Token. Anything else, including a known
// path with the wrong method, gets a 404 in the usual envelope.
func NewRouter(users UserService, auth AuthService, logger *slog.Logger) http.Handler {
	h := &handler{users: users, auth: auth, logger: logger}
	protected := requireAuth(auth)

	mux := http.NewServeMux()
	mux.HandleFunc("POST /auth/register", h.createUser)
	mux.HandleFunc("POST /auth/login", h.login)
	mux.Handle("POST /users", protected(h.createUser))
	mux.Handle("GET /users", protected(h.listUsers))
	mux.Handle("GET /users/{id}", protected(h.getUser))
	mux.Handle("PATCH /users/{id}", protected(h.updateUser))
	mux.Handle("DELETE /users/{id}", protected(h.deleteUser))
	// Without this catch-all the mux answers unmatched requests itself, in plain text.
	mux.HandleFunc("/", func(w http.ResponseWriter, _ *http.Request) {
		writeMessage(w, http.StatusNotFound, "route not found")
	})

	return logRequests(logger)(mux)
}
