package web

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"net/http"
)

// JSONInput decodes and validates a new model for each request. For client errors,
// Decode returns an error with FieldCodes() map[string]string. A nil map identifies
// malformed input. Non-nil entries identify fields that failed validation.
type JSONInput[T any] interface {
	Decode(context.Context, io.Reader) (*T, error)
}

// BindValid reads a JSON object into a fresh model using only the fields selected
// by rules. Return its error from the handler to use the default API error response.
func BindValid[T any](ctx Context, rules JSONInput[T]) (*T, error) {
	req := ctx.Request()
	if req.Body == nil {
		return nil, &inputError{status: http.StatusBadRequest, code: "invalid_payload", cause: io.EOF}
	}
	model, err := rules.Decode(ctx.Context(), req.Body)
	if err == nil {
		return model, nil
	}
	var tooLarge *http.MaxBytesError
	var invalid interface{ FieldCodes() map[string]string }
	switch {
	case errors.As(err, &tooLarge):
		return nil, &inputError{status: http.StatusRequestEntityTooLarge, code: "payload_too_large", cause: err}
	case errors.As(err, &invalid):
		fields := invalid.FieldCodes()
		if fields == nil {
			return nil, &inputError{status: http.StatusBadRequest, code: "invalid_payload", cause: err}
		}
		return nil, &inputError{status: http.StatusUnprocessableEntity, code: "validation_failed", fields: fields, cause: err}
	default:
		return nil, err
	}
}

// inputError carries a safe JSON representation while preserving the underlying error.
type inputError struct {
	status int
	code   string
	fields map[string]string
	cause  error
}

// Error returns the public error code.
func (e *inputError) Error() string { return e.code }

// StatusCode supplies the status to the HTTP error renderer.
func (e *inputError) StatusCode() int { return e.status }

// Unwrap preserves errors.As and errors.Is for application error handlers.
func (e *inputError) Unwrap() error { return e.cause }

// MarshalJSON exposes field codes without logging or echoing the request body.
func (e *inputError) MarshalJSON() ([]byte, error) {
	return json.Marshal(struct {
		Code   string            `json:"error"`
		Fields map[string]string `json:"fields,omitempty"`
	}{e.code, e.fields})
}
