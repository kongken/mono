package application

import (
	"context"
	"log/slog"

	"github.com/kongken/mono/internal/mail/core"
	"github.com/kongken/mono/internal/platform/health"
	mailv1 "github.com/kongken/mono/pkg/proto/mail/v1"
	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/status"
)

// SystemService reports readiness over the same transport as the business calls.
type SystemService struct {
	mailv1.UnimplementedSystemServiceServer
	check func(context.Context) []health.Status
}

func NewSystemService(check func(context.Context) []health.Status) *SystemService {
	return &SystemService{check: check}
}

func (s *SystemService) GetStatus(ctx context.Context, _ *mailv1.GetStatusRequest) (*mailv1.GetStatusResponse, error) {
	statuses := s.check(ctx)
	res := &mailv1.GetStatusResponse{Ready: health.Ready(statuses)}
	for _, d := range statuses {
		res.Dependencies = append(res.Dependencies, &mailv1.DependencyStatus{Name: d.Name, Ready: d.Ready})
	}
	return res, nil
}

// AccountCleanupService is the mail step of the BFF's account deletion.
type AccountCleanupService struct {
	mailv1.UnimplementedAccountCleanupServiceServer
	core *core.Service
}

func NewAccountCleanupService(c *core.Service) *AccountCleanupService {
	return &AccountCleanupService{core: c}
}

func (s *AccountCleanupService) CleanupUserData(ctx context.Context, req *mailv1.CleanupUserDataRequest) (*mailv1.CleanupUserDataResponse, error) {
	user, err := caller(ctx)
	if err != nil {
		return nil, err
	}
	if other := req.GetUserId(); other != "" && other != user {
		return nil, status.Error(codes.PermissionDenied, "user mismatch")
	}
	if err = s.core.CloseAccount(ctx, user); err != nil {
		slog.Error("mail: closing an account failed", "error", err)
		return nil, status.Error(codes.Unavailable, "mail cleanup incomplete; retry account deletion")
	}
	return &mailv1.CleanupUserDataResponse{}, nil
}
