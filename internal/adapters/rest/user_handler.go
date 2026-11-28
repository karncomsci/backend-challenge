package rest

import (
	"net/http"
	"strconv"

	"github.com/karncomsci/backend-challenge/internal/application"
	"github.com/karncomsci/backend-challenge/internal/domain"
)

type createUserRequest struct {
	Name     string `json:"name"`
	Email    string `json:"email"`
	Password string `json:"password"`
}

type updateUserRequest struct {
	Name  *string `json:"name"`
	Email *string `json:"email"`
}

type userListResponse struct {
	Users []userResponse `json:"users"`
	Page  int            `json:"page"`
	Limit int            `json:"limit"`
	Total int64          `json:"total"`
}

// createUser handles both POST /auth/register (Registration) and
// POST /users (User Creation); only the route's protection differs.
func (h *handler) createUser(w http.ResponseWriter, r *http.Request) {
	var req createUserRequest
	if !decodeJSON(w, r, &req) {
		return
	}
	user, err := h.users.Create(r.Context(), application.CreateUserInput{
		Name:     req.Name,
		Email:    req.Email,
		Password: req.Password,
	})
	if err != nil {
		h.writeError(w, r, err)
		return
	}
	writeData(w, http.StatusCreated, toUserResponse(user))
}

// getUser handles GET /users/{id}.
func (h *handler) getUser(w http.ResponseWriter, r *http.Request) {
	user, err := h.users.Get(r.Context(), r.PathValue("id"))
	if err != nil {
		h.writeError(w, r, err)
		return
	}
	writeData(w, http.StatusOK, toUserResponse(user))
}

// listUsers handles GET /users?page=&limit=.
func (h *handler) listUsers(w http.ResponseWriter, r *http.Request) {
	page, err := queryInt(r, "page", application.DefaultPage)
	if err != nil {
		h.writeError(w, r, err)
		return
	}
	limit, err := queryInt(r, "limit", application.DefaultLimit)
	if err != nil {
		h.writeError(w, r, err)
		return
	}
	result, err := h.users.List(r.Context(), page, limit)
	if err != nil {
		h.writeError(w, r, err)
		return
	}
	users := make([]userResponse, len(result.Users)) // non-nil so an empty page encodes as []
	for i, u := range result.Users {
		users[i] = toUserResponse(u)
	}
	writeData(w, http.StatusOK, userListResponse{
		Users: users,
		Page:  result.Page,
		Limit: result.Limit,
		Total: result.Total,
	})
}

// updateUser handles PATCH /users/{id}.
func (h *handler) updateUser(w http.ResponseWriter, r *http.Request) {
	var req updateUserRequest
	if !decodeJSON(w, r, &req) {
		return
	}
	user, err := h.users.Update(r.Context(), r.PathValue("id"), application.UserUpdate{
		Name:  req.Name,
		Email: req.Email,
	})
	if err != nil {
		h.writeError(w, r, err)
		return
	}
	writeData(w, http.StatusOK, toUserResponse(user))
}

// deleteUser handles DELETE /users/{id}.
func (h *handler) deleteUser(w http.ResponseWriter, r *http.Request) {
	if err := h.users.Delete(r.Context(), r.PathValue("id")); err != nil {
		h.writeError(w, r, err)
		return
	}
	writeMessage(w, http.StatusOK, "user deleted successfully")
}

// queryInt reads an integer query parameter, falling back to def when absent.
func queryInt(r *http.Request, name string, def int) (int, error) {
	raw := r.URL.Query().Get(name)
	if raw == "" {
		return def, nil
	}
	n, err := strconv.Atoi(raw)
	if err != nil {
		return 0, &domain.ValidationError{Field: name, Message: "must be an integer"}
	}
	return n, nil
}
