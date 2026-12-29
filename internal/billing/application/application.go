// Package application adapts the billing core to the internal gRPC contracts (billing.v1).
package application

import (
	"context"
	"errors"
	"log/slog"
	"time"

	"github.com/kongken/mono/internal/billing/core"
	"github.com/kongken/mono/internal/billing/ent"
	"github.com/kongken/mono/internal/billing/ent/payment"
	"github.com/kongken/mono/internal/billing/ent/settlement"
	"github.com/kongken/mono/internal/platform/health"
	"github.com/kongken/mono/internal/platform/rpcauth"
	billingv1 "github.com/kongken/mono/pkg/proto/billing/v1"
	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/status"
	"google.golang.org/protobuf/types/known/timestamppb"
)

// toStatus maps a core error to a gRPC status with an ErrorDetail. Anything unexpected is logged
// with the method only and reported as internal.
func toStatus(ctx context.Context, method string, err error) error {
	if err == nil {
		return nil
	}
	var e *core.Error
	if errors.As(err, &e) {
		st, derr := status.New(e.Code, e.Message).WithDetails(&billingv1.ErrorDetail{Reason: e.Reason, CurrentRevision: e.CurrentRevision})
		if derr != nil {
			return status.Error(e.Code, e.Message)
		}
		return st.Err()
	}
	if ctx.Err() != nil {
		return status.FromContextError(ctx.Err()).Err()
	}
	slog.Error("billing: request failed", "method", method, "error", err)
	return status.Error(codes.Internal, "internal error")
}

func caller(ctx context.Context) (string, error) {
	id, ok := rpcauth.UserIDFrom(ctx)
	if !ok {
		return "", status.Error(codes.Unauthenticated, "sign in required")
	}
	return id, nil
}

// worker admits the BFF's background identity only. The role is checked before any method runs;
// this also checks the subject, which no user can have.
func worker(ctx context.Context) error {
	if !rpcauth.IsWorker(ctx) {
		return status.Error(codes.PermissionDenied, "for background work only")
	}
	return nil
}

func stamp(t *time.Time) *timestamppb.Timestamp {
	if t == nil {
		return nil
	}
	return timestamppb.New(*t)
}

func deref(s *string) string {
	if s == nil {
		return ""
	}
	return *s
}

var statusOut = map[payment.Status]billingv1.PaymentStatus{
	payment.StatusCreated:  billingv1.PaymentStatus_PAYMENT_STATUS_CREATED,
	payment.StatusOpen:     billingv1.PaymentStatus_PAYMENT_STATUS_OPEN,
	payment.StatusPaid:     billingv1.PaymentStatus_PAYMENT_STATUS_PAID,
	payment.StatusClosed:   billingv1.PaymentStatus_PAYMENT_STATUS_CLOSED,
	payment.StatusRefunded: billingv1.PaymentStatus_PAYMENT_STATUS_REFUNDED,
}

func paymentOut(p *ent.Payment) *billingv1.Payment {
	return &billingv1.Payment{Id: p.ID, Product: p.Product, Reference: p.Reference, AmountMinor: p.AmountMinor, Currency: p.Currency,
		Status: statusOut[p.Status], ExpiresAt: timestamppb.New(p.ExpiresAt), PaidAt: stamp(p.PaidAt)}
}

// PaymentService implements billing.v1.PaymentService.
type PaymentService struct {
	billingv1.UnimplementedPaymentServiceServer
	core *core.Service
}

func NewPaymentService(c *core.Service) *PaymentService { return &PaymentService{core: c} }

func (s *PaymentService) CreatePayment(ctx context.Context, req *billingv1.CreatePaymentRequest) (*billingv1.CreatePaymentResponse, error) {
	user, err := caller(ctx)
	if err != nil {
		return nil, err
	}
	p, url, err := s.core.CreatePayment(ctx, user, core.PaymentInput{Product: req.GetProduct(), Reference: req.GetReference(), AmountMinor: req.GetAmountMinor(),
		Currency: req.GetCurrency(), Description: req.GetDescription(), SuccessURL: req.GetSuccessUrl(), CancelURL: req.GetCancelUrl(), PayBy: req.GetPayBy().AsTime()})
	if err != nil {
		return nil, toStatus(ctx, "CreatePayment", err)
	}
	return &billingv1.CreatePaymentResponse{Payment: paymentOut(p), CheckoutUrl: url}, nil
}

func (s *PaymentService) GetPayment(ctx context.Context, req *billingv1.GetPaymentRequest) (*billingv1.GetPaymentResponse, error) {
	user, err := caller(ctx)
	if err != nil {
		return nil, err
	}
	p, err := s.core.Owned(ctx, user, req.GetProduct(), req.GetReference())
	if err != nil {
		return nil, toStatus(ctx, "GetPayment", err)
	}
	return &billingv1.GetPaymentResponse{Payment: paymentOut(p)}, nil
}

