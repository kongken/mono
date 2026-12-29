package mail

import (
	"context"

	"github.com/kongken/mono/internal/bff/billing"
	billingv1 "github.com/kongken/mono/pkg/proto/billing/v1"
	mailv1 "github.com/kongken/mono/pkg/proto/mail/v1"
	"google.golang.org/grpc"
)

// Settlement tells the mail service what became of the payment of a purchase. ctx carries the BFF's
// background identity.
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
