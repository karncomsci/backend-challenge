package rest

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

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

// mockUserService returns canned results and records what it was called with.
type mockUserService struct {
	user domain.User
	page application.UserPage
	err  error

	gotCreate application.CreateUserInput
	gotUpdate application.UserUpdate
	gotID     string
	gotPage   int
	gotLimit  int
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

func (m *mockUserService) List(_ context.Context, page, limit int) (application.UserPage, error) {
	m.calls++
	m.gotPage, m.gotLimit = page, limit
	return m.page, m.err
}

func (m *mockUserService) Update(_ context.Context, id string, in application.UserUpdate) (domain.User, error) {
	m.calls++
	m.gotID, m.gotUpdate = id, in
	return m.user, m.err
}

func (m *mockUserService) Delete(_ context.Context, id string) error {
	m.calls++
	m.gotID = id
	return m.err
}

// mockAuthService accepts only validToken.
type mockAuthService struct {
	token string
	err   error
}

func (m *mockAuthService) Authenticate(context.Context, string, string) (string, error) {
	return m.token, m.err
}

func (m *mockAuthService) VerifyToken(token string) (string, error) {
	if token != validToken {
		return "", domain.ErrInvalidToken
	}
	return alice.ID, nil
}

func newTestRouter(users *mockUserService, auth *mockAuthService) http.Handler {
	return NewRouter(users, auth, slog.New(slog.NewTextHandler(io.Discard, nil)))
}

// do sends a request through the router. A non-empty token is sent as a Bearer token.
func do(router http.Handler, method, target, token, body string) *httptest.ResponseRecorder {
	req := httptest.NewRequest(method, target, strings.NewReader(body))
	if token != "" {
		req.Header.Set("Authorization", "Bearer "+token)
	}
	rec := httptest.NewRecorder()
	router.ServeHTTP(rec, req)
	return rec
}

func decodeBody[T any](t *testing.T, rec *httptest.ResponseRecorder) T {
	t.Helper()
	var v T
	if err := json.Unmarshal(rec.Body.Bytes(), &v); err != nil {
		t.Fatalf("decode response %q: %v", rec.Body.String(), err)
	}
	return v
}

func assertStatus(t *testing.T, rec *httptest.ResponseRecorder, want int) {
	t.Helper()
	if rec.Code != want {
		t.Fatalf("got status %d, want %d (body: %s)", rec.Code, want, rec.Body.String())
	}
}

func TestProtectedRoutesRequireToken(t *testing.T) {
	routes := []struct{ method, target string }{
		{http.MethodPost, "/users"},
		{http.MethodGet, "/users"},
		{http.MethodGet, "/users/" + alice.ID},
		{http.MethodPatch, "/users/" + alice.ID},
		{http.MethodDelete, "/users/" + alice.ID},
	}
	headers := map[string]string{
		"no header":      "",
		"wrong scheme":   "Basic " + validToken,
		"empty token":    "Bearer ",
		"invalid token":  "Bearer forged",
		"token only":     validToken,
		"extra segments": "Bearer " + validToken + " extra",
	}
	for _, route := range routes {
		for name, header := range headers {
			users := &mockUserService{user: alice}
			req := httptest.NewRequest(route.method, route.target, strings.NewReader(`{}`))
			if header != "" {
				req.Header.Set("Authorization", header)
			}
			rec := httptest.NewRecorder()
			newTestRouter(users, &mockAuthService{}).ServeHTTP(rec, req)

			if rec.Code != http.StatusUnauthorized {
				t.Errorf("%s %s with %s: got status %d, want 401", route.method, route.target, name, rec.Code)
			}
			if users.calls != 0 {
				t.Errorf("%s %s with %s: service was called without a valid token", route.method, route.target, name)
			}
		}
	}
}

func TestBearerSchemeIsCaseInsensitive(t *testing.T) {
	req := httptest.NewRequest(http.MethodGet, "/users/"+alice.ID, nil)
	req.Header.Set("Authorization", "bearer "+validToken)
	rec := httptest.NewRecorder()
	newTestRouter(&mockUserService{user: alice}, &mockAuthService{}).ServeHTTP(rec, req)
	assertStatus(t, rec, http.StatusOK)
}

func TestRegisterIsPublicAndHidesPassword(t *testing.T) {
	users := &mockUserService{user: alice}
	body := `{"name":"Alice","email":"alice@example.com","password":"s3cret-pw"}`

	rec := do(newTestRouter(users, &mockAuthService{}), http.MethodPost, "/auth/register", "", body)

	assertStatus(t, rec, http.StatusCreated)
	want := application.CreateUserInput{Name: "Alice", Email: "alice@example.com", Password: "s3cret-pw"}
	if users.gotCreate != want {
		t.Errorf("service got %+v, want %+v", users.gotCreate, want)
	}
	envelope := decodeBody[APIResponse[map[string]any]](t, rec)
	if envelope.Status != http.StatusCreated || envelope.Message != "" {
		t.Errorf("unexpected envelope: %+v", envelope)
	}
	got := envelope.Data
	if got["id"] != alice.ID || got["name"] != "Alice" || got["email"] != "alice@example.com" || got["created_at"] != "2026-01-02T03:04:05Z" {
		t.Errorf("unexpected body: %v", got)
	}
	if len(got) != 4 || bytes.Contains(rec.Body.Bytes(), []byte(alice.PasswordHash)) {
		t.Errorf("response leaks extra fields: %s", rec.Body.String())
	}
}

func TestCreateUserWithToken(t *testing.T) {
	users := &mockUserService{user: alice}
	body := `{"name":"Alice","email":"alice@example.com","password":"s3cret-pw"}`
	rec := do(newTestRouter(users, &mockAuthService{}), http.MethodPost, "/users", validToken, body)
	assertStatus(t, rec, http.StatusCreated)
	if users.calls != 1 {
		t.Errorf("service called %d times, want 1", users.calls)
	}
}

func TestLogin(t *testing.T) {
	t.Run("returns a bearer token", func(t *testing.T) {
		auth := &mockAuthService{token: "issued-token"}
		rec := do(newTestRouter(&mockUserService{}, auth), http.MethodPost, "/auth/login", "",
			`{"email":"alice@example.com","password":"s3cret-pw"}`)
		assertStatus(t, rec, http.StatusOK)
		got := decodeBody[APIResponse[loginResponse]](t, rec).Data
		if got.AccessToken != "issued-token" || got.TokenType != "Bearer" {
			t.Errorf("unexpected body: %+v", got)
		}
	})

	t.Run("rejects bad credentials with 401", func(t *testing.T) {
		auth := &mockAuthService{err: domain.ErrInvalidCredentials}
		rec := do(newTestRouter(&mockUserService{}, auth), http.MethodPost, "/auth/login", "",
			`{"email":"alice@example.com","password":"wrong"}`)
		assertStatus(t, rec, http.StatusUnauthorized)
	})
}

func TestGetUser(t *testing.T) {
	users := &mockUserService{user: alice}
	rec := do(newTestRouter(users, &mockAuthService{}), http.MethodGet, "/users/"+alice.ID, validToken, "")
	assertStatus(t, rec, http.StatusOK)
	if users.gotID != alice.ID {
		t.Errorf("service got id %q, want %q", users.gotID, alice.ID)
	}
	if got := decodeBody[APIResponse[userResponse]](t, rec).Data; got != toUserResponse(alice) {
		t.Errorf("unexpected body: %+v", got)
	}
	if bytes.Contains(rec.Body.Bytes(), []byte(alice.PasswordHash)) {
		t.Errorf("response leaks the password hash: %s", rec.Body.String())
	}
}

func TestListUsers(t *testing.T) {
	t.Run("uses default paging and returns the page envelope", func(t *testing.T) {
		users := &mockUserService{page: application.UserPage{
			Users: []domain.User{alice}, Page: 1, Limit: 20, Total: 1,
		}}
		rec := do(newTestRouter(users, &mockAuthService{}), http.MethodGet, "/users", validToken, "")
		assertStatus(t, rec, http.StatusOK)
		if users.gotPage != 1 || users.gotLimit != 20 {
			t.Errorf("service got page=%d limit=%d, want 1 and 20", users.gotPage, users.gotLimit)
		}
		got := decodeBody[APIResponse[userListResponse]](t, rec).Data
		if got.Page != 1 || got.Limit != 20 || got.Total != 1 || len(got.Users) != 1 || got.Users[0] != toUserResponse(alice) {
			t.Errorf("unexpected body: %+v", got)
		}
		if bytes.Contains(rec.Body.Bytes(), []byte(alice.PasswordHash)) {
			t.Errorf("response leaks the password hash: %s", rec.Body.String())
		}
	})

	t.Run("passes explicit paging through", func(t *testing.T) {
		users := &mockUserService{}
		rec := do(newTestRouter(users, &mockAuthService{}), http.MethodGet, "/users?page=3&limit=50", validToken, "")
		assertStatus(t, rec, http.StatusOK)
		if users.gotPage != 3 || users.gotLimit != 50 {
			t.Errorf("service got page=%d limit=%d, want 3 and 50", users.gotPage, users.gotLimit)
		}
	})

	t.Run("encodes an empty page as an empty array", func(t *testing.T) {
		rec := do(newTestRouter(&mockUserService{}, &mockAuthService{}), http.MethodGet, "/users", validToken, "")
		assertStatus(t, rec, http.StatusOK)
		if !strings.Contains(rec.Body.String(), `"users":[]`) {
			t.Errorf("got body %s, want \"users\":[]", rec.Body.String())
		}
	})

	t.Run("rejects non-integer paging with 400", func(t *testing.T) {
		for _, target := range []string{"/users?page=abc", "/users?limit=1.5"} {
			users := &mockUserService{}
			rec := do(newTestRouter(users, &mockAuthService{}), http.MethodGet, target, validToken, "")
			assertStatus(t, rec, http.StatusBadRequest)
			if users.calls != 0 {
				t.Errorf("%s: service was called despite invalid paging", target)
			}
		}
	})
}

func TestUpdateUser(t *testing.T) {
	users := &mockUserService{user: alice}
	rec := do(newTestRouter(users, &mockAuthService{}), http.MethodPatch, "/users/"+alice.ID, validToken, `{"name":"Alicia"}`)
	assertStatus(t, rec, http.StatusOK)
	if users.gotID != alice.ID {
		t.Errorf("service got id %q, want %q", users.gotID, alice.ID)
	}
	if users.gotUpdate.Name == nil || *users.gotUpdate.Name != "Alicia" || users.gotUpdate.Email != nil {
		t.Errorf("service got update %+v, want only name=Alicia", users.gotUpdate)
	}
}

func TestUpdateUserAcceptsOnlyNameAndEmail(t *testing.T) {
	users := &mockUserService{user: alice}
	rec := do(newTestRouter(users, &mockAuthService{}), http.MethodPatch, "/users/"+alice.ID, validToken, `{"password":"new-s3cret-pw"}`)
	assertStatus(t, rec, http.StatusBadRequest)
	if users.calls != 0 {
		t.Errorf("service was called for a field that cannot be updated")
	}
}

func TestUnmatchedRoutesUseTheEnvelope(t *testing.T) {
	requests := []struct{ method, target string }{
		{http.MethodGet, "/"},
		{http.MethodGet, "/nope"},
		{http.MethodPut, "/users/" + alice.ID},
		{http.MethodGet, "/auth/login"},
	}
	for _, req := range requests {
		users := &mockUserService{user: alice}
		rec := do(newTestRouter(users, &mockAuthService{}), req.method, req.target, validToken, "")
		assertStatus(t, rec, http.StatusNotFound)
		got := decodeBody[APIResponse[any]](t, rec)
		if got.Status != http.StatusNotFound || got.Message != "route not found" || got.Data != nil {
			t.Errorf("%s %s: got %+v, want status 404 and message %q", req.method, req.target, got, "route not found")
		}
		if users.calls != 0 {
			t.Errorf("%s %s: service was called for an unmatched route", req.method, req.target)
		}
	}
}

func TestDeleteUser(t *testing.T) {
	users := &mockUserService{}
	rec := do(newTestRouter(users, &mockAuthService{}), http.MethodDelete, "/users/"+alice.ID, validToken, "")
	assertStatus(t, rec, http.StatusOK)
	if users.gotID != alice.ID {
		t.Errorf("service got id %q, want %q", users.gotID, alice.ID)
	}
	got := decodeBody[APIResponse[any]](t, rec)
	if got.Status != http.StatusOK || got.Message != "user deleted successfully" || got.Data != nil {
		t.Errorf("got %+v, want status 200 and a success message without data", got)
	}
}

func TestErrorMapping(t *testing.T) {
	tests := []struct {
		name       string
		err        error
		wantStatus int
		wantError  string
	}{
		{"validation", &domain.ValidationError{Field: "email", Message: "is required"}, http.StatusBadRequest, "email is required"},
		{"not found", domain.ErrUserNotFound, http.StatusNotFound, "user not found"},
		{"email taken", domain.ErrEmailTaken, http.StatusConflict, "email already in use"},
		{"unexpected errors are hidden", errors.New("mongo: connection refused"), http.StatusInternalServerError, "internal server error"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			users := &mockUserService{err: tt.err}
			rec := do(newTestRouter(users, &mockAuthService{}), http.MethodPatch, "/users/"+alice.ID, validToken, `{"name":"X"}`)
			assertStatus(t, rec, tt.wantStatus)
			got := decodeBody[APIResponse[any]](t, rec)
			if got.Status != tt.wantStatus || got.Message != tt.wantError || got.Data != nil {
				t.Errorf("got %+v, want status %d and message %q without data", got, tt.wantStatus, tt.wantError)
			}
			if ct := rec.Header().Get("Content-Type"); ct != "application/json" {
				t.Errorf("got Content-Type %q, want application/json", ct)
			}
		})
	}
}

