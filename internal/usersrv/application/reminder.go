package application

import (
	"context"
	"log/slog"

	"github.com/google/uuid"
	"github.com/kongken/mono/internal/platform/rpcauth"
	"github.com/kongken/mono/internal/usersrv/outbox"
	usersrvv1 "github.com/kongken/mono/pkg/proto/usersrv/v1"
	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/status"
)

// ReminderService implements usersrv.v1.ReminderService. The role is checked before any method runs, and
// here the subject, which no user can have.
type ReminderService struct {
	usersrvv1.UnimplementedReminderServiceServer
	mail *outbox.Service
}

func NewReminderService(mail *outbox.Service) *ReminderService { return &ReminderService{mail: mail} }

func (s *ReminderService) SendExpiryReminder(ctx context.Context, req *usersrvv1.SendExpiryReminderRequest) (*usersrvv1.SendExpiryReminderResponse, error) {
	if !rpcauth.IsWorker(ctx) {
		return nil, status.Error(codes.PermissionDenied, "for background work only")
	}
	if s.mail == nil {
		return nil, status.Error(codes.Unavailable, "mail is not configured")
	}
	id, err := uuid.Parse(req.GetReminderId())
	user, uerr := uuid.Parse(req.GetUserId())
	if err != nil || uerr != nil || req.GetDaysLeft() < 1 || req.GetDaysLeft() > 30 {
		return nil, status.Error(codes.InvalidArgument, "malformed reminder")
	}
	queued, err := s.mail.QueueReminder(ctx, id, user, int(req.GetDaysLeft()))
	if err != nil {
		slog.Error("usersrv: reminder not queued", "error", err)
		return nil, status.Error(codes.Unavailable, "reminder not queued; try again")
	}
	return &usersrvv1.SendExpiryReminderResponse{Queued: queued}, nil
}
