package mail

import (
	"context"

	"github.com/kongken/mono/internal/bff/billing"
	bffbillingv1 "github.com/kongken/mono/pkg/proto/bff/billing/v1"
	billingv1 "github.com/kongken/mono/pkg/proto/billing/v1"
	mailv1 "github.com/kongken/mono/pkg/proto/mail/v1"
	"google.golang.org/grpc"
	"google.golang.org/grpc/codes"
	"google.golang.org/grpc/status"
)

// Settlement tells the mail service what became of the payment of a purchase, with the BFF's background
// identity in ctx, and asks it about refunds, with the administrator's.
type Settlement struct {
	client mailv1.SettlementServiceClient
}

func NewSettlement(conn grpc.ClientConnInterface) *Settlement {
	return &Settlement{client: mailv1.NewSettlementServiceClient(conn)}
}

var settlementKind = map[billingv1.SettlementKind]mailv1.SettlementKind{
	billingv1.SettlementKind_SETTLEMENT_KIND_PAID:     mailv1.SettlementKind_SETTLEMENT_KIND_PAID,
	billingv1.SettlementKind_SETTLEMENT_KIND_CLOSED:   mailv1.SettlementKind_SETTLEMENT_KIND_CLOSED,
	billingv1.SettlementKind_SETTLEMENT_KIND_REFUNDED: mailv1.SettlementKind_SETTLEMENT_KIND_REFUNDED,
}

// An answer that is not in the map becomes UNSPECIFIED, which billing refuses: the result then stays
// where it is instead of being taken for delivered.
var settlementOutcome = map[mailv1.SettlementOutcome]billingv1.SettlementOutcome{
	mailv1.SettlementOutcome_SETTLEMENT_OUTCOME_DELIVERED: billingv1.SettlementOutcome_SETTLEMENT_OUTCOME_DELIVERED,
	mailv1.SettlementOutcome_SETTLEMENT_OUTCOME_REJECTED:  billingv1.SettlementOutcome_SETTLEMENT_OUTCOME_REJECTED,
	mailv1.SettlementOutcome_SETTLEMENT_OUTCOME_DEFERRED:  billingv1.SettlementOutcome_SETTLEMENT_OUTCOME_DEFERRED,
	mailv1.SettlementOutcome_SETTLEMENT_OUTCOME_MISMATCH:  billingv1.SettlementOutcome_SETTLEMENT_OUTCOME_MISMATCH,
}

func (s *Settlement) Settle(ctx context.Context, d billing.Delivery) (billingv1.SettlementOutcome, string, error) {
	res, err := s.client.SettlePurchase(ctx, &mailv1.SettlePurchaseRequest{PurchaseId: d.Reference, PaymentId: d.PaymentID, Kind: settlementKind[d.Kind],
		AmountMinor: d.AmountMinor, Currency: d.Currency, PayerGone: d.PayerGone})
	if err != nil {
		return 0, "", err
	}
	return settlementOutcome[res.GetOutcome()], res.GetReason(), nil
}

// RefundTerms asks mail about a purchase as the administrator who is signed in.
func (s *Settlement) RefundTerms(ctx context.Context, reference string) (*bffbillingv1.RefundTerms, error) {
	res, err := s.client.GetRefundTerms(ctx, &mailv1.GetRefundTermsRequest{PurchaseId: reference})
	if status.Code(err) == codes.NotFound {
		return nil, billing.ErrUnknownPurchase
	}
	if err != nil {
		return nil, err
	}
	return &bffbillingv1.RefundTerms{Known: true, Delivered: res.GetDelivered(), Renewal: res.GetRenewal(), Refundable: res.GetRefundable(),
		WithinPolicy: res.GetWithinPolicy(), PolicyEndsAt: res.GetPolicyEndsAt(), MailboxId: res.GetMailboxId()}, nil
}
