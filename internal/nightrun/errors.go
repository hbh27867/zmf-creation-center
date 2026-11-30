package nightrun

import (
	"context"
	"errors"
	"fmt"
	"net"
	"strings"
	"syscall"
	"time"
)

var (
	ErrNotFound = errors.New("nightrun resource not found")
	ErrConflict = errors.New("nightrun conflict")
	ErrBusy     = errors.New("nightrun database busy")
	ErrInvalid  = errors.New("nightrun invalid input")
)

// Error is a safe, structured executor/repository error. Message must not
// contain request bodies, prompts, headers, credentials or personal data.
type Error struct {
	Status        int
	Code          string
	Message       string
	Unknown       bool
	Busy          bool
	RelatedTaskID string
}

func (e *Error) Error() string {
	if e == nil {
		return ""
	}
	if e.Message != "" {
		return e.Message
	}
	return e.Code
}

func (e *Error) Unwrap() error {
	if e == nil {
		return nil
	}
	switch {
	case e.Unknown:
		return ErrConflict
	case e.Busy:
		return ErrBusy
	default:
		return nil
	}
}

func Invalid(code, message string) error {
	return &Error{Status: 422, Code: code, Message: message}
}

func Conflict(code, message string) error {
	return &Error{Status: 409, Code: code, Message: message, Unknown: true}
}

func Busy(message string) error {
	return &Error{Status: 503, Code: "DATABASE_BUSY", Message: message, Busy: true}
}

func UnknownError(code, message string) error {
	return &Error{Status: 502, Code: code, Message: message, Unknown: true}
}

func RemoteFailure(status int, code, message string) error {
	return &Error{Status: status, Code: code, Message: message}
}

func AsError(err error) *Error {
	var target *Error
	if errors.As(err, &target) {
		return target
	}
	return nil
}

func IsConflict(err error) bool { return errors.Is(err, ErrConflict) }
func IsBusy(err error) bool     { return errors.Is(err, ErrBusy) }

func isTransportUncertain(err error) bool {
	if err == nil {
		return false
	}
	if errors.Is(err, context.DeadlineExceeded) || errors.Is(err, context.Canceled) {
		return true
	}
	var netErr net.Error
	if errors.As(err, &netErr) {
		return true
	}
	return errors.Is(err, syscall.ECONNRESET) || errors.Is(err, syscall.ECONNABORTED) || errors.Is(err, syscall.EPIPE)
}

func safeMessage(message string) string {
	message = strings.TrimSpace(message)
	if message == "" {
		return ""
	}
	low := strings.ToLower(message)
	for _, secret := range []string{"authorization", "api_key", "api-key", "apikey", "bearer ", "password", "secret", "x-handdraw-token"} {
		if strings.Contains(low, secret) {
			return " sensitive details removed"
		}
	}
	runes := []rune(message)
	if len(runes) > 500 {
		message = string(runes[:500])
	}
	return message
}

func backoff(attempt int) time.Duration {
	if attempt < 1 {
		attempt = 1
	}
	if attempt > 5 {
		attempt = 5
	}
	return time.Second << (attempt - 1)
}

func itemEvent(item Item, stage string, status string, code, message string) Event {
	return Event{
		Timestamp: time.Now().UTC(), PlanID: item.PlanID, ItemID: item.ID,
		SeriesID: item.SeriesID, SlotID: item.SlotID, Stage: stage, Status: status,
		Attempt: item.SubmitAttempts, TaskID: item.TaskID, RequestID: item.RequestID,
		SpecHash: item.SpecHash, ErrorCode: code, Message: safeMessage(message),
	}
}

func planEvent(plan Plan, stage string, code, message string) Event {
	return Event{
		Timestamp: time.Now().UTC(), PlanID: plan.ID, Stage: stage,
		Status: string(plan.Status), ErrorCode: code, Message: safeMessage(message),
	}
}

func validateID(value, field string) error {
	if strings.TrimSpace(value) == "" {
		return Invalid("INVALID_INPUT", field+"不能为空")
	}
	if len(value) > 200 || strings.ContainsAny(value, "\r\n\x00") {
		return Invalid("INVALID_INPUT", field+"格式无效")
	}
	return nil
}

func wrapNotFound(err error, kind, id string) error {
	if errors.Is(err, ErrNotFound) {
		return fmt.Errorf("%w: %s %s", ErrNotFound, kind, id)
	}
	return err
}
