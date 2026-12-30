package mail

import (
	"context"
	"errors"
	"log/slog"
	"sync"
	"time"

	"connectrpc.com/connect"
	"github.com/kongken/mono/internal/bff/billing"
	"github.com/kongken/mono/internal/bff/upstream"
	bffmailv1 "github.com/kongken/mono/pkg/proto/bff/mail/v1"
	"github.com/kongken/mono/pkg/proto/bff/mail/v1/bffmailv1connect"
	billingv1 "github.com/kongken/mono/pkg/proto/billing/v1"
	mailv1 "github.com/kongken/mono/pkg/proto/mail/v1"
	"google.golang.org/grpc"
	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/status"
)

// statusTimeout bounds the look whether billing answers.
const statusTimeout = 2 * time.Second

// Payments is what the purchases need besides the mail service. The zero value sells nothing: what was
// bought before stays visible.
type Payments struct {
	// Conn is the billing service.
	Conn grpc.ClientConnInterface
	// ReturnURL turns a path of OzMail into the address the browser comes back to. It is built from the
	// navigation registry; no address ever comes from a request.
	ReturnURL func(path string) (string, error)
}

// PurchasePath is the page of a purchase in OzMail; ReturnPath is where the checkout page leads after a
// payment. Both hold the ID of the purchase and nothing else.
func PurchasePath(id string) string { return "/purchases/" + id }
func ReturnPath(id string) string   { return "/purchases/" + id + "/return" }

// purchaseHandler puts together what mail knows about a purchase and billing about its payment. It
// opens and ends checkout pages; it never delivers anything.
type purchaseHandler struct {
	bffmailv1connect.UnimplementedPurchaseServiceHandler
	client    mailv1.PurchaseServiceClient
	payments  billingv1.PaymentServiceClient
	system    billingv1.SystemServiceClient
	returnURL func(string) (string, error)
}

func newPurchaseHandler(conn grpc.ClientConnInterface, p Payments) *purchaseHandler {
	h := &purchaseHandler{client: mailv1.NewPurchaseServiceClient(conn), returnURL: p.ReturnURL}
	if p.Conn != nil && p.ReturnURL != nil {
		h.payments, h.system = billingv1.NewPaymentServiceClient(p.Conn), billingv1.NewSystemServiceClient(p.Conn)
	}
	return h
}

// billingError keeps the reason of a refusal by billing.
func billingError(err error) error {
	out := upstream.ToConnect(billing.Service, err)
	var ce *connect.Error
	if reason := billingReason(err); reason != "" && errors.As(out, &ce) {
		return failure(ce.Code(), reason, ce.Message())
	}
	if status.Code(err) == codes.Unavailable {
		return failure(connect.CodeUnavailable, "billing_unavailable", "payments are unavailable; try again later")
	}
	return out
}

func billingReason(err error) string {
	for _, d := range status.Convert(err).Details() {
		if e, ok := d.(*billingv1.ErrorDetail); ok {
			return e.GetReason()
		}
	}
	return ""
}

// available reports whether billing can take a payment now.
func (h *purchaseHandler) available(ctx context.Context) bool {
	ctx, cancel := context.WithTimeout(ctx, statusTimeout)
	defer cancel()
	res, err := h.system.GetStatus(ctx, &billingv1.GetStatusRequest{})
	return err == nil && res.GetReady()
}

func (h *purchaseHandler) payment(ctx context.Context, purchaseID string) (*billingv1.Payment, error) {
	res, err := h.payments.GetPayment(ctx, &billingv1.GetPaymentRequest{Product: Service, Reference: purchaseID})
	return res.GetPayment(), err
}

