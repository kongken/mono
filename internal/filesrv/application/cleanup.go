package application

import (
	"context"
	"strings"

	"github.com/kongken/mono/internal/filesrv/files"
	"github.com/kongken/mono/internal/platform/health"
	"github.com/kongken/mono/internal/platform/rpcauth"
	filesrvv1 "github.com/kongken/mono/pkg/proto/filesrv/v1"
	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/status"
)

// AccountCleanupService implements filesrv.v1.AccountCleanupService.
type AccountCleanupService struct {
	filesrvv1.UnimplementedAccountCleanupServiceServer
	svc *files.Service
}

func NewAccountCleanupService(svc *files.Service) *AccountCleanupService {
	return &AccountCleanupService{svc: svc}
}

func (s *AccountCleanupService) DeleteAccountData(ctx context.Context, req *filesrvv1.DeleteAccountDataRequest) (*filesrvv1.DeleteAccountDataResponse, error) {
	userID, ok := rpcauth.UserIDFrom(ctx)
	if !ok || userID == "" {
		return nil, status.Error(codes.Unauthenticated, "sign in required")
	}
	if other := strings.TrimSpace(req.GetUserId()); other != "" && other != userID {
		return nil, status.Error(codes.PermissionDenied, "user mismatch")
	}
	n, err := s.svc.DeleteAccountData(ctx, userID)
	if err != nil {
		return nil, status.Error(codes.Unavailable, "file cleanup incomplete; retry account deletion")
	}
	return &filesrvv1.DeleteAccountDataResponse{FilesDeleted: int32(n)}, nil
}

// SystemService implements filesrv.v1.SystemService from the service's probes.
type SystemService struct {
	filesrvv1.UnimplementedSystemServiceServer
	check func(context.Context) []health.Status
}

func NewSystemService(check func(context.Context) []health.Status) *SystemService {
	return &SystemService{check: check}
}

func (s *SystemService) GetStatus(ctx context.Context, _ *filesrvv1.GetStatusRequest) (*filesrvv1.GetStatusResponse, error) {
	statuses := s.check(ctx)
	out := &filesrvv1.GetStatusResponse{Ready: health.Ready(statuses)}
	for _, st := range statuses {
		out.Dependencies = append(out.Dependencies, &filesrvv1.DependencyStatus{Name: st.Name, Ready: st.Ready})
	}
	return out, nil
}
