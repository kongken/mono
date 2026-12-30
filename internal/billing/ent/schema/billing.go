// Package schema is the billing database (migrations/billing). It holds payments, their refunds,
// the webhook events already seen, the results products still have to confirm, and the audit
// trail. It never holds a card, a payer's name or address, a webhook's content, a checkout
// page's address or a Stripe key.
package schema

import (
	"time"

	"entgo.io/ent"
	"entgo.io/ent/dialect/entsql"
	"entgo.io/ent/schema"
	"entgo.io/ent/schema/edge"
	"entgo.io/ent/schema/field"
	"entgo.io/ent/schema/index"
	"github.com/google/uuid"
)

func now() time.Time { return time.Now().UTC() }

func newID() string { return uuid.NewString() }

// table names the table and adds its CHECK constraints.
func table(name string, checks map[string]string) []schema.Annotation {
	return []schema.Annotation{entsql.Annotation{Table: name, Checks: checks}}
}

func id() ent.Field {
	return field.String("id").DefaultFunc(newID).NotEmpty().MaxLen(36).Immutable()
}

func timestamps() []ent.Field {
	return []ent.Field{
		field.Time("created_at").Default(now).Immutable(),
		field.Time("updated_at").Default(now).UpdateDefault(now),
	}
}

// Payment is one Stripe collection for one reference of a product.
type Payment struct{ ent.Schema }

func (Payment) Annotations() []schema.Annotation {
	return table("payments", map[string]string{
		"payments_amount_positive": "amount_minor > 0",
		"payments_refunded_range":  "refunded_minor >= 0 AND refunded_minor <= amount_minor",
		// Money is only on record with the Stripe payment it came from.
		"payments_paid_is_known": "status NOT IN ('paid', 'refunded') OR (paid_at IS NOT NULL AND provider_payment_id <> '')",
		// A page that was handed out has a session.
		"payments_open_has_session": "status NOT IN ('open', 'paid', 'refunded') OR provider_session_id <> ''",
	})
}

func (Payment) Fields() []ent.Field {
	return append([]ent.Field{
		id(),
		// user_id is the OzID account (a UUID); cleared when that account is closed.
		field.String("user_id").Optional().Nillable().MaxLen(36),
		field.String("product").NotEmpty().MaxLen(32).Immutable(),
		// reference is the product's own ID of what is paid for.
		field.String("reference").NotEmpty().MaxLen(64).Immutable(),
		field.Int64("amount_minor").Immutable(),
		field.String("currency").NotEmpty().MaxLen(3).Immutable(),
		field.Enum("status").Values("created", "open", "paid", "closed", "refunded").Default("created"),
		field.String("close_reason").Default("").MaxLen(32),
		field.String("provider_session_id").Default("").MaxLen(255),
		field.String("provider_payment_id").Default("").MaxLen(255),
		field.Bool("livemode").Immutable(),
		// expires_at is when the checkout page ends. It is chosen once, so that repeating the
		// request to Stripe sends the same parameters.
		field.Time("expires_at").Immutable(),
		field.Time("paid_at").Optional().Nillable(),
		// close_requested asks the worker to end the checkout page as soon as Stripe answers.
		field.String("close_requested").Default("").MaxLen(32),
		// refunded_minor is what Stripe reports as refunded in total, whoever refunded it.
		field.Int64("refunded_minor").Default(0),
		field.String("dispute_status").Default("").MaxLen(32),
		field.String("last_error_code").Default("").MaxLen(64),
		// next_check_at is when Stripe is asked about this payment again; empty when nothing is open.
		field.Time("next_check_at").Optional().Nillable(),
		field.Int("check_attempts").Default(0),
		field.Time("check_lease_until").Optional().Nillable(),
		field.Int64("revision").Default(1),
	}, timestamps()...)
}

func (Payment) Edges() []ent.Edge {
	return []ent.Edge{edge.To("refunds", Refund.Type), edge.To("settlements", Settlement.Type), edge.To("events", ProviderEvent.Type)}
}

func (Payment) Indexes() []ent.Index {
	return []ent.Index{
		index.Fields("product", "reference").Unique(),
		index.Fields("provider_session_id").Unique().Annotations(entsql.IndexWhere("provider_session_id <> ''")),
		index.Fields("provider_payment_id").Unique().Annotations(entsql.IndexWhere("provider_payment_id <> ''")),
		index.Fields("user_id"),
		index.Fields("next_check_at"),
		index.Fields("status", "created_at"),
		index.Fields("created_at", "id"),
	}
}

// Refund is one full refund. A payment has at most one that has not failed, so a repeated request
// cannot send money back twice.
type Refund struct{ ent.Schema }

func (Refund) Annotations() []schema.Annotation {
	return table("refunds", map[string]string{"refunds_amount_positive": "amount_minor > 0"})
}

