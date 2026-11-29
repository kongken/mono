package schema

import (
	"entgo.io/ent"
	"entgo.io/ent/dialect/entsql"
	"entgo.io/ent/schema"
	"entgo.io/ent/schema/field"
	"entgo.io/ent/schema/index"
	"github.com/google/uuid"
)

// FileReleaseOutbox is a file claim the BFF still has to release at filesrv. The BFF
// orchestrates every media operation across a business service and filesrv without a
// shared transaction; whenever the business side no longer references a file (a record
// deleted, a confirmation that failed after the claim was made), the release is written
// here first and then retried until filesrv accepts it. ReleaseClaim is idempotent, so
// a repeated or concurrent attempt is harmless. The row holds three opaque references
// and no account, filename or file data.
type FileReleaseOutbox struct{ ent.Schema }

func (FileReleaseOutbox) Annotations() []schema.Annotation {
	return []schema.Annotation{entsql.Annotation{Table: "bff_file_release_outbox"}}
}

func (FileReleaseOutbox) Fields() []ent.Field {
	return []ent.Field{
		field.String("id").DefaultFunc(uuid.NewString).Immutable(),
		field.String("file_ref").NotEmpty().Immutable(),
		field.String("consumer").NotEmpty().Immutable(),
		field.String("consumer_ref").NotEmpty().Immutable(),
		field.Int("attempts").Default(0),
		// LastError is a short error class, never a service message.
		field.String("last_error").Default(""),
		// LeaseUntil lets one runner at a time deliver the row.
		field.Time("lease_until").Optional().Nillable(),
		field.Time("next_attempt_at").Default(now),
		field.Time("created_at").Default(now).Immutable(),
	}
}

func (FileReleaseOutbox) Indexes() []ent.Index {
	return []ent.Index{
		// One pending release per claim; enqueueing twice is a no-op.
		index.Fields("file_ref", "consumer", "consumer_ref").Unique(),
		index.Fields("next_attempt_at"),
	}
}
