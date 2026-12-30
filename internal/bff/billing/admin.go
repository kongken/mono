package billing

import (
	"context"
	"errors"
	"log/slog"
	"time"

	"connectrpc.com/connect"
	"github.com/kongken/mono/internal/bff/protorelay"
	"github.com/kongken/mono/internal/bff/session"
	"github.com/kongken/mono/internal/bff/upstream"
	bffbillingv1 "github.com/kongken/mono/pkg/proto/bff/billing/v1"
	"github.com/kongken/mono/pkg/proto/bff/billing/v1/bffbillingv1connect"
	billingv1 "github.com/kongken/mono/pkg/proto/billing/v1"
	"google.golang.org/grpc"
	"google.golang.org/grpc/status"
	"google.golang.org/protobuf/proto"
)

// ErrUnknownPurchase is what a product answers for a reference it does not know.
var ErrUnknownPurchase = errors.New("the product does not know the purchase")

// RefundPolicy is a product's word on refunding one of its purchases. The call is made as the
// administrator who asks, with their roles.
type RefundPolicy interface {
	RefundTerms(ctx context.Context, reference string) (*bffbillingv1.RefundTerms, error)
}

// adminHandler serves the console's payment section. Billing holds the records and carries refunds out;
// the product says whether a purchase may be refunded; what only the BFF knows is how long ago the
// administrator's password was checked.
type adminHandler struct {
	bffbillingv1connect.UnimplementedBillingAdminServiceHandler
	client   billingv1.BillingAdminServiceClient
	policies map[string]RefundPolicy
	now      func() time.Time
}

// NewAdmin builds the handler of bff.billing.v1.BillingAdminService. The caller mounts it inside the
// admin perimeter.
func NewAdmin(conn grpc.ClientConnInterface, policies map[string]RefundPolicy) bffbillingv1connect.BillingAdminServiceHandler {
	return &adminHandler{client: billingv1.NewBillingAdminServiceClient(conn), policies: policies, now: time.Now}
}

// failure is a refusal with the machine-readable reason the console acts on.
func failure(code connect.Code, reason, text string) error { return detailed(code, reason, text, 0) }

func detailed(code connect.Code, reason, text string, revision int64) error {
	err := connect.NewError(code, errors.New(text))
	if d, derr := connect.NewErrorDetail(&bffbillingv1.ErrorDetail{Reason: reason, CurrentRevision: revision}); derr == nil {
		err.AddDetail(d)
	}
	return err
}

// mapError keeps the reason of a refusal by billing and hides everything else.
func mapError(err error) error {
	out := upstream.ToConnect(Service, err)
	var ce *connect.Error
	if errors.As(out, &ce) {
		for _, d := range status.Convert(err).Details() {
			if e, ok := d.(*billingv1.ErrorDetail); ok {
				return detailed(ce.Code(), e.GetReason(), ce.Message(), e.GetCurrentRevision())
			}
		}
	}
	return out
}

// convert copies between messages of the same shape (see the contract test).
func convert(src, dst proto.Message) error {
	if err := protorelay.Convert(src, dst); err != nil {
		return connect.NewError(connect.CodeInternal, errors.New("internal error"))
	}
	return nil
}

func paymentOut(p *billingv1.AdminPayment) (*bffbillingv1.AdminPayment, error) {
	out := &bffbillingv1.AdminPayment{}
	return out, convert(p, out)
}

func (h *adminHandler) ListPayments(ctx context.Context, req *connect.Request[bffbillingv1.ListPaymentsRequest]) (*connect.Response[bffbillingv1.ListPaymentsResponse], error) {
	in, out := &billingv1.ListPaymentsRequest{}, &bffbillingv1.ListPaymentsResponse{}
	if err := convert(req.Msg, in); err != nil {
		return nil, err
	}
	res, err := h.client.ListPayments(ctx, in)
	if err != nil {
		return nil, mapError(err)
	}
	return connect.NewResponse(out), convert(res, out)
}

// terms asks the product of a payment. A nil answer without an error means the product cannot be asked now.
func (h *adminHandler) terms(ctx context.Context, p *billingv1.Payment) *bffbillingv1.RefundTerms {
	policy := h.policies[p.GetProduct()]
	if policy == nil {
		return nil
	}
	t, err := policy.RefundTerms(ctx, p.GetReference())
	if errors.Is(err, ErrUnknownPurchase) {
		// Paid for something that does not exist: nothing was given, so all of it can go back.
		return &bffbillingv1.RefundTerms{Refundable: true, WithinPolicy: true}
	}
	if err != nil {
		slog.Warn("the refund terms of a payment cannot be looked up", "payment", p.GetId(), "error", err)
		return nil
	}
	return t
}

