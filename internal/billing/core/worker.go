package core

import (
	"context"
	"log/slog"
	"sync"
	"time"

	"entgo.io/ent/dialect/sql"
	"github.com/kongken/mono/internal/billing/ent"
	"github.com/kongken/mono/internal/billing/ent/payment"
	"github.com/kongken/mono/internal/billing/ent/providerevent"
	"github.com/kongken/mono/internal/billing/ent/refund"
)

const (
	// checkLease is how long a worker owns a payment; one that died loses it afterwards. It also
	// makes sure that only one worker submits a refund.
	checkLease = 3 * time.Minute
	// checkTimeout ends one check well before its lease.
	checkTimeout = 2 * time.Minute
	checkBatch   = 4

	baseBackoff = 10 * time.Second
	maxBackoff  = 15 * time.Minute
	// unreachableAfter is how many failed checks in a row need an administrator.
	unreachableAfter = 6

	// An open page is asked about often while the payer is likely on it, then less often; and once
	// more right after it has ended.
	firstCheck    = time.Minute
	laterCheck    = 5 * time.Minute
	eagerFor      = 15 * time.Minute
	afterExpiry   = 15 * time.Second
	paidRecheck   = time.Minute
	refundRecheck = 6 * time.Hour

	// SweepInterval is the longest a due check waits when nothing wakes the worker.
	SweepInterval = 10 * time.Second
)

// Run works off due checks until ctx ends.
func (s *Service) Run(ctx context.Context) {
	ticker := time.NewTicker(SweepInterval)
	defer ticker.Stop()
	for {
		if err := s.Tick(ctx); err != nil && ctx.Err() == nil {
			slog.Error("billing: worker pass failed", "error", err)
		}
		select {
		case <-ctx.Done():
			return
		case <-ticker.C:
		case <-s.wake:
		}
	}
}

// Tick runs every check that is due. A check that has to be repeated is due later, so the loop ends.
func (s *Service) Tick(ctx context.Context) error {
	for {
		n, err := s.runChecks(ctx)
		if err != nil {
			return err
		}
		if n == 0 {
			return s.reportOverdue(ctx)
		}
	}
}

func (s *Service) runChecks(ctx context.Context) (int, error) {
	var due []*ent.Payment
	err := s.tx(ctx, func(tx *ent.Tx) error {
		now := s.time()
		var err error
		due, err = tx.Payment.Query().Where(payment.NextCheckAtLTE(now), payment.Or(payment.CheckLeaseUntilIsNil(), payment.CheckLeaseUntilLT(now))).
			Order(ent.Asc(payment.FieldNextCheckAt)).Limit(checkBatch).ForUpdate(sql.WithLockAction(sql.SkipLocked)).All(ctx)
		if err != nil || len(due) == 0 {
			return err
		}
		ids := make([]string, len(due))
		for i, p := range due {
			ids[i] = p.ID
		}
		return tx.Payment.Update().Where(payment.IDIn(ids...)).SetCheckLeaseUntil(now.Add(checkLease)).Exec(ctx)
	})
	if err != nil {
		return 0, err
	}
	var wg sync.WaitGroup
	for _, p := range due {
		wg.Go(func() { s.check(ctx, p) })
	}
	wg.Wait()
	return len(due), nil
}

// check asks Stripe about one payment and records the answer. The events that asked for it are
// marked as processed only then.
func (s *Service) check(ctx context.Context, p *ent.Payment) {
	attempt, cancel := context.WithTimeout(ctx, checkTimeout)
	defer cancel()
	events, err := s.db.ProviderEvent.Query().Where(providerevent.PaymentID(p.ID), providerevent.ProcessedAtIsNil()).IDs(attempt)
	if err == nil {
		err = s.refresh(attempt, p)
	}
	record, stop := context.WithTimeout(context.WithoutCancel(ctx), 10*time.Second)
	defer stop()
	if ferr := s.finish(record, p.ID, events, err); ferr != nil {
		slog.Error("billing: check result not recorded; it runs again after its lease", "payment", p.ID, "error", ferr)
	}
}

