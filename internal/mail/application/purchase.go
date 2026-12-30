package application

import (
	"context"

	"github.com/kongken/mono/internal/mail/core"
	"github.com/kongken/mono/internal/mail/ent"
	"github.com/kongken/mono/internal/mail/ent/purchase"
	"github.com/kongken/mono/internal/mail/limits"
	"github.com/kongken/mono/internal/platform/rpcauth"
	mailv1 "github.com/kongken/mono/pkg/proto/mail/v1"
	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/status"
	"google.golang.org/protobuf/types/known/timestamppb"
)

// PurchaseService implements mail.v1.PurchaseService for the signed-in user.
type PurchaseService struct {
	mailv1.UnimplementedPurchaseServiceServer
	core  *core.Service
	limit Limiter
}

func NewPurchaseService(c *core.Service, l Limiter) *PurchaseService {
	return &PurchaseService{core: c, limit: l}
}

var purchaseKindOut = map[purchase.Kind]mailv1.PurchaseKind{
	purchase.KindNew:   mailv1.PurchaseKind_PURCHASE_KIND_NEW,
	purchase.KindRenew: mailv1.PurchaseKind_PURCHASE_KIND_RENEW,
}

var purchaseKindIn = map[mailv1.PurchaseKind]purchase.Kind{
	mailv1.PurchaseKind_PURCHASE_KIND_NEW:   purchase.KindNew,
	mailv1.PurchaseKind_PURCHASE_KIND_RENEW: purchase.KindRenew,
}

var purchaseStatusOut = map[purchase.Status]mailv1.PurchaseStatus{
	purchase.StatusAwaitingPayment: mailv1.PurchaseStatus_PURCHASE_STATUS_AWAITING_PAYMENT,
	purchase.StatusFulfilled:       mailv1.PurchaseStatus_PURCHASE_STATUS_FULFILLED,
	purchase.StatusClosed:          mailv1.PurchaseStatus_PURCHASE_STATUS_CLOSED,
	purchase.StatusRejected:        mailv1.PurchaseStatus_PURCHASE_STATUS_REJECTED,
	purchase.StatusRefunded:        mailv1.PurchaseStatus_PURCHASE_STATUS_REFUNDED,
}

func (s *PurchaseService) out(p *ent.Purchase) *mailv1.Purchase {
	out := &mailv1.Purchase{Id: p.ID, Kind: purchaseKindOut[p.Kind], Status: purchaseStatusOut[p.Status], PlanId: p.PlanID, PlanName: p.Edges.Plan.Name,
		Email: p.LocalPart + "@" + p.Domain, Years: int32(p.Years), AmountMinor: p.AmountMinor, Currency: p.Currency, Reason: p.ReasonCode,
		ReservedUntil: timestamppb.New(p.ReservedUntil), CreatedAt: timestamppb.New(p.CreatedAt), FulfilledAt: stamp(p.FulfilledAt), PeriodEndsAt: stamp(p.PeriodEndsAt)}
	if o := p.Edges.Order; o != nil {
		for _, m := range o.Edges.Mailboxes { // an order of this kind has exactly one
			out.MailboxId, out.MailboxStatus = m.ID, statusOut[s.core.Status(m)]
		}
	}
	return out
}

func (s *PurchaseService) purchase(ctx context.Context, method, user, id string) (*mailv1.Purchase, error) {
	p, err := s.core.OwnedPurchase(ctx, user, id)
	if err != nil {
		return nil, toStatus(ctx, method, err)
	}
	return s.out(p), nil
}