// purchaseState combines both sides. Mail decides what was delivered; the payment only fills the time
// until mail has heard about it.
func purchaseState(p *mailv1.Purchase, pay billingv1.PaymentStatus) bffmailv1.PurchaseState {
	switch p.GetStatus() {
	case mailv1.PurchaseStatus_PURCHASE_STATUS_AWAITING_PAYMENT, mailv1.PurchaseStatus_PURCHASE_STATUS_CLOSED:
		switch pay {
		case billingv1.PaymentStatus_PAYMENT_STATUS_PAID:
			return bffmailv1.PurchaseState_PURCHASE_STATE_CONFIRMING
		case billingv1.PaymentStatus_PAYMENT_STATUS_REFUNDED:
			return bffmailv1.PurchaseState_PURCHASE_STATE_REFUNDED
		case billingv1.PaymentStatus_PAYMENT_STATUS_CLOSED:
			return bffmailv1.PurchaseState_PURCHASE_STATE_CLOSED
		}
		if p.GetStatus() == mailv1.PurchaseStatus_PURCHASE_STATUS_CLOSED {
			if pay == billingv1.PaymentStatus_PAYMENT_STATUS_OPEN {
				// The reservation is over, but Stripe has not said yet that nobody paid.
				return bffmailv1.PurchaseState_PURCHASE_STATE_CONFIRMING
			}
			return bffmailv1.PurchaseState_PURCHASE_STATE_CLOSED
		}
		return bffmailv1.PurchaseState_PURCHASE_STATE_AWAITING_PAYMENT
	case mailv1.PurchaseStatus_PURCHASE_STATUS_FULFILLED:
		if p.GetKind() == mailv1.PurchaseKind_PURCHASE_KIND_NEW &&
			(p.GetMailboxStatus() == mailv1.MailboxStatus_MAILBOX_STATUS_PROVISIONING || p.GetMailboxStatus() == mailv1.MailboxStatus_MAILBOX_STATUS_FAILED) {
			return bffmailv1.PurchaseState_PURCHASE_STATE_PROVISIONING
		}
		return bffmailv1.PurchaseState_PURCHASE_STATE_COMPLETED
	case mailv1.PurchaseStatus_PURCHASE_STATUS_REJECTED:
		return bffmailv1.PurchaseState_PURCHASE_STATE_REFUNDING
	case mailv1.PurchaseStatus_PURCHASE_STATUS_REFUNDED:
		return bffmailv1.PurchaseState_PURCHASE_STATE_REFUNDED
	}
	return bffmailv1.PurchaseState_PURCHASE_STATE_UNSPECIFIED
}

func purchaseOut(p *mailv1.Purchase, pay billingv1.PaymentStatus) *bffmailv1.Purchase {
	return &bffmailv1.Purchase{Id: p.GetId(), Kind: bffmailv1.PurchaseKind(p.GetKind()), State: purchaseState(p, pay), PlanId: p.GetPlanId(), PlanName: p.GetPlanName(),
		Email: p.GetEmail(), Years: p.GetYears(), AmountMinor: p.GetAmountMinor(), Currency: p.GetCurrency(), Reason: p.GetReason(), ReservedUntil: p.GetReservedUntil(),
		CreatedAt: p.GetCreatedAt(), FulfilledAt: p.GetFulfilledAt(), PeriodEndsAt: p.GetPeriodEndsAt(), MailboxId: p.GetMailboxId(),
		MailboxStatus: bffmailv1.MailboxStatus(p.GetMailboxStatus())}
}

// ranOut reports whether mail closed the purchase only because its time was over. It has not heard from
// billing then, so the money may still be on its way.
func ranOut(p *mailv1.Purchase) bool {
	return p.GetStatus() == mailv1.PurchaseStatus_PURCHASE_STATUS_CLOSED && p.GetReason() == "expired"
}

// view adds the state of the payment where it matters: until mail has settled the purchase. While the
// payment cannot be looked up, one that ran out is still being confirmed: nobody may be told that they
// were not charged, and led to pay again, before that is known.
func (h *purchaseHandler) view(ctx context.Context, p *mailv1.Purchase) *bffmailv1.Purchase {
	open := p.GetStatus() == mailv1.PurchaseStatus_PURCHASE_STATUS_AWAITING_PAYMENT || p.GetStatus() == mailv1.PurchaseStatus_PURCHASE_STATUS_CLOSED
	if h.payments == nil || !open {
		return purchaseOut(p, 0)
	}
	pay, err := h.payment(ctx, p.GetId())
	if err != nil && status.Code(err) != codes.NotFound {
		slog.Warn("the payment of a purchase cannot be looked up", "purchase", p.GetId(), "code", status.Code(err).String())
		if ranOut(p) {
			return purchaseOut(p, billingv1.PaymentStatus_PAYMENT_STATUS_OPEN)
		}
	}
	return purchaseOut(p, pay.GetStatus())
}