func (s *PaymentService) ClosePayment(ctx context.Context, req *billingv1.ClosePaymentRequest) (*billingv1.ClosePaymentResponse, error) {
	user, err := caller(ctx)
	if err != nil {
		return nil, err
	}
	p, err := s.core.ClosePayment(ctx, user, req.GetProduct(), req.GetReference())
	if err != nil {
		return nil, toStatus(ctx, "ClosePayment", err)
	}
	return &billingv1.ClosePaymentResponse{Payment: paymentOut(p)}, nil
}

func (s *PaymentService) IngestStripeEvent(ctx context.Context, req *billingv1.IngestStripeEventRequest) (*billingv1.IngestStripeEventResponse, error) {
	if err := s.core.Ingest(ctx, req.GetPayload(), req.GetSignature()); err != nil {
		return nil, toStatus(ctx, "IngestStripeEvent", err)
	}
	return &billingv1.IngestStripeEventResponse{}, nil
}

var kindOut = map[settlement.Kind]billingv1.SettlementKind{
	settlement.KindPaid:     billingv1.SettlementKind_SETTLEMENT_KIND_PAID,
	settlement.KindClosed:   billingv1.SettlementKind_SETTLEMENT_KIND_CLOSED,
	settlement.KindRefunded: billingv1.SettlementKind_SETTLEMENT_KIND_REFUNDED,
}

func (s *PaymentService) ClaimSettlements(ctx context.Context, req *billingv1.ClaimSettlementsRequest) (*billingv1.ClaimSettlementsResponse, error) {
	if err := worker(ctx); err != nil {
		return nil, err
	}
	list, err := s.core.ClaimSettlements(ctx, req.GetProducts(), int(req.GetLimit()))
	if err != nil {
		return nil, toStatus(ctx, "ClaimSettlements", err)
	}
	res := &billingv1.ClaimSettlementsResponse{}
	for _, r := range list {
		res.Settlements = append(res.Settlements, &billingv1.Settlement{Id: r.ID, Kind: kindOut[r.Kind], Payment: paymentOut(r.Edges.Payment),
			UserId: deref(r.Edges.Payment.UserID), Attempts: int32(r.Attempts)})
	}
	return res, nil
}

var outcomeIn = map[billingv1.SettlementOutcome]core.Outcome{
	billingv1.SettlementOutcome_SETTLEMENT_OUTCOME_DELIVERED: core.Delivered,
	billingv1.SettlementOutcome_SETTLEMENT_OUTCOME_REJECTED:  core.Rejected,
	billingv1.SettlementOutcome_SETTLEMENT_OUTCOME_DEFERRED:  core.Deferred,
	billingv1.SettlementOutcome_SETTLEMENT_OUTCOME_MISMATCH:  core.Mismatch,
}

func (s *PaymentService) AckSettlement(ctx context.Context, req *billingv1.AckSettlementRequest) (*billingv1.AckSettlementResponse, error) {
	if err := worker(ctx); err != nil {
		return nil, err
	}
	if err := s.core.AckSettlement(ctx, req.GetSettlementId(), outcomeIn[req.GetOutcome()], req.GetReason()); err != nil {
		return nil, toStatus(ctx, "AckSettlement", err)
	}
	return &billingv1.AckSettlementResponse{}, nil
}

// SystemService reports readiness over the same transport as the business calls.
type SystemService struct {
	billingv1.UnimplementedSystemServiceServer
	check func(context.Context) []health.Status
}

func NewSystemService(check func(context.Context) []health.Status) *SystemService {
	return &SystemService{check: check}
}

func (s *SystemService) GetStatus(ctx context.Context, _ *billingv1.GetStatusRequest) (*billingv1.GetStatusResponse, error) {
	statuses := s.check(ctx)
	res := &billingv1.GetStatusResponse{Ready: health.Ready(statuses)}
	for _, d := range statuses {
		res.Dependencies = append(res.Dependencies, &billingv1.DependencyStatus{Name: d.Name, Ready: d.Ready})
	}
	return res, nil
}

// AccountCleanupService is the billing step of the BFF's account deletion.
type AccountCleanupService struct {
	billingv1.UnimplementedAccountCleanupServiceServer
	core *core.Service
}

func NewAccountCleanupService(c *core.Service) *AccountCleanupService {
	return &AccountCleanupService{core: c}
}

func (s *AccountCleanupService) CleanupUserData(ctx context.Context, req *billingv1.CleanupUserDataRequest) (*billingv1.CleanupUserDataResponse, error) {
	user, err := caller(ctx)
	if err != nil {
		return nil, err
	}
	if other := req.GetUserId(); other != "" && other != user {
		return nil, status.Error(codes.PermissionDenied, "user mismatch")
	}
	if err = s.core.CloseAccount(ctx, user); err != nil {
		slog.Error("billing: closing an account failed", "error", err)
		return nil, status.Error(codes.Unavailable, "billing cleanup incomplete; retry account deletion")
	}
	return &billingv1.CleanupUserDataResponse{}, nil
}