func TestInvalidRequestBodies(t *testing.T) {
	bodies := map[string]string{
		"malformed JSON": `{"name":`,
		"empty body":     ``,
		"unknown field":  `{"name":"Alice","email":"alice@example.com","password":"s3cret-pw","role":"admin"}`,
		"wrong type":     `{"name":123}`,
	}
	for name, body := range bodies {
		users := &mockUserService{}
		rec := do(newTestRouter(users, &mockAuthService{}), http.MethodPost, "/auth/register", "", body)
		if rec.Code != http.StatusBadRequest {
			t.Errorf("%s: got status %d, want 400", name, rec.Code)
		}
		if users.calls != 0 {
			t.Errorf("%s: service was called despite an invalid body", name)
		}
	}
}

func TestLoggingMiddleware(t *testing.T) {
	var logs bytes.Buffer
	router := NewRouter(&mockUserService{err: domain.ErrUserNotFound}, &mockAuthService{},
		slog.New(slog.NewJSONHandler(&logs, nil)))

	do(router, http.MethodGet, "/users/"+alice.ID, validToken, "")

	entry := map[string]any{}
	if err := json.Unmarshal(logs.Bytes(), &entry); err != nil {
		t.Fatalf("decode log line %q: %v", logs.String(), err)
	}
	if entry["method"] != "GET" || entry["path"] != "/users/"+alice.ID || entry["status"] != float64(http.StatusNotFound) {
		t.Errorf("unexpected log entry: %v", entry)
	}
	if d, ok := entry["duration"].(string); !ok || d == "" {
		t.Errorf("log entry has no duration: %v", entry)
	} else if _, err := time.ParseDuration(d); err != nil {
		t.Errorf("duration %q is not a duration: %v", d, err)
	}
}
