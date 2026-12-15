// Package apperr carries typed errors from the services to the HTTP layer,
// which maps each Kind to a status code and a stable error code.
package apperr

import (
	"errors"
	"fmt"
)

// Kind classifies an error for the API response.
type Kind int

const (
	Internal    Kind = iota // 500
	Invalid                 // 422, with field errors
	NotFound                // 404
	Conflict                // 409
	Forbidden               // 403
	Unavailable             // 503: a dependency (Prometheus, operator) is missing
	Upstream                // 502: Kubernetes or Prometheus returned an error
	BadRequest              // 400
)

// Error is an error with a Kind, a user-facing message and optional field errors.
type Error struct {
	Kind    Kind
	Message string
	Fields  map[string]string
	Err     error
}

func (e *Error) Error() string {
	if e.Err != nil {
		return fmt.Sprintf("%s: %v", e.Message, e.Err)
	}
	return e.Message
}

func (e *Error) Unwrap() error { return e.Err }

// New builds an Error.
func New(kind Kind, format string, args ...any) *Error {
	return &Error{Kind: kind, Message: fmt.Sprintf(format, args...)}
}

// Wrap builds an Error around a cause; the cause is logged, never shown to users.
func Wrap(kind Kind, err error, format string, args ...any) *Error {
	return &Error{Kind: kind, Message: fmt.Sprintf(format, args...), Err: err}
}

// Validation builds an Invalid error from field messages, or returns nil when there are none.
func Validation(fields map[string]string) error {
	if len(fields) == 0 {
		return nil
	}
	return &Error{Kind: Invalid, Message: "The request has invalid fields", Fields: fields}
}

// As extracts an *Error, wrapping unknown errors as Internal.
func As(err error) *Error {
	var e *Error
	if errors.As(err, &e) {
		return e
	}
	return &Error{Kind: Internal, Message: "Internal error", Err: err}
}
