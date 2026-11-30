package h3

import (
	"errors"
	"fmt"
)

var (
	ErrNotFound      = errors.New("clip not found")
	ErrDuplicate     = errors.New("clip already exists")
	ErrUnknown       = errors.New("submission status unknown; reconcile by task ID, do not resubmit")
	ErrRetryDisabled = errors.New("clip retry disabled")
)

// Error is a sanitized error safe to return through the local HTTP API. It
// never carries request headers or credentials.
type Error struct {
	Code       string
	Message    string
	HTTPStatus int
	Unknown    bool
}

func (e *Error) Error() string { return e.Message }

// Unwrap lets callers distinguish reconciliation and retry-limit errors with
// errors.Is without parsing localized messages.
func (e *Error) Unwrap() error {
	switch e.Code {
	case "submit_unknown", "unknown_status", "result_unavailable":
		return ErrUnknown
	case "retry_disabled":
		return ErrRetryDisabled
	default:
		return nil
	}
}

func failure(code, message string, status int) error {
	return &Error{Code: code, Message: message, HTTPStatus: status}
}

func invalid(message string) error {
	return failure("invalid_input", message, 422)
}

func unknownSubmit() error {
	return &Error{Code: "submit_unknown", Message: ErrUnknown.Error(), HTTPStatus: 502, Unknown: true}
}

func remoteFailure(operation string, err error) error {
	if err == nil {
		return nil
	}
	var typed *Error
	if errors.As(err, &typed) {
		return err
	}
	return failure(operation+"_failed", fmt.Sprintf("H3 %s failed", operation), 502)
}
