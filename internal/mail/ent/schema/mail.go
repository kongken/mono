// Package schema is the mail business database (migrations/mail). It holds plans, orders,
// mailboxes, the queue of changes Workspace still has to see, and the audit trail. It never holds
// a mailbox password, nor any subject, body or attachment of a mail.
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

// Plan is something an administrator can grant.
type Plan struct{ ent.Schema }

func (Plan) Annotations() []schema.Annotation {
	return table("plans", map[string]string{
		"plans_price_not_negative": "price_minor >= 0",
		"plans_max_mailboxes":      "max_mailboxes > 0",
		// Only a mailbox with a price in USD can be sold.
		"plans_sellable": "NOT (purchasable OR renewable) OR (kind = 'mailbox' AND currency = 'USD' AND price_minor > 0)",
	})
}

func (Plan) Fields() []ent.Field {
	return append([]ent.Field{
		id(),
		field.Enum("kind").Values("mailbox", "custom_domain").Immutable(),
		field.String("name").NotEmpty().MaxLen(80),
		// domain is a hosted mail domain: where mailboxes are created, or, for custom_domain,
		// the domain whose Workspace tenant hosts the user's own.
		field.String("domain").NotEmpty().MaxLen(253).Immutable(),
		// price_minor is the price of one year.
		field.Int64("price_minor").Default(0),
		field.String("currency").NotEmpty().MaxLen(3),
		field.Int("max_mailboxes").Default(1),
		field.Bool("active").Default(true),
		// purchasable and renewable let users buy and renew by themselves. Off until an
		// administrator turns them on, for the plans that existed before as well.
		field.Bool("purchasable").Default(false),
		field.Bool("renewable").Default(false),
		field.Int64("revision").Default(1),
	}, timestamps()...)
}

func (Plan) Edges() []ent.Edge {
	return []ent.Edge{edge.To("orders", Order.Type), edge.To("purchases", Purchase.Type)}
}

// Order is one grant: how long it runs and what the plan cost at that moment.
type Order struct{ ent.Schema }

func (Order) Annotations() []schema.Annotation {
	return table("orders", map[string]string{
		"orders_price_not_negative": "price_minor >= 0",
		"orders_period":             "expires_at > starts_at",
	})
}

func (Order) Fields() []ent.Field {
	return append([]ent.Field{
		id(),
		// user_id is the OzID account (a UUID); cleared when that account is closed.
		field.String("user_id").Optional().Nillable().MaxLen(36),
		field.String("plan_id").NotEmpty().MaxLen(36).Immutable(),
		field.Enum("kind").Values("mailbox", "custom_domain").Immutable(),
		field.Enum("status").Values("active", "expired", "cancelled").Default("active"),
		field.Int64("price_minor").Immutable(),
		field.String("currency").NotEmpty().MaxLen(3).Immutable(),
		field.Time("starts_at").Immutable(),
		field.Time("expires_at"),
		field.Int64("revision").Default(1),
	}, timestamps()...)
}

func (Order) Edges() []ent.Edge {
	return []ent.Edge{
		edge.From("plan", Plan.Type).Ref("orders").Field("plan_id").Unique().Required().Immutable(),
		edge.To("mailboxes", Mailbox.Type),
		edge.To("domains", Domain.Type),
		edge.To("purchases", Purchase.Type),
		edge.To("reminders", Reminder.Type),
	}
}

func (Order) Indexes() []ent.Index {
	return []ent.Index{index.Fields("user_id"), index.Fields("status", "expires_at")}
}

// Mailbox is one Workspace account and the user it belongs to.
type Mailbox struct{ ent.Schema }

func (Mailbox) Annotations() []schema.Annotation {
	return table("mailboxes", map[string]string{
		"mailboxes_email_lowercase": "email = lower(email)",
		// The address is free again only once the account is confirmed gone.
		"mailboxes_released_is_deleted": "(released_at IS NULL) = (status <> 'deleted')",
	})
}