func (s *PurchaseService) ListOffers(ctx context.Context, req *mailv1.ListOffersRequest) (*mailv1.ListOffersResponse, error) {
	user, err := caller(ctx)
	if err != nil {
		return nil, err
	}
	var offers []core.Offer
	if id := req.GetMailboxId(); id != "" {
		offers, err = s.core.RenewalOffer(ctx, user, id)
	} else {
		offers, err = s.core.Offers(ctx)
	}
	if err != nil {
		return nil, toStatus(ctx, "ListOffers", err)
	}
	res := &mailv1.ListOffersResponse{}
	for _, o := range offers {
		out := &mailv1.Offer{PlanId: o.Plan.ID, Name: o.Plan.Name, Domain: o.Plan.Domain, PriceMinor: o.Plan.PriceMinor, Currency: o.Plan.Currency,
			Available: o.Unavailable == "", UnavailableReason: o.Unavailable}
		for _, t := range o.Terms {
			out.Terms = append(out.Terms, &mailv1.OfferTerm{Years: int32(t.Years), AmountMinor: t.AmountMinor, ExpiresAt: timestamppb.New(t.ExpiresAt)})
		}
		res.Offers = append(res.Offers, out)
	}
	return res, nil
}

func (s *PurchaseService) CreatePurchase(ctx context.Context, req *mailv1.CreatePurchaseRequest) (*mailv1.CreatePurchaseResponse, error) {
	user, err := caller(ctx)
	if err != nil {
		return nil, err
	}
	if err = spend(ctx, s.limit, limits.Purchase, user); err != nil {
		return nil, toStatus(ctx, "CreatePurchase", err)
	}
	id, err := s.core.CreatePurchase(ctx, user, req.GetMutationId(), core.PurchaseInput{Kind: purchaseKindIn[req.GetKind()], PlanID: req.GetPlanId(),
		LocalPart: req.GetLocalPart(), MailboxID: req.GetMailboxId(), Years: int(req.GetYears()), ExpectedAmount: req.GetExpectedAmountMinor()})
	if err != nil {
		return nil, toStatus(ctx, "CreatePurchase", err)
	}
	p, err := s.purchase(ctx, "CreatePurchase", user, id)
	if err != nil {
		return nil, err
	}
	return &mailv1.CreatePurchaseResponse{Purchase: p}, nil
}

func (s *PurchaseService) GetPurchase(ctx context.Context, req *mailv1.GetPurchaseRequest) (*mailv1.GetPurchaseResponse, error) {
	user, err := caller(ctx)
	if err != nil {
		return nil, err
	}
	p, err := s.purchase(ctx, "GetPurchase", user, req.GetPurchaseId())
	if err != nil {
		return nil, err
	}
	return &mailv1.GetPurchaseResponse{Purchase: p}, nil
}

func (s *PurchaseService) ListPurchases(ctx context.Context, req *mailv1.ListPurchasesRequest) (*mailv1.ListPurchasesResponse, error) {
	user, err := caller(ctx)
	if err != nil {
		return nil, err
	}
	list, next, err := s.core.ListPurchases(ctx, user, req.GetPageSize(), req.GetPageToken())
	if err != nil {
		return nil, toStatus(ctx, "ListPurchases", err)
	}
	res := &mailv1.ListPurchasesResponse{NextPageToken: next}
	for _, p := range list {
		res.Purchases = append(res.Purchases, s.out(p))
	}
	return res, nil
}

func (s *PurchaseService) CancelPurchase(ctx context.Context, req *mailv1.CancelPurchaseRequest) (*mailv1.CancelPurchaseResponse, error) {
	user, err := caller(ctx)
	if err != nil {
		return nil, err
	}
	if err = s.core.CancelPurchase(ctx, user, req.GetPurchaseId()); err != nil {
		return nil, toStatus(ctx, "CancelPurchase", err)
	}
	p, err := s.purchase(ctx, "CancelPurchase", user, req.GetPurchaseId())
	if err != nil {
		return nil, err
	}
	return &mailv1.CancelPurchaseResponse{Purchase: p}, nil
}

// SettlementService implements mail.v1.SettlementService.
type SettlementService struct {
	mailv1.UnimplementedSettlementServiceServer
	core *core.Service
}

func NewSettlementService(c *core.Service) *SettlementService { return &SettlementService{core: c} }

var settlementKindIn = map[mailv1.SettlementKind]core.SettlementKind{
	mailv1.SettlementKind_SETTLEMENT_KIND_PAID:     core.PaymentPaid,
	mailv1.SettlementKind_SETTLEMENT_KIND_CLOSED:   core.PaymentClosed,
	mailv1.SettlementKind_SETTLEMENT_KIND_REFUNDED: core.PaymentRefunded,
}

