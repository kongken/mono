package billing

import (
	"context"
	"errors"
	"log/slog"
	"sync"
	"time"

	"github.com/kongken/mono/internal/bff/usersrv"
	"github.com/kongken/mono/internal/platform/rpcauth"
	billingv1 "github.com/kongken/mono/pkg/proto/billing/v1"
	"google.golang.org/grpc"
)

// SettleInterval is how often the BFF asks billing for results.
const SettleInterval = 3 * time.Second

const (
	claimLimit = 20
	// deliverTimeout ends one delivery well before billing's lease on it.
	deliverTimeout = 30 * time.Second
	deliverAtOnce  = 4
)

// Delivery is one result a product has to be told about.
type Delivery struct {
	Kind        billingv1.SettlementKind
	PaymentID   string
	Reference   string
	AmountMinor int64
	Currency    string
	// PayerGone: the account that paid is closed or being closed.
	PayerGone bool
}

// Product takes the results of the payments made for it. It can be told the same thing twice, and in
// any order.
type Product interface {
	Settle(ctx context.Context, d Delivery) (outcome billingv1.SettlementOutcome, reason string, err error)
}

// Accounts answers whether an OzID account exists and is active.
type Accounts interface {
	AuthState(ctx context.Context, userID string) (usersrv.AuthState, error)
}

// Settler carries results from billing to the products and the answers back. It keeps nothing itself:
// a BFF that stops in the middle loses its lease at billing, and any BFF repeats the delivery.
type Settler struct {
	client   billingv1.PaymentServiceClient
	accounts Accounts
	products map[string]Product
}

func NewSettler(conn grpc.ClientConnInterface, accounts Accounts, products map[string]Product) *Settler {
	return &Settler{client: billingv1.NewPaymentServiceClient(conn), accounts: accounts, products: products}
}

// Run delivers results until ctx ends.
func (s *Settler) Run(ctx context.Context, interval time.Duration) {
	ticker := time.NewTicker(interval)
	defer ticker.Stop()
	for {
		// A full batch may have left more behind; a result that is not final is due later.
		for {
			n, err := s.RunOnce(ctx)
			if err != nil && ctx.Err() == nil {
				slog.Warn("billing settlements", "error", err)
			}
			if err != nil || n < claimLimit {
				break
			}
		}
		select {
		case <-ctx.Done():
			return
		case <-ticker.C:
		}
	}
}

// RunOnce claims the due results and delivers them. It returns how many it claimed.
func (s *Settler) RunOnce(ctx context.Context) (int, error) {
	names := make([]string, 0, len(s.products))
	for name := range s.products {
		names = append(names, name)
	}
	claim, cancel := context.WithTimeout(rpcauth.WithWorker(ctx), 10*time.Second)
	defer cancel()
	res, err := s.client.ClaimSettlements(claim, &billingv1.ClaimSettlementsRequest{Products: names, Limit: claimLimit})
	if err != nil {
		return 0, err
	}
	var wg sync.WaitGroup
	slots := make(chan struct{}, deliverAtOnce)
	for _, item := range res.GetSettlements() {
		slots <- struct{}{}
		wg.Go(func() {
			defer func() { <-slots }()
			s.deliver(ctx, item)
		})
	}
	wg.Wait()
	return len(res.GetSettlements()), nil
}

func (s *Settler) deliver(ctx context.Context, item *billingv1.Settlement) {
	ctx, cancel := context.WithTimeout(rpcauth.WithWorker(ctx), deliverTimeout)
	defer cancel()
	outcome, reason := s.settle(ctx, item)
	// The answer is worth sending even when the BFF is told to stop now.
	ack, stop := context.WithTimeout(context.WithoutCancel(ctx), 10*time.Second)
	defer stop()
	if _, err := s.client.AckSettlement(ack, &billingv1.AckSettlementRequest{SettlementId: item.GetId(), Outcome: outcome, Reason: reason}); err != nil {
		slog.Warn("settlement not acknowledged; it is delivered again", "settlement", item.GetId(), "error", err)
	}
}

func (s *Settler) settle(ctx context.Context, item *billingv1.Settlement) (billingv1.SettlementOutcome, string) {
	const later = billingv1.SettlementOutcome_SETTLEMENT_OUTCOME_DEFERRED
	pay := item.GetPayment()
	product := s.products[pay.GetProduct()]
	if product == nil {
		return later, "product_missing"
	}
	d := Delivery{Kind: item.GetKind(), PaymentID: pay.GetId(), Reference: pay.GetReference(), AmountMinor: pay.GetAmountMinor(), Currency: pay.GetCurrency()}
	if d.Kind == billingv1.SettlementKind_SETTLEMENT_KIND_PAID {
		// Closing an account removes it from the payment; a request that was under way at that moment
		// may still have made one. Nothing may be delivered to an account that is gone.
		gone, err := s.payerGone(ctx, item.GetUserId())
		if err != nil {
			slog.Warn("settlement waits: the account of the payer cannot be checked", "settlement", item.GetId(), "error", err)
			return later, "account_unknown"
		}
		d.PayerGone = gone
	}
	outcome, reason, err := product.Settle(ctx, d)
	if err != nil {
		slog.Warn("settlement not delivered; it is tried again", "settlement", item.GetId(), "product", pay.GetProduct(), "error", err)
		return later, "product_unavailable"
	}
	return outcome, reason
}

func (s *Settler) payerGone(ctx context.Context, userID string) (bool, error) {
	if userID == "" {
		return true, nil
	}
	state, err := s.accounts.AuthState(ctx, userID)
	if errors.Is(err, usersrv.ErrNotFound) {
		return true, nil
	}
	if err != nil {
		return false, err
	}
	return state.Status == usersrv.StatusDeleting, nil
}