func (Mailbox) Fields() []ent.Field {
	return append([]ent.Field{
		id(),
		field.String("order_id").NotEmpty().MaxLen(36).Immutable(),
		// domain_id is set for a mailbox on the user's own domain.
		field.String("domain_id").Optional().Nillable().MaxLen(36).Immutable(),
		// user_id is the owner; cleared when the OzID account is closed.
		field.String("user_id").Optional().Nillable().MaxLen(36),
		field.String("email").NotEmpty().MaxLen(320).Immutable(),
		// domain is the part of email after the @, for the per-domain account count.
		field.String("domain").NotEmpty().MaxLen(253).Immutable(),
		// given_name and family_name are the display name of the Workspace account.
		field.String("given_name").Default("").MaxLen(60),
		field.String("family_name").Default("").MaxLen(60),
		field.Enum("status").Values("provisioning", "failed", "active", "suspended", "expired", "cancelled", "deleted").Default("provisioning"),
		// provider_user_id is the immutable ID of the Workspace account, set once it exists.
		field.String("provider_user_id").Default("").MaxLen(64),
		// password_set_at says that, and when, the owner set a password. The password is never here.
		field.Time("password_set_at").Optional().Nillable(),
		field.Time("suspended_at").Optional().Nillable(),
		// delete_after is the earliest moment the Workspace account may be deleted.
		field.Time("delete_after").Optional().Nillable(),
		// auto_delete allows the deletion without a further confirmation: the owner closed their
		// account, or an administrator confirmed it.
		field.Bool("auto_delete").Default(false),
		field.Time("released_at").Optional().Nillable(),
		field.String("last_error_code").Default("").MaxLen(64),
		field.Int64("revision").Default(1),
	}, timestamps()...)
}

func (Mailbox) Edges() []ent.Edge {
	return []ent.Edge{
		edge.From("order", Order.Type).Ref("mailboxes").Field("order_id").Unique().Required().Immutable(),
		edge.From("own_domain", Domain.Type).Ref("mailboxes").Field("domain_id").Unique().Immutable(),
	}
}

func (Mailbox) Indexes() []ent.Index {
	return []ent.Index{
		index.Fields("email").Unique().Annotations(entsql.IndexWhere("released_at IS NULL")),
		index.Fields("domain").Annotations(entsql.IndexWhere("released_at IS NULL")),
		index.Fields("user_id"),
		index.Fields("domain_id"),
		index.Fields("status", "delete_after"),
		index.Fields("created_at", "id"),
	}
}

// Domain is a user's own mail domain, added to the Workspace of host_domain.
type Domain struct{ ent.Schema }

func (Domain) Annotations() []schema.Annotation {
	return table("domains", map[string]string{
		"domains_name_lowercase":      "name = lower(name)",
		"domains_released_is_deleted": "(released_at IS NULL) = (status <> 'deleted')",
		// A domain can only be in use after it was verified.
		"domains_active_is_verified": "status <> 'active' OR verified_at IS NOT NULL",
	})
}

func (Domain) Fields() []ent.Field {
	return append([]ent.Field{
		id(),
		field.String("order_id").NotEmpty().MaxLen(36).Immutable(),
		field.String("user_id").Optional().Nillable().MaxLen(36),
		field.String("name").NotEmpty().MaxLen(253).Immutable(),
		// host_domain is the hosted mail domain whose Workspace and administrator serve this one.
		field.String("host_domain").NotEmpty().MaxLen(253).Immutable(),
		field.Enum("status").Values("provisioning", "failed", "pending_dns", "active", "suspended", "expired", "cancelled", "deleted").Default("provisioning"),
		// verification_token is the public TXT value that proves control of the domain.
		field.String("verification_token").Default("").MaxLen(255),
		field.Time("verified_at").Optional().Nillable(),
		// provider_claimed_at is written right before the domain is added to Workspace, after a look
		// that did not find it there: a domain found later without it is somebody else's.
		field.Time("provider_claimed_at").Optional().Nillable(),
		field.Time("suspended_at").Optional().Nillable(),
		field.Time("delete_after").Optional().Nillable(),
		field.Bool("auto_delete").Default(false),
		field.Time("released_at").Optional().Nillable(),
		field.String("last_error_code").Default("").MaxLen(64),
		field.Int64("revision").Default(1),
	}, timestamps()...)
}

func (Domain) Edges() []ent.Edge {
	return []ent.Edge{
		edge.From("order", Order.Type).Ref("domains").Field("order_id").Unique().Required().Immutable(),
		edge.To("mailboxes", Mailbox.Type),
	}
}

func (Domain) Indexes() []ent.Index {
	return []ent.Index{
		index.Fields("name").Unique().Annotations(entsql.IndexWhere("released_at IS NULL")),
		index.Fields("order_id").Unique(),
		index.Fields("user_id"),
		index.Fields("status", "delete_after"),
		index.Fields("created_at", "id"),
	}
}

// Purchase is what a user buys and pays for: a new mailbox or more years for one. Its payment makes or
// extends an Order. While it
// waits for the payment it holds the address and one place of its domain. It knows the amount and
// the ID of the payment, and nothing about the payer or the payment processor.
type Purchase struct{ ent.Schema }

func (Purchase) Annotations() []schema.Annotation {
	return table("purchases", map[string]string{
		"purchases_amount_positive": "amount_minor > 0",
		"purchases_years":           "years BETWEEN 1 AND 10",
		"purchases_currency":        "currency = 'USD'",
		// What is delivered has an order, and a renewal always had one.
		"purchases_fulfilled_has_order": "status <> 'fulfilled' OR (order_id IS NOT NULL AND fulfilled_at IS NOT NULL)",
		"purchases_renewal_has_order":   "kind <> 'renew' OR order_id IS NOT NULL",
	})
}

