package rest

import (
	"encoding/json"
	"errors"
	"net/http"
	"time"

	"github.com/karncomsci/backend-challenge/internal/domain"
)

const maxBodyBytes = 1 << 20 // 1 MiB

// APIResponse is the envelope of every JSON response. Successful responses
// carry Data, or only a Message when there is no data (a deletion); error
// responses carry Message.
type APIResponse[T any] struct {
	Status  int    `json:"status"`
	Message string `json:"message,omitempty"`
	Data    T      `json:"data,omitempty"`
}

// userResponse is the public view of a User. It never includes the password hash.
type userResponse struct {
	ID        string    `json:"id"`
	Name      string    `json:"name"`
	Email     string    `json:"email"`
	CreatedAt time.Time `json:"created_at"`
}

func toUserResponse(u domain.User) userResponse {
	return userResponse{ID: u.ID, Name: u.Name, Email: u.Email, CreatedAt: u.CreatedAt}
}

// writeData writes a successful response carrying data.
func writeData[T any](w http.ResponseWriter, status int, data T) {
	writeJSON(w, APIResponse[T]{Status: status, Data: data})
}

// writeMessage writes a response carrying only a message: every error, and a
// success that has no data to return, such as a deletion.
func writeMessage(w http.ResponseWriter, status int, message string) {
	writeJSON(w, APIResponse[any]{Status: status, Message: message})
}

func writeJSON[T any](w http.ResponseWriter, body APIResponse[T]) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(body.Status)
	_ = json.NewEncoder(w).Encode(body)
}

// writeError is the single place where errors become HTTP statuses.
// Unexpected errors are logged and hidden from the client.
func (h *handler) writeError(w http.ResponseWriter, r *http.Request, err error) {
	var validation *domain.ValidationError
	switch {
	case errors.As(err, &validation):
		writeMessage(w, http.StatusBadRequest, validation.Error())
	case errors.Is(err, domain.ErrInvalidCredentials), errors.Is(err, domain.ErrInvalidToken):
		writeMessage(w, http.StatusUnauthorized, err.Error())
	case errors.Is(err, domain.ErrUserNotFound):
		writeMessage(w, http.StatusNotFound, err.Error())
	case errors.Is(err, domain.ErrEmailTaken):
		writeMessage(w, http.StatusConflict, err.Error())
	default:
		h.logger.Error("request failed", "method", r.Method, "path", r.URL.Path, "error", err)
		writeMessage(w, http.StatusInternalServerError, "internal server error")
	}
}

// decodeJSON reads the request body into dst. On failure it writes a 400
// response and returns false.
func decodeJSON(w http.ResponseWriter, r *http.Request, dst any) bool {
	dec := json.NewDecoder(http.MaxBytesReader(w, r.Body, maxBodyBytes))
	dec.DisallowUnknownFields()
	if err := dec.Decode(dst); err != nil {
		writeMessage(w, http.StatusBadRequest, "request body must be valid JSON with only known fields")
		return false
	}
	return true
}
