package schema

import (
	"entgo.io/ent"
	"entgo.io/ent/dialect/entsql"
	"entgo.io/ent/schema"
	"entgo.io/ent/schema/field"
	"entgo.io/ent/schema/index"
	"github.com/google/uuid"
)

// FlightReleaseAudit is the append-only record of one controlled flight catalog release operation: who
// (the configured publisher ID, never a token), what (publish, activate, rollback or sync), which
// versions and which SHA-256, and how it ended. A failed or partial operation is recorded too. The row
// holds opaque identifiers and short error classes only, no catalog content and no credential.
type FlightReleaseAudit struct{ ent.Schema }

func (FlightReleaseAudit) Annotations() []schema.Annotation {
	return []schema.Annotation{entsql.Annotation{Table: "bff_flight_release_audit"}}
}

func (FlightReleaseAudit) Fields() []ent.Field {
	return []ent.Field{
		field.String("id").DefaultFunc(uuid.NewString).Immutable(),
		// The configured publisher ID.
		field.String("actor").NotEmpty().Immutable(),
		// publish, activate, rollback or sync.
		field.String("action").NotEmpty().Immutable(),
		// ok, noop, partial (flight loaded the version but the pointer move failed: run sync) or failed.
		field.String("result").NotEmpty().Immutable(),
		// The version the operation acted on, and the one that was active before it.
		field.String("target_version_id").Default("").Immutable(),
		field.String("previous_version_id").Default("").Immutable(),
		field.String("sha256").Default("").Immutable(),
		// A short error class (a gRPC code name), never a service message.
		field.String("error_class").Default("").Immutable(),
		field.String("client_ip").Default("").Immutable(),
		field.String("request_id").Default("").Immutable(),
		field.Time("created_at").Default(now).Immutable(),
	}
}

func (FlightReleaseAudit) Indexes() []ent.Index {
	return []ent.Index{index.Fields("created_at").StorageKey("bff_flight_release_audit_created_at")}
}