func (s *Service) refresh(ctx context.Context, p *ent.Payment) error {
	var err error
	switch {
	case p.ProviderSessionID == "":
		// The page was never handed out. Once it is over nobody can have paid it.
		if p.Status == payment.StatusCreated && !p.ExpiresAt.After(s.time()) {
			_, err = s.close(ctx, p.ID, closedNotOpened)
		}
		return err
	case p.Status == payment.StatusOpen && p.CloseRequested != "":
		p, err = s.end(ctx, p)
	case p.Status == payment.StatusCreated, p.Status == payment.StatusOpen, p.Status == payment.StatusClosed:
		sess, gerr := s.pay.GetSession(ctx, p.ProviderSessionID)
		if gerr != nil {
			return gerr
		}
		p, err = s.apply(ctx, p.ID, sess)
	}
	if err != nil {
		return err
	}
	if p.Status == payment.StatusPaid || p.Status == payment.StatusRefunded {
		return s.reconcile(ctx, p)
	}
	return nil
}

func backoff(attempts int) time.Duration {
	return min(baseBackoff<<min(max(attempts-1, 0), 10), maxBackoff)
}

// finish releases the payment and decides when to ask again. It looks at the payment as it is now,
// so a request made during the check is not lost.
func (s *Service) finish(ctx context.Context, id string, events []string, failure error) error {
	return s.tx(ctx, func(tx *ent.Tx) error {
		p, err := lockPayment(ctx, tx, id)
		if err != nil {
			return err
		}
		now := s.time()
		u := tx.Payment.UpdateOneID(id).ClearCheckLeaseUntil()
		if failure != nil {
			attempts := p.CheckAttempts + 1
			code := errorCode(failure)
			slog.Warn("billing: check will be repeated", "payment", id, "attempts", attempts, "code", code, "error", failure)
			if attempts == unreachableAfter || code == "provider_unauthorized" {
				slog.Error("billing: ALERT the state of a payment cannot be checked", "payment", id, "code", code)
			}
			if p.LastErrorCode != codeMismatch {
				u.SetLastErrorCode(code)
			}
			return u.SetCheckAttempts(attempts).SetNextCheckAt(now.Add(backoff(attempts))).Exec(ctx)
		}
		if len(events) > 0 {
			if err = tx.ProviderEvent.Update().Where(providerevent.IDIn(events...)).SetProcessedAt(now).Exec(ctx); err != nil {
				return err
			}
		}
		u.SetCheckAttempts(0)
		if p.LastErrorCode != codeMismatch {
			u.SetLastErrorCode("")
		}
		waiting, err := tx.ProviderEvent.Query().Where(providerevent.PaymentID(id), providerevent.ProcessedAtIsNil()).Exist(ctx)
		if err != nil {
			return err
		}
		if waiting {
			return u.SetNextCheckAt(now).Exec(ctx)
		}
		next, err := s.nextCheck(ctx, tx, p, now)
		if err != nil {
			return err
		}
		if next == nil {
			return u.ClearNextCheckAt().Exec(ctx)
		}
		return u.SetNextCheckAt(*next).Exec(ctx)
	})
}

// nextCheck is when Stripe is asked about p again, or nil when nothing about it is open.
func (s *Service) nextCheck(ctx context.Context, tx *ent.Tx, p *ent.Payment, now time.Time) (*time.Time, error) {
	at := func(t time.Time) (*time.Time, error) { return &t, nil }
	switch p.Status {
	case payment.StatusCreated:
		return at(maxTime(p.ExpiresAt, now.Add(firstCheck)))
	case payment.StatusOpen:
		if p.CloseRequested != "" {
			return at(now.Add(baseBackoff))
		}
		step := laterCheck
		if now.Sub(p.CreatedAt) < eagerFor {
			step = firstCheck
		}
		if end := p.ExpiresAt.Add(afterExpiry); now.Before(end) && now.Add(step).After(end) {
			return at(end)
		}
		return at(now.Add(step))
	case payment.StatusPaid, payment.StatusRefunded:
		r, err := activeRefund(ctx, tx, p.ID)
		if err != nil {
			return nil, err
		}
		switch {
		case r != nil && r.Status == refund.StatusRequested:
			return at(now)
		case r != nil && r.Status == refund.StatusSubmitted:
			// The longer it takes, the less often: from a minute up to every few hours.
			return at(now.Add(min(max(now.Sub(r.CreatedAt), paidRecheck), refundRecheck)))
		case p.PaidAt != nil && now.Sub(*p.PaidAt) < paidRecheck:
			// Once more, for a refund or dispute whose event came before the payment was known.
			return at(p.PaidAt.Add(paidRecheck))
		}
	}
	return nil, nil
}

func maxTime(a, b time.Time) time.Time {
	if a.After(b) {
		return a
	}
	return b
}
