package filesrv

import (
	"context"
	"errors"

	"connectrpc.com/connect"
	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/status"
)

// Releaser gives file claims back to filesrv durably (the release outbox).
type Releaser interface {
	Release(ctx context.Context, releases ...Release) error
}

// ErrUnavailable is what a media call answers when filesrv or the outbox is not wired: it refuses instead of
// doing half of the work.
var ErrUnavailable = connect.NewError(connect.CodeUnavailable, errors.New("file service unavailable"))

// Definitive reports a business answer that will not change on retry: the caller's claim, if any, has to be given
// back. Anything else (a timeout, an outage) leaves the state as it is for the client to retry.
func Definitive(err error) bool {
	switch status.Code(err) {
	case codes.NotFound, codes.InvalidArgument, codes.AlreadyExists, codes.ResourceExhausted, codes.FailedPrecondition, codes.PermissionDenied:
		return true
	}
	return false
}
