package domain

import "errors"

var (
	// ErrUserNotFound means no User exists with the given identifier.
	ErrUserNotFound = errors.New("user not found")
	// ErrEmailTaken means another User already has the email address.
	ErrEmailTaken = errors.New("email already in use")
	// ErrInvalidCredentials means Authentication failed. It deliberately does
	// not say whether the email or the password was wrong.
	ErrInvalidCredentials = errors.New("invalid email or password")
	// ErrInvalidToken means an Access Token is malformed, forged, or expired.
	ErrInvalidToken = errors.New("invalid or expired access token")
)

// ValidationError reports input that breaks a rule of the domain.
type ValidationError struct {
	Field   string
	Message string
}

func (e *ValidationError) Error() string {
	return e.Field + " " + e.Message
}
