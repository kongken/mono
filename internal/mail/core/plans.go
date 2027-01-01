package core

import (
	"context"
	"regexp"
	"strings"
	"unicode/utf8"

	"entgo.io/ent/dialect/sql"
	"github.com/kongken/mono/internal/mail/ent"
	"github.com/kongken/mono/internal/mail/ent/plan"
)

// maxPlanMailboxes bounds max_mailboxes of a custom domain.
const maxPlanMailboxes = 1000

var currencyPattern = regexp.MustCompile(`^[A-Z]{3}$`)

// PlanInput are the fields of a plan an administrator chooses.
type PlanInput struct {
	Kind         plan.Kind
	Name         string
	Domain       string
	PriceMinor   int64
	Currency     string
	MaxMailboxes int
	Active       bool
	// Purchasable and Renewable open the plan for users. A new plan never has them.
	Purchasable bool
	Renewable   bool
}

// SaleCurrency is the only currency mailboxes are sold in.
const SaleCurrency = "USD"

// sellable refuses to sell anything but a mailbox with a price in USD. A custom domain is only ever
// granted by an administrator.
func (in *PlanInput) sellable() error {
	if !in.Purchasable && !in.Renewable {
		return nil
	}
	if in.Kind != plan.KindMailbox || in.Currency != SaleCurrency || in.PriceMinor <= 0 {
		return invalid("plan_not_sellable", "only a mailbox plan with a price in USD can be sold")
	}
	return nil
}

func (in *PlanInput) check() error {
	in.Name = strings.TrimSpace(in.Name)
	if n := utf8.RuneCountInString(in.Name); n < 1 || n > 40 {
		return invalid("invalid_plan_name", "the plan name must be 1-40 characters")
	}
	if in.PriceMinor < 0 {
		return invalid("invalid_price", "the price must not be negative")
	}
	if !currencyPattern.MatchString(in.Currency) {
		return invalid("invalid_currency", "the currency must be a three-letter code")
	}
	if in.Kind == plan.KindMailbox {
		in.MaxMailboxes = 1
	}
	if in.MaxMailboxes < 1 || in.MaxMailboxes > maxPlanMailboxes {
		return invalid("invalid_max_mailboxes", "max_mailboxes must be between 1 and 1000")
	}
	return nil
}

// ListPlans returns every plan, the active ones first.
func (s *Service) ListPlans(ctx context.Context) ([]*ent.Plan, error) {
	return s.db.Plan.Query().Order(ent.Desc(plan.FieldActive), ent.Asc(plan.FieldCreatedAt), ent.Asc(plan.FieldID)).All(ctx)
}

// CreatePlan adds a plan on a hosted domain.
func (s *Service) CreatePlan(ctx context.Context, a Actor, mutationID string, in PlanInput) (*ent.Plan, error) {
	id, err := s.createPlan(ctx, a, mutationID, in)
	if err != nil {
		return nil, s.refused(ctx, a, "plan.create", "", err)
	}
	return s.db.Plan.Get(ctx, id)
}

func (s *Service) createPlan(ctx context.Context, a Actor, mutationID string, in PlanInput) (string, error) {
	if plan.KindValidator(in.Kind) != nil {
		return "", invalid("invalid_plan_kind", "the plan kind is required")
	}
	if err := in.check(); err != nil {
		return "", err
	}
	hash := requestHash(in.Kind, in.Name, in.Domain, in.PriceMinor, in.Currency, in.MaxMailboxes)
	return s.once(ctx, a, mutationID, "plan.create", hash, func(tx *ent.Tx, id string) error {
		if _, err := lockOpenHost(ctx, tx, in.Domain); err != nil {
			return err
		}
		if err := tx.Plan.Create().SetID(id).SetKind(in.Kind).SetName(in.Name).SetDomain(in.Domain).SetPriceMinor(in.PriceMinor).
			SetCurrency(in.Currency).SetMaxMailboxes(in.MaxMailboxes).Exec(ctx); err != nil {
			return err
		}
		return writeAudit(ctx, tx.AuditLog, s.time(), a, "plan.create", planTarget(id), "ok")
	})
}

// UpdatePlan replaces the editable fields. Existing orders and unpaid purchases keep their price; a lower
// max_mailboxes only stops new mailboxes.
func (s *Service) UpdatePlan(ctx context.Context, a Actor, id string, expected int64, in PlanInput) (*ent.Plan, error) {
	if !validID(id) {
		return nil, ErrNotFound
	}
	err := s.tx(ctx, func(tx *ent.Tx) error {
		// Not FOR UPDATE: a settlement that holds the lock of the domain checks the plan as a foreign key,
		// while this waits for that domain below.
		p, err := tx.Plan.Query().Where(plan.ID(id)).ForUpdate(sql.WithLockClause("FOR NO KEY UPDATE")).Only(ctx)
		if ent.IsNotFound(err) {
			return ErrNotFound
		}
		if err != nil {
			return err
		}
		if p.Revision != expected {
			return conflictAt(p.Revision)
		}
		in.Kind = p.Kind
		if err = in.check(); err != nil {
			return err
		}
		if err = in.sellable(); err != nil {
			return err
		}
		if in.Active && !p.Active { // an active plan keeps its domain from being removed
			if _, err = lockHost(ctx, tx, p.Domain); err != nil {
				return err
			}
		}
		if err = tx.Plan.UpdateOneID(id).SetName(in.Name).SetPriceMinor(in.PriceMinor).SetCurrency(in.Currency).
			SetMaxMailboxes(in.MaxMailboxes).SetActive(in.Active).SetPurchasable(in.Purchasable).SetRenewable(in.Renewable).AddRevision(1).Exec(ctx); err != nil {
			return err
		}
		return writeAudit(ctx, tx.AuditLog, s.time(), a, "plan.update", planTarget(id), "ok")
	})
	if err != nil {
		return nil, s.refused(ctx, a, "plan.update", planTarget(id), err)
	}
	return s.db.Plan.Get(ctx, id)
}