var outcomeOut = map[core.Outcome]mailv1.SettlementOutcome{
	core.Delivered: mailv1.SettlementOutcome_SETTLEMENT_OUTCOME_DELIVERED,
	core.Rejected:  mailv1.SettlementOutcome_SETTLEMENT_OUTCOME_REJECTED,
	core.Deferred:  mailv1.SettlementOutcome_SETTLEMENT_OUTCOME_DEFERRED,
	core.Mismatch:  mailv1.SettlementOutcome_SETTLEMENT_OUTCOME_MISMATCH,
}

// SettlePurchase is for the BFF's background identity only: the role is checked before any method
// runs, and here the subject, which no user can have.
func (s *SettlementService) SettlePurchase(ctx context.Context, req *mailv1.SettlePurchaseRequest) (*mailv1.SettlePurchaseResponse, error) {
	if !rpcauth.IsWorker(ctx) {
		return nil, status.Error(codes.PermissionDenied, "for background work only")
	}
	outcome, reason, err := s.core.SettlePurchase(ctx, core.Settlement{PurchaseID: req.GetPurchaseId(), PaymentID: req.GetPaymentId(), Kind: settlementKindIn[req.GetKind()],
		AmountMinor: req.GetAmountMinor(), Currency: req.GetCurrency(), PayerGone: req.GetPayerGone()})
	if err != nil {
		return nil, toStatus(ctx, "SettlePurchase", err)
	}
	return &mailv1.SettlePurchaseResponse{Outcome: outcomeOut[outcome], Reason: reason}, nil
}

// GetRefundTerms is for the administrators of payments; the billing-admin role is checked from the
// signed credential before it runs.
func (s *SettlementService) GetRefundTerms(ctx context.Context, req *mailv1.GetRefundTermsRequest) (*mailv1.GetRefundTermsResponse, error) {
	t, err := s.core.RefundTerms(ctx, req.GetPurchaseId())
	if err != nil {
		return nil, toStatus(ctx, "GetRefundTerms", err)
	}
	return &mailv1.GetRefundTermsResponse{Delivered: t.Delivered, Renewal: t.Renewal, Refundable: t.Refundable, WithinPolicy: t.WithinPolicy,
		PolicyEndsAt: stamp(t.PolicyEndsAt), MailboxId: t.MailboxID}, nil
}

// ReminderService implements mail.v1.ReminderService for the BFF's background identity.
type ReminderService struct {
	mailv1.UnimplementedReminderServiceServer
	core *core.Service
}

func NewReminderService(c *core.Service) *ReminderService { return &ReminderService{core: c} }

func (s *ReminderService) ClaimReminders(ctx context.Context, req *mailv1.ClaimRemindersRequest) (*mailv1.ClaimRemindersResponse, error) {
	if !rpcauth.IsWorker(ctx) {
		return nil, status.Error(codes.PermissionDenied, "for background work only")
	}
	list, err := s.core.ClaimReminders(ctx, int(req.GetLimit()))
	if err != nil {
		return nil, toStatus(ctx, "ClaimReminders", err)
	}
	res := &mailv1.ClaimRemindersResponse{}
	for _, r := range list {
		res.Reminders = append(res.Reminders, &mailv1.Reminder{Id: r.ID, UserId: r.UserID, DaysLeft: int32(r.DaysLeft)})
	}
	return res, nil
}

func (s *ReminderService) AckReminder(ctx context.Context, req *mailv1.AckReminderRequest) (*mailv1.AckReminderResponse, error) {
	if !rpcauth.IsWorker(ctx) {
		return nil, status.Error(codes.PermissionDenied, "for background work only")
	}
	if err := s.core.AckReminder(ctx, req.GetReminderId()); err != nil {
		return nil, toStatus(ctx, "AckReminder", err)
	}
	return &mailv1.AckReminderResponse{}, nil
}