func (h *purchaseHandler) ListOffers(ctx context.Context, req *connect.Request[bffmailv1.ListOffersRequest]) (*connect.Response[bffmailv1.ListOffersResponse], error) {
	if h.payments == nil {
		return connect.NewResponse(&bffmailv1.ListOffersResponse{}), nil
	}
	res, err := h.client.ListOffers(ctx, &mailv1.ListOffersRequest{MailboxId: req.Msg.GetMailboxId()})
	if err != nil {
		return nil, mapError(err)
	}
	out := &bffmailv1.ListOffersResponse{Enabled: true, PaymentsAvailable: h.available(ctx)}
	for _, o := range res.GetOffers() {
		offer := &bffmailv1.Offer{PlanId: o.GetPlanId(), Name: o.GetName(), Domain: o.GetDomain(), PriceMinor: o.GetPriceMinor(), Currency: o.GetCurrency(),
			Available: o.GetAvailable(), UnavailableReason: o.GetUnavailableReason()}
		for _, t := range o.GetTerms() {
			offer.Terms = append(offer.Terms, &bffmailv1.OfferTerm{Years: t.GetYears(), AmountMinor: t.GetAmountMinor(), ExpiresAt: t.GetExpiresAt()})
		}
		out.Offers = append(out.Offers, offer)
	}
	return connect.NewResponse(out), nil
}

var errDisabled = failure(connect.CodeFailedPrecondition, "purchases_disabled", "nothing is sold here")

// checkout opens the page of an unpaid purchase, or finds the one that is open.
func (h *purchaseHandler) checkout(ctx context.Context, p *mailv1.Purchase) (*bffmailv1.Purchase, string, error) {
	if p.GetStatus() != mailv1.PurchaseStatus_PURCHASE_STATUS_AWAITING_PAYMENT {
		return h.view(ctx, p), "", nil
	}
	success, err := h.returnURL(ReturnPath(p.GetId()))
	if err != nil {
		return nil, "", connect.NewError(connect.CodeInternal, errors.New("internal error"))
	}
	cancel, err := h.returnURL(PurchasePath(p.GetId()))
	if err != nil {
		return nil, "", connect.NewError(connect.CodeInternal, errors.New("internal error"))
	}
	// The amount is the purchase's own; nothing of the browser's request reaches billing.
	res, err := h.payments.CreatePayment(ctx, &billingv1.CreatePaymentRequest{Product: Service, Reference: p.GetId(), AmountMinor: p.GetAmountMinor(), Currency: p.GetCurrency(),
		Description: p.GetPlanName(), SuccessUrl: success, CancelUrl: cancel, PayBy: p.GetReservedUntil()})
	if err != nil {
		if billingReason(err) == "payment_refused" {
			// Refused for good, and nobody ever saw a page: the place is free again.
			if _, cerr := h.client.CancelPurchase(ctx, &mailv1.CancelPurchaseRequest{PurchaseId: p.GetId()}); cerr != nil {
				slog.Warn("a refused purchase stays until its reservation ends", "purchase", p.GetId(), "code", status.Code(cerr).String())
			}
		}
		return nil, "", billingError(err)
	}
	return purchaseOut(p, res.GetPayment().GetStatus()), res.GetCheckoutUrl(), nil
}

func (h *purchaseHandler) CreatePurchase(ctx context.Context, req *connect.Request[bffmailv1.CreatePurchaseRequest]) (*connect.Response[bffmailv1.CreatePurchaseResponse], error) {
	if h.payments == nil {
		return nil, errDisabled
	}
	// Reserving a place nobody can pay for helps nobody.
	if !h.available(ctx) {
		return nil, failure(connect.CodeUnavailable, "billing_unavailable", "payments are unavailable; try again later")
	}
	m := req.Msg
	res, err := h.client.CreatePurchase(ctx, &mailv1.CreatePurchaseRequest{MutationId: m.GetMutationId(), Kind: mailv1.PurchaseKind(m.GetKind()), PlanId: m.GetPlanId(),
		LocalPart: m.GetLocalPart(), MailboxId: m.GetMailboxId(), Years: m.GetYears(), ExpectedAmountMinor: m.GetExpectedAmountMinor()})
	if err != nil {
		return nil, mapError(err)
	}
	p, url, err := h.checkout(ctx, res.GetPurchase())
	if err != nil {
		if connect.CodeOf(err) != connect.CodeUnavailable {
			return nil, err
		}
		// The purchase exists and its page can be opened again from it.
		p, url = purchaseOut(res.GetPurchase(), 0), ""
	}
	return connect.NewResponse(&bffmailv1.CreatePurchaseResponse{Purchase: p, CheckoutUrl: url}), nil
}