func (h *adminHandler) payment(ctx context.Context, id string) (*billingv1.AdminPayment, error) {
	res, err := h.client.GetPayment(ctx, &billingv1.BillingAdminServiceGetPaymentRequest{PaymentId: id})
	if err != nil {
		return nil, mapError(err)
	}
	return res.GetPayment(), nil
}

func (h *adminHandler) GetPayment(ctx context.Context, req *connect.Request[bffbillingv1.GetPaymentRequest]) (*connect.Response[bffbillingv1.GetPaymentResponse], error) {
	p, err := h.payment(ctx, req.Msg.GetPaymentId())
	if err != nil {
		return nil, err
	}
	out, err := paymentOut(p)
	if err != nil {
		return nil, err
	}
	return connect.NewResponse(&bffbillingv1.GetPaymentResponse{Payment: out, Terms: h.terms(ctx, p.GetPayment())}), nil
}

func (h *adminHandler) RefundPayment(ctx context.Context, req *connect.Request[bffbillingv1.RefundPaymentRequest]) (*connect.Response[bffbillingv1.RefundPaymentResponse], error) {
	bs, ok := session.FromBrowser(ctx)
	if !ok {
		return nil, connect.NewError(connect.CodeUnauthenticated, errors.New("sign in required"))
	}
	if h.now().Sub(bs.AuthenticatedAt) > session.SensitiveAuthMaxAge {
		return nil, failure(connect.CodeFailedPrecondition, "reauth_required", "enter your password again to continue")
	}
	p, err := h.payment(ctx, req.Msg.GetPaymentId())
	if err != nil {
		return nil, err
	}
	switch t := h.terms(ctx, p.GetPayment()); {
	case t == nil:
		return nil, failure(connect.CodeUnavailable, "terms_unavailable", "the product cannot be asked about this purchase; try again later")
	case !t.GetRefundable():
		return nil, failure(connect.CodeFailedPrecondition, "not_latest_purchase", "only the latest purchase of an order can be refunded")
	case !t.GetWithinPolicy() && !req.Msg.GetConfirmOutsidePolicy():
		return nil, failure(connect.CodeFailedPrecondition, "outside_policy", "the refund policy does not cover this purchase any more; confirm to refund it all the same")
	}
	res, err := h.client.RefundPayment(ctx, &billingv1.RefundPaymentRequest{PaymentId: req.Msg.GetPaymentId(), ExpectedRevision: req.Msg.GetExpectedRevision(), Note: req.Msg.GetNote()})
	if err != nil {
		return nil, mapError(err)
	}
	out, err := paymentOut(res.GetPayment())
	if err != nil {
		return nil, err
	}
	return connect.NewResponse(&bffbillingv1.RefundPaymentResponse{Payment: out}), nil
}

func (h *adminHandler) RetrySettlement(ctx context.Context, req *connect.Request[bffbillingv1.RetrySettlementRequest]) (*connect.Response[bffbillingv1.RetrySettlementResponse], error) {
	res, err := h.client.RetrySettlement(ctx, &billingv1.RetrySettlementRequest{SettlementId: req.Msg.GetSettlementId()})
	if err != nil {
		return nil, mapError(err)
	}
	out, err := paymentOut(res.GetPayment())
	if err != nil {
		return nil, err
	}
	return connect.NewResponse(&bffbillingv1.RetrySettlementResponse{Payment: out}), nil
}

func (h *adminHandler) ListAuditLogs(ctx context.Context, req *connect.Request[bffbillingv1.ListAuditLogsRequest]) (*connect.Response[bffbillingv1.ListAuditLogsResponse], error) {
	in, out := &billingv1.ListAuditLogsRequest{}, &bffbillingv1.ListAuditLogsResponse{}
	if err := convert(req.Msg, in); err != nil {
		return nil, err
	}
	res, err := h.client.ListAuditLogs(ctx, in)
	if err != nil {
		return nil, mapError(err)
	}
	return connect.NewResponse(out), convert(res, out)
}