func (Purchase) Fields() []ent.Field {
	return append([]ent.Field{
		id(),
		// user_id is the OzID account; cleared when that account is closed.
		field.String("user_id").Optional().Nillable().MaxLen(36),
		field.Enum("kind").Values("new", "renew").Immutable(),
		field.String("plan_id").NotEmpty().MaxLen(36).Immutable(),
		// order_id is the order to renew, or the one a new purchase led to.
		field.String("order_id").Optional().Nillable().MaxLen(36),
		field.String("local_part").NotEmpty().MaxLen(64).Immutable(),
		// domain is the plan's, for counting the reservations of a domain.
		field.String("domain").NotEmpty().MaxLen(253).Immutable(),
		field.Int("years").Immutable(),
		// amount_minor is fixed when the purchase is made; a later change of the plan does not reach it.
		field.Int64("amount_minor").Immutable(),
		field.String("currency").NotEmpty().MaxLen(3).Immutable(),
		field.Enum("status").Values("awaiting_payment", "fulfilled", "closed", "rejected", "refunded").Default("awaiting_payment"),
		// reason_code says why it was closed, rejected or refunded.
		field.String("reason_code").Default("").MaxLen(64),
		// reserved_until ends the reservation, whatever happened to the payment.
		field.Time("reserved_until").Immutable(),
		field.String("payment_id").Default("").MaxLen(36),
		field.Time("fulfilled_at").Optional().Nillable(),
		// period_starts_at and period_ends_at are the years this purchase added to its order.
		field.Time("period_starts_at").Optional().Nillable(),
		field.Time("period_ends_at").Optional().Nillable(),
		field.Int64("revision").Default(1),
	}, timestamps()...)
}

func (Purchase) Edges() []ent.Edge {
	return []ent.Edge{
		edge.From("plan", Plan.Type).Ref("purchases").Field("plan_id").Unique().Required().Immutable(),
		edge.From("order", Order.Type).Ref("purchases").Field("order_id").Unique(),
	}
}

func (Purchase) Indexes() []ent.Index {
	waiting := func(kind string) *entsql.IndexAnnotation {
		return entsql.IndexWhere("status = 'awaiting_payment' AND kind = '" + kind + "'")
	}
	return []ent.Index{
		// One unpaid purchase of a new mailbox per user and per address, one unpaid renewal per order.
		index.Fields("user_id").Unique().StorageKey("purchase_user_id_waiting").Annotations(waiting("new")),
		index.Fields("domain", "local_part").Unique().StorageKey("purchase_address_waiting").Annotations(waiting("new")),
		index.Fields("order_id").Unique().StorageKey("purchase_order_id_waiting").Annotations(waiting("renew")),
		index.Fields("payment_id").Unique().Annotations(entsql.IndexWhere("payment_id <> ''")),
		index.Fields("order_id", "fulfilled_at"),
		index.Fields("status", "reserved_until"),
		index.Fields("user_id", "created_at"),
	}
}

// Reminder is one mail about the end of an order: at most one per order, end and number of days. An
// order that was renewed has another end, so what was said about the old one does not matter any more.
type Reminder struct{ ent.Schema }

func (Reminder) Annotations() []schema.Annotation {
	return table("reminders", map[string]string{"reminders_days": "days IN (30, 7, 1)"})
}

func (Reminder) Fields() []ent.Field {
	return []ent.Field{
		id(),
		field.String("order_id").NotEmpty().MaxLen(36).Immutable(),
		// ends_at is the end of the order the reminder is about.
		field.Time("ends_at").Immutable(),
		field.Int("days").Immutable(),
		field.Time("lease_until").Optional().Nillable(),
		// sent_at is when the reminder was handed to the mail queue, or found to have no recipient.
		field.Time("sent_at").Optional().Nillable(),
		field.Time("created_at").Default(now).Immutable(),
	}
}

func (Reminder) Edges() []ent.Edge {
	return []ent.Edge{edge.From("order", Order.Type).Ref("reminders").Field("order_id").Unique().Required().Immutable()}
}

func (Reminder) Indexes() []ent.Index {
	return []ent.Index{index.Fields("order_id", "ends_at", "days").Unique()}
}

// ProviderJob is a change that Workspace still has to see. It is written in the transaction that
// decided the change and removed when the change is confirmed, so it survives a restart.
type ProviderJob struct{ ent.Schema }

func (ProviderJob) Annotations() []schema.Annotation { return table("provider_jobs", nil) }

