package rpcauth

import (
	"context"

	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/status"
)

// The background identity of the BFF. Work that no user asked for (carrying a payment's result
// from billing to the product, claiming reminders) is signed with the role and the subject below.
// A user's subject is a UUID and usersrv has no such role, so no browser session can obtain it;
// the services check both parts.
const (
	// WorkerRole is the required_role of the background RPCs in proto.
	WorkerRole = "platform-worker"
	// WorkerSubject is the credential subject of the BFF's background jobs.
	WorkerSubject = "worker:bff"
)

// WithWorker describes a call made by the BFF's background jobs. It keeps nothing of the caller in
// ctx, so a request can never lend its user to a background call or the other way round.
func WithWorker(ctx context.Context) context.Context {
	return WithCall(ctx, Call{UserID: WorkerSubject, Roles: []string{WorkerRole}, RequestID: NewRequestID()})
}

// IsWorker reports whether the verified caller is the background identity.
func IsWorker(ctx context.Context) bool {
	c := CallFrom(ctx)
	return c.UserID == WorkerSubject && HasRole(c.Roles, WorkerRole)
}

// RequireWorker refuses everybody but the background identity. The role is checked from the proto option
// before a method runs; this adds the subject, which no user can have.
func RequireWorker(ctx context.Context) error {
	if !IsWorker(ctx) {
		return status.Error(codes.PermissionDenied, "for background work only")
	}
	return nil
}