func (Refund) Fields() []ent.Field {
	return append([]ent.Field{
		id(),
		field.String("payment_id").NotEmpty().MaxLen(36).Immutable(),
		field.Int64("amount_minor").Immutable(),
		// reason_code is "admin", "external" or the product's reason for not delivering.
		field.String("reason_code").NotEmpty().MaxLen(64).Immutable(),
		field.String("note").Default("").MaxLen(1000).Immutable(),
		field.Enum("status").Values("requested", "submitted", "succeeded", "failed").Default("requested"),
		field.String("provider_refund_id").Default("").MaxLen(255),
		// requested_by is the administrator; empty for the service itself.
		field.String("requested_by").Default("").MaxLen(36).Immutable(),
		field.String("last_error_code").Default("").MaxLen(64),
	}, timestamps()...)
}

func (Refund) Edges() []ent.Edge {
	return []ent.Edge{edge.From("payment", Payment.Type).Ref("refunds").Field("payment_id").Unique().Required().Immutable()}
}

func (Refund) Indexes() []ent.Index {
	return []ent.Index{
		index.Fields("payment_id").Unique().StorageKey("refund_payment_id_unfailed").Annotations(entsql.IndexWhere("status <> 'failed'")),
		index.Fields("payment_id", "created_at"),
		index.Fields("status"),
	}
}

// ProviderEvent is a webhook event that was seen, so that a repeated delivery does nothing. The
// content is not kept: the worker asks Stripe for the current state instead.
type ProviderEvent struct{ ent.Schema }

func (ProviderEvent) Annotations() []schema.Annotation { return table("provider_events", nil) }

func (ProviderEvent) Fields() []ent.Field {
	return []ent.Field{
		field.String("id").NotEmpty().MaxLen(255).Immutable().StorageKey("event_id"),
		field.String("type").NotEmpty().MaxLen(64).Immutable(),
		field.String("payment_id").NotEmpty().MaxLen(36).Immutable(),
		// processed_at is when the state behind the event was fetched and applied.
		field.Time("processed_at").Optional().Nillable(),
		field.Time("created_at").Default(now).Immutable(),
	}
}

func (ProviderEvent) Edges() []ent.Edge {
	return []ent.Edge{edge.From("payment", Payment.Type).Ref("events").Field("payment_id").Unique().Required().Immutable()}
}

func (ProviderEvent) Indexes() []ent.Index {
	return []ent.Index{index.Fields("payment_id", "processed_at")}
}

// Settlement is a result the product has to confirm. It is written in the transaction that
// changed the payment and stays until the product has taken it, so no restart loses one.
type Settlement struct{ ent.Schema }

func (Settlement) Annotations() []schema.Annotation { return table("settlements", nil) }

func (Settlement) Fields() []ent.Field {
	return append([]ent.Field{
		id(),
		field.String("payment_id").NotEmpty().MaxLen(36).Immutable(),
		field.Enum("kind").Values("paid", "closed", "refunded").Immutable(),
		field.Int("attempts").Default(0),
		// next_run_at is empty for a result that waits for an administrator.
		field.Time("next_run_at").Optional().Nillable(),
		field.Time("lease_until").Optional().Nillable(),
		// result is the last answer: delivered, rejected, deferred, mismatch, or superseded by the
		// refund of the payment.
		field.String("result").Default("").MaxLen(32),
		field.String("reason").Default("").MaxLen(64),
		field.Time("acked_at").Optional().Nillable(),
	}, timestamps()...)
}

func (Settlement) Edges() []ent.Edge {
	return []ent.Edge{edge.From("payment", Payment.Type).Ref("settlements").Field("payment_id").Unique().Required().Immutable()}
}

func (Settlement) Indexes() []ent.Index {
	return []ent.Index{
		index.Fields("payment_id", "kind").Unique(),
		index.Fields("next_run_at").Annotations(entsql.IndexWhere("acked_at IS NULL")),
	}
}

// AuditLog records who did what to which record. target is "<kind>:<id>".
type AuditLog struct{ ent.Schema }

func (AuditLog) Annotations() []schema.Annotation { return table("audit_logs", nil) }

func (AuditLog) Fields() []ent.Field {
	return []ent.Field{
		id(),
		// actor_id is a user ID; empty for the service itself and once the account is closed.
		field.String("actor_id").Default("").MaxLen(36),
		field.Enum("actor_kind").Values("user", "admin", "system").Immutable(),
		field.String("action").NotEmpty().MaxLen(64).Immutable(),
		field.String("target").Default("").MaxLen(64).Immutable(),
		field.String("result").NotEmpty().MaxLen(64).Immutable(),
		field.Time("created_at").Default(now).Immutable(),
	}
}

func (AuditLog) Indexes() []ent.Index {
	return []ent.Index{index.Fields("created_at", "id"), index.Fields("target", "created_at"), index.Fields("actor_id")}
}
