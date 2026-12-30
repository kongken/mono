package application

import (
	"context"

	"github.com/kongken/mono/internal/billing/core"
	"github.com/kongken/mono/internal/billing/ent"
	"github.com/kongken/mono/internal/billing/ent/payment"
	"github.com/kongken/mono/internal/billing/ent/refund"
	billingv1 "github.com/kongken/mono/pkg/proto/billing/v1"
	"google.golang.org/protobuf/types/known/timestamppb"
)

// AdminService implements billing.v1.BillingAdminService. The billing-admin role is checked from the
// signed credential before any method runs (rpcauth, required_role).
type AdminService struct {
	billingv1.UnimplementedBillingAdminServiceServer
	core *core.Service
}

func NewAdminService(c *core.Service) *AdminService { return &AdminService{core: c} }

var refundStatusOut = map[refund.Status]billingv1.RefundStatus{
	refund.StatusRequested: billingv1.RefundStatus_REFUND_STATUS_REQUESTED,
	refund.StatusSubmitted: billingv1.RefundStatus_REFUND_STATUS_SUBMITTED,
	refund.StatusSucceeded: billingv1.RefundStatus_REFUND_STATUS_SUCCEEDED,
	refund.StatusFailed:    billingv1.RefundStatus_REFUND_STATUS_FAILED,
}

func (s *AdminService) out(p *ent.Payment) *billingv1.AdminPayment {
	out := &billingv1.AdminPayment{Payment: paymentOut(p), UserId: deref(p.UserID), ProviderSessionId: p.ProviderSessionID, ProviderPaymentId: p.ProviderPaymentID,
		Livemode: p.Livemode, CloseReason: p.CloseReason, RefundedMinor: p.RefundedMinor, DisputeStatus: p.DisputeStatus,
		Attention: core.Attention(p, s.core.Now()), Revision: p.Revision, CreatedAt: timestamppb.New(p.CreatedAt)}
	for _, r := range p.Edges.Refunds {
		out.Refunds = append(out.Refunds, &billingv1.AdminRefund{Id: r.ID, AmountMinor: r.AmountMinor, ReasonCode: r.ReasonCode, Note: r.Note, Status: refundStatusOut[r.Status],
			ProviderRefundId: r.ProviderRefundID, RequestedBy: r.RequestedBy, LastErrorCode: r.LastErrorCode, CreatedAt: timestamppb.New(r.CreatedAt), UpdatedAt: timestamppb.New(r.UpdatedAt)})
	}
	for _, r := range p.Edges.Settlements {
		out.Settlements = append(out.Settlements, &billingv1.AdminSettlement{Id: r.ID, Kind: kindOut[r.Kind], Attempts: int32(r.Attempts), Result: r.Result, Reason: r.Reason,
			NextRunAt: stamp(r.NextRunAt), AckedAt: stamp(r.AckedAt), CreatedAt: timestamppb.New(r.CreatedAt)})
	}
	return out
}

func (s *AdminService) payment(ctx context.Context, method, id string) (*billingv1.AdminPayment, error) {
	p, err := s.core.Payment(ctx, id)
	if err != nil {
		return nil, toStatus(ctx, method, err)
	}
	return s.out(p), nil
}

var statusIn = func() map[billingv1.PaymentStatus]payment.Status {
	out := map[billingv1.PaymentStatus]payment.Status{}
	for k, v := range statusOut {
		out[v] = k
	}
	return out
}()

func (s *AdminService) ListPayments(ctx context.Context, req *billingv1.ListPaymentsRequest) (*billingv1.ListPaymentsResponse, error) {
	list, next, err := s.core.ListPayments(ctx, core.PaymentFilter{Query: req.GetQuery(), Status: statusIn[req.GetStatus()], NeedsAttention: req.GetNeedsAttention(),
		PageSize: req.GetPageSize(), PageToken: req.GetPageToken()})
	if err != nil {
		return nil, toStatus(ctx, "ListPayments", err)
	}
	res := &billingv1.ListPaymentsResponse{NextPageToken: next}
	for _, p := range list {
		res.Payments = append(res.Payments, s.out(p))
	}
	return res, nil
}

func (s *AdminService) GetPayment(ctx context.Context, req *billingv1.BillingAdminServiceGetPaymentRequest) (*billingv1.BillingAdminServiceGetPaymentResponse, error) {
	p, err := s.payment(ctx, "GetPayment", req.GetPaymentId())
	if err != nil {
		return nil, err
	}
	return &billingv1.BillingAdminServiceGetPaymentResponse{Payment: p}, nil
}

func (s *AdminService) RefundPayment(ctx context.Context, req *billingv1.RefundPaymentRequest) (*billingv1.RefundPaymentResponse, error) {
	admin, err := caller(ctx)
	if err != nil {
		return nil, err
	}
	if err = s.core.RefundPayment(ctx, core.Admin(admin), req.GetPaymentId(), req.GetExpectedRevision(), req.GetNote()); err != nil {
		return nil, toStatus(ctx, "RefundPayment", err)
	}
	p, err := s.payment(ctx, "RefundPayment", req.GetPaymentId())
	if err != nil {
		return nil, err
	}
	return &billingv1.RefundPaymentResponse{Payment: p}, nil
}

func (s *AdminService) RetrySettlement(ctx context.Context, req *billingv1.RetrySettlementRequest) (*billingv1.RetrySettlementResponse, error) {
	admin, err := caller(ctx)
	if err != nil {
		return nil, err
	}
	id, err := s.core.RetrySettlement(ctx, core.Admin(admin), req.GetSettlementId())
	if err != nil {
		return nil, toStatus(ctx, "RetrySettlement", err)
	}
	p, err := s.payment(ctx, "RetrySettlement", id)
	if err != nil {
		return nil, err
	}
	return &billingv1.RetrySettlementResponse{Payment: p}, nil
}

func (s *AdminService) ListAuditLogs(ctx context.Context, req *billingv1.ListAuditLogsRequest) (*billingv1.ListAuditLogsResponse, error) {
	list, next, err := s.core.ListAudit(ctx, core.AuditFilter{Target: req.GetTarget(), Action: req.GetAction(), PageSize: req.GetPageSize(), PageToken: req.GetPageToken()})
	if err != nil {
		return nil, toStatus(ctx, "ListAuditLogs", err)
	}
	res := &billingv1.ListAuditLogsResponse{NextPageToken: next}
	for _, a := range list {
		res.Logs = append(res.Logs, &billingv1.AuditLog{Id: a.ID, ActorId: a.ActorID, ActorKind: string(a.ActorKind), Action: a.Action, Target: a.Target,
			Result: a.Result, CreatedAt: timestamppb.New(a.CreatedAt)})
	}
	return res, nil
}
