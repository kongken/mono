// Package refusal is how a service says no in a way the caller can act on: a gRPC code with a stable
// reason. Everything else a service returns is an internal error.
package refusal

import (
	"errors"

	"google.golang.org/grpc/codes"
)

// Error is a refusal. Reason is stable; Message is for people reading logs and carries no personal data.
type Error struct {
	Code    codes.Code
	Reason  string
	Message string
	// CurrentRevision is set when the caller changed an outdated record.
	CurrentRevision int64
}

func (e *Error) Error() string { return e.Message }

// New is a refusal with a code, a reason and a message.
func New(code codes.Code, reason, message string) *Error {
	return &Error{Code: code, Reason: reason, Message: message}
}

// Invalid refuses what the caller sent.
func Invalid(reason, message string) *Error { return New(codes.InvalidArgument, reason, message) }

// ConflictAt refuses a change of a record that is at revision now.
func ConflictAt(revision int64) *Error {
	e := New(codes.FailedPrecondition, "revision_conflict", "the record was changed by somebody else")
	e.CurrentRevision = revision
	return e
}

// ReasonOf returns the reason of a refusal, or "error" for anything else.
func ReasonOf(err error) string {
	var e *Error
	if errors.As(err, &e) {
		return e.Reason
	}
	return "error"
}