func (h *purchaseHandler) owned(ctx context.Context, id string) (*mailv1.Purchase, error) {
	res, err := h.client.GetPurchase(ctx, &mailv1.GetPurchaseRequest{PurchaseId: id})
	if err != nil {
		return nil, mapError(err)
	}
	return res.GetPurchase(), nil
}

func (h *purchaseHandler) GetPurchase(ctx context.Context, req *connect.Request[bffmailv1.GetPurchaseRequest]) (*connect.Response[bffmailv1.GetPurchaseResponse], error) {
	p, err := h.owned(ctx, req.Msg.GetPurchaseId())
	if err != nil {
		return nil, err
	}
	return connect.NewResponse(&bffmailv1.GetPurchaseResponse{Purchase: h.view(ctx, p)}), nil
}

func (h *purchaseHandler) ListPurchases(ctx context.Context, req *connect.Request[bffmailv1.ListPurchasesRequest]) (*connect.Response[bffmailv1.ListPurchasesResponse], error) {
	res, err := h.client.ListPurchases(ctx, &mailv1.ListPurchasesRequest{PageSize: req.Msg.GetPageSize(), PageToken: req.Msg.GetPageToken()})
	if err != nil {
		return nil, mapError(err)
	}
	out := &bffmailv1.ListPurchasesResponse{NextPageToken: res.GetNextPageToken(), Purchases: make([]*bffmailv1.Purchase, len(res.GetPurchases()))}
	var wg sync.WaitGroup
	for i, p := range res.GetPurchases() {
		// The others are settled: what mail says is final.
		if p.GetStatus() != mailv1.PurchaseStatus_PURCHASE_STATUS_AWAITING_PAYMENT && !ranOut(p) {
			out.Purchases[i] = purchaseOut(p, 0)
			continue
		}
		wg.Go(func() { out.Purchases[i] = h.view(ctx, p) })
	}
	wg.Wait()
	return connect.NewResponse(out), nil
}

func (h *purchaseHandler) ResumeCheckout(ctx context.Context, req *connect.Request[bffmailv1.ResumeCheckoutRequest]) (*connect.Response[bffmailv1.ResumeCheckoutResponse], error) {
	if h.payments == nil {
		return nil, errDisabled
	}
	p, err := h.owned(ctx, req.Msg.GetPurchaseId())
	if err != nil {
		return nil, err
	}
	out, url, err := h.checkout(ctx, p)
	if err != nil {
		return nil, err
	}
	return connect.NewResponse(&bffmailv1.ResumeCheckoutResponse{Purchase: out, CheckoutUrl: url}), nil
}

func (h *purchaseHandler) CancelPurchase(ctx context.Context, req *connect.Request[bffmailv1.CancelPurchaseRequest]) (*connect.Response[bffmailv1.CancelPurchaseResponse], error) {
	p, err := h.owned(ctx, req.Msg.GetPurchaseId())
	if err != nil {
		return nil, err
	}
	answer := func(p *bffmailv1.Purchase) (*connect.Response[bffmailv1.CancelPurchaseResponse], error) {
		return connect.NewResponse(&bffmailv1.CancelPurchaseResponse{Purchase: p}), nil
	}
	if p.GetStatus() != mailv1.PurchaseStatus_PURCHASE_STATUS_AWAITING_PAYMENT {
		return answer(h.view(ctx, p))
	}
	if h.payments == nil {
		return nil, errDisabled
	}
	// First the page, then the reservation: the place is given away only when it can no longer be paid for.
	res, err := h.payments.ClosePayment(ctx, &billingv1.ClosePaymentRequest{Product: Service, Reference: p.GetId()})
	switch {
	case status.Code(err) == codes.NotFound:
		// There never was a page.
	case err != nil:
		return nil, billingError(err)
	case res.GetPayment().GetStatus() == billingv1.PaymentStatus_PAYMENT_STATUS_OPEN:
		return nil, failure(connect.CodeFailedPrecondition, "payment_processing", "the payment is being processed")
	case res.GetPayment().GetStatus() != billingv1.PaymentStatus_PAYMENT_STATUS_CLOSED:
		return answer(purchaseOut(p, res.GetPayment().GetStatus())) // the payment was faster
	}
	done, err := h.client.CancelPurchase(ctx, &mailv1.CancelPurchaseRequest{PurchaseId: p.GetId()})
	if err != nil {
		return nil, mapError(err)
	}
	return answer(purchaseOut(done.GetPurchase(), 0))
}
