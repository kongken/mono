// Package application adapts the mail core to the internal gRPC contracts (mail.v1).
package application

import (
	"context"
	"errors"
	"log/slog"
	"time"

	"github.com/kongken/mono/internal/mail/core"
	"github.com/kongken/mono/internal/mail/limits"
	"github.com/kongken/mono/internal/platform/rpcauth"
	mailv1 "github.com/kongken/mono/pkg/proto/mail/v1"
	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/status"
	"google.golang.org/protobuf/types/known/timestamppb"
)

// Limiter bounds how often a user calls something.
type Limiter interface {
	Allow(ctx context.Context, b limits.Budget, userID string) (bool, error)
	Lock(ctx context.Context, name string, ttl time.Duration) (release func(), ok bool, err error)
}

// toStatus maps a core error to a gRPC status with an ErrorDetail. Anything unexpected is logged
// with the method only and reported as internal.
func toStatus(ctx context.Context, method string, err error) error {
	if err == nil {
		return nil
	}
	var e *core.Error
	if errors.As(err, &e) {
		st, derr := status.New(e.Code, e.Message).WithDetails(&mailv1.ErrorDetail{Reason: e.Reason, CurrentRevision: e.CurrentRevision})
		if derr != nil {
			return status.Error(e.Code, e.Message)
		}
		return st.Err()
	}
	if ctx.Err() != nil {
		return status.FromContextError(ctx.Err()).Err()
	}
	slog.Error("mail: request failed", "method", method, "error", err)
	return status.Error(codes.Internal, "internal error")
}

func caller(ctx context.Context) (string, error) {
	id, ok := rpcauth.UserIDFrom(ctx)
	if !ok {
		return "", status.Error(codes.Unauthenticated, "sign in required")
	}
	return id, nil
}

// spend counts a call against a budget of the user.
func spend(ctx context.Context, l Limiter, b limits.Budget, userID string) error {
	ok, err := l.Allow(ctx, b, userID)
	if err != nil {
		return &core.Error{Code: codes.Unavailable, Reason: "unavailable", Message: "try again later"}
	}
	if !ok {
		return &core.Error{Code: codes.ResourceExhausted, Reason: "rate_limited", Message: "too many requests; try again later"}
	}
	return nil
}

func stamp(t *time.Time) *timestamppb.Timestamp {
	if t == nil {
		return nil
	}
	return timestamppb.New(*t)
}