func (ProviderJob) Fields() []ent.Field {
	return append([]ent.Field{
		id(),
		field.Enum("target_kind").Values("mailbox", "domain").Immutable(),
		field.String("target_id").NotEmpty().MaxLen(36).Immutable(),
		field.Enum("action").Values("provision", "sync", "delete").Immutable(),
		// generation grows whenever the job is requested again; a runner removes the row only at
		// the generation it started with, so a request made meanwhile is not lost.
		field.Int64("generation").Default(1),
		field.Int("attempts").Default(0),
		field.Time("next_run_at"),
		field.Time("lease_until").Optional().Nillable(),
		field.String("last_error_code").Default("").MaxLen(64),
	}, timestamps()...)
}

func (ProviderJob) Indexes() []ent.Index {
	return []ent.Index{
		index.Fields("target_kind", "target_id", "action").Unique(),
		index.Fields("next_run_at"),
	}
}

// AuditChange is one setting before and after a change. An address in it is shortened.
type AuditChange struct {
	Field  string `json:"field"`
	Before string `json:"before"`
	After  string `json:"after"`
}

// AuditLog records who did what to which record. target is "<kind>:<id>", never an address; the ID
// of a hosted domain is its name.
type AuditLog struct{ ent.Schema }

func (AuditLog) Annotations() []schema.Annotation { return table("audit_logs", nil) }

func (AuditLog) Fields() []ent.Field {
	return []ent.Field{
		id(),
		// actor_id is a user ID; empty for the service itself and once the account is closed.
		field.String("actor_id").Default("").MaxLen(36),
		field.Enum("actor_kind").Values("user", "admin", "system").Immutable(),
		field.String("action").NotEmpty().MaxLen(64).Immutable(),
		field.String("target").Default("").MaxLen(300).Immutable(),
		field.String("result").NotEmpty().MaxLen(64).Immutable(),
		// changes are the settings of a hosted domain that were changed; other records have none.
		field.JSON("changes", []AuditChange{}).Optional().Immutable(),
		field.Time("created_at").Default(now).Immutable(),
	}
}

func (AuditLog) Indexes() []ent.Index {
	return []ent.Index{index.Fields("created_at", "id"), index.Fields("target", "created_at"), index.Fields("actor_id")}
}

// Receipt makes granting and creating repeatable: the same mutation_id of the same actor
// answers with the record the first request made.
type Receipt struct{ ent.Schema }

func (Receipt) Annotations() []schema.Annotation { return table("mutation_receipts", nil) }

func (Receipt) Fields() []ent.Field {
	return []ent.Field{
		id(),
		field.String("actor_id").NotEmpty().MaxLen(36).Immutable(),
		field.String("mutation_id").NotEmpty().MaxLen(64).Immutable(),
		field.String("operation").NotEmpty().MaxLen(64).Immutable(),
		field.String("request_hash").NotEmpty().MaxLen(64).Immutable(),
		field.String("target_id").Default("").MaxLen(128),
		field.Time("created_at").Default(now).Immutable(),
	}
}

func (Receipt) Indexes() []ent.Index {
	return []ent.Index{index.Fields("actor_id", "mutation_id").Unique()}
}

// HostedDomain is a mail domain the operator offers, and the only place its settings are: who the
// directory calls act as, and how many accounts it may hold. Counting the accounts of a domain and
// registering one more happen under its row lock, so two grants cannot both take the last place.
//
// An unmanaged row is only a name: a domain that was removed, or one a version before the settings
// moved here locked. The service does not touch such a domain. Every default is that state, so that
// version can still add its rows while it runs next to this one.
type HostedDomain struct{ ent.Schema }

func (HostedDomain) Annotations() []schema.Annotation {
	return table("hosted_domains", map[string]string{
		"hosted_domains_managed_is_complete": "status = 'unmanaged' OR (admin_subject <> '' AND max_accounts > 0)",
	})
}

func (HostedDomain) Fields() []ent.Field {
	return []ent.Field{
		field.String("id").NotEmpty().MaxLen(253).Immutable().StorageKey("name"),
		// admin_subject is the address of the Workspace administrator the directory calls act as.
		field.String("admin_subject").Default("").MaxLen(320),
		// max_accounts limits the Workspace accounts on the domain.
		field.Int("max_accounts").Default(0),
		// disabled takes no new mailboxes, purchases, plans or custom domains; what exists goes on.
		field.Enum("status").Values("unmanaged", "enabled", "disabled").Default("unmanaged"),
		// revision keeps growing when a domain is removed and added again.
		field.Int64("revision").Default(1),
		field.Time("created_at").Default(now).Immutable(),
		// updated_at is empty on the rows of the version before.
		field.Time("updated_at").Optional().Nillable().UpdateDefault(now),
	}
}
