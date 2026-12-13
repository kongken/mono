package schema

import (
	"entgo.io/ent"
	"entgo.io/ent/dialect/entsql"
	"entgo.io/ent/schema"
	"entgo.io/ent/schema/edge"
	"entgo.io/ent/schema/field"
	"entgo.io/ent/schema/index"
	"github.com/google/uuid"
)

// The system artifact tables are a separate model from files: no owner, no claims, no
// per-user quota and no link to file_cleanup_objects, so neither the user attachment
// paths nor the account deletion workflow can ever reach them.

// SystemArtifact is one immutable, versioned artifact (such as the processed airport
// catalog). Its bytes live in one S3 object whose key is random and opaque.
type SystemArtifact struct{ ent.Schema }

func (SystemArtifact) Annotations() []schema.Annotation {
	return []schema.Annotation{entsql.Annotation{Table: "system_artifacts"}}
}

func (SystemArtifact) Fields() []ent.Field {
	return []ent.Field{
		field.String("id").DefaultFunc(uuid.NewString).Immutable(),
		// sav_ + 26 lowercase hex digits; the version ID callers see.
		field.String("version_id").NotEmpty().Immutable(),
		field.String("artifact_type").NotEmpty().Immutable(),
		// Position in the artifact type's history, assigned at publication; never reused.
		field.Int64("sequence").Positive().Immutable(),
		field.String("object_key").NotEmpty().Immutable(),
		field.Int64("size_bytes").Positive().Immutable(),
		// SHA-256 of the final bytes, lowercase hex.
		field.String("sha256").NotEmpty().Immutable(),
		// pending (reserved, object not yet verified), verified (visible), purging (expired, being removed).
		field.Enum("state").Values("pending", "verified", "purging").Default("pending"),
		// The release identity that published it, e.g. "release:platform-release".
		field.String("publisher").NotEmpty().Immutable(),
		field.Time("published_at").Default(now).Immutable(),
		field.Time("retain_until"),
	}
}

func (SystemArtifact) Edges() []ent.Edge {
	return []ent.Edge{edge.To("flight_catalog", FlightCatalogSnapshot.Type).Unique().Annotations(entsql.OnDelete(entsql.Cascade))}
}

func (SystemArtifact) Indexes() []ent.Index {
	return []ent.Index{
		index.Fields("version_id").Unique(),
		index.Fields("artifact_type", "sequence").Unique(),
		// The same bytes are one version: this is what makes publication idempotent.
		index.Fields("artifact_type", "sha256").Unique(),
		index.Fields("state", "retain_until"),
	}
}

// FlightCatalogSnapshot holds what a flight airport catalog document says about itself, next to the
// generic artifact row.
type FlightCatalogSnapshot struct{ ent.Schema }

func (FlightCatalogSnapshot) Annotations() []schema.Annotation {
	return []schema.Annotation{entsql.Annotation{Table: "flight_catalog_snapshots"}}
}

func (FlightCatalogSnapshot) Fields() []ent.Field {
	return []ent.Field{
		field.String("id").DefaultFunc(uuid.NewString).Immutable(),
		field.String("artifact_id").NotEmpty().Immutable(),
		field.Int("catalog_schema_version").Positive().Immutable(),
		field.String("source_name").NotEmpty().Immutable(),
		// Unknown stays NULL: filesrv never invents provenance.
		field.String("source_url").Optional().Nillable().Immutable(),
		field.String("source_version").Optional().Nillable().Immutable(),
		field.String("snapshot_date").Optional().Nillable().Immutable(),
		field.String("retrieved_at").Optional().Nillable().Immutable(),
		field.String("license").NotEmpty().Immutable(),
		field.String("license_note").Optional().Nillable().Immutable(),
		// source.input_sha256 inside the JSON: the importer's input hash, not the artifact's.
		field.String("input_sha256").NotEmpty().Immutable(),
		field.Int("airport_count").Positive().Immutable(),
	}
}

func (FlightCatalogSnapshot) Edges() []ent.Edge {
	return []ent.Edge{edge.From("artifact", SystemArtifact.Type).Ref("flight_catalog").Field("artifact_id").Unique().Required().Immutable()}
}

// SystemArtifactPointer says which version of an artifact type is active. It is also the row the
// publisher locks to assign sequences and to move the pointer, so concurrent operators serialize.
type SystemArtifactPointer struct{ ent.Schema }

func (SystemArtifactPointer) Annotations() []schema.Annotation {
	return []schema.Annotation{entsql.Annotation{Table: "system_artifact_pointers"}}
}

func (SystemArtifactPointer) Fields() []ent.Field {
	return []ent.Field{
		field.String("id").DefaultFunc(uuid.NewString).Immutable(),
		field.String("artifact_type").NotEmpty().Immutable(),
		field.Int64("last_sequence").Default(0),
		// version_id values; empty when nothing is active / nothing to roll back to.
		field.String("active_version_id").Default(""),
		field.String("previous_version_id").Default(""),
		field.String("updated_by").Default(""),
		field.Time("updated_at").Default(now).UpdateDefault(now),
	}
}

func (SystemArtifactPointer) Indexes() []ent.Index {
	return []ent.Index{index.Fields("artifact_type").Unique()}
}

// SystemArtifactEvent is the append-only history of publications, pointer moves and purges.
type SystemArtifactEvent struct{ ent.Schema }

func (SystemArtifactEvent) Annotations() []schema.Annotation {
	return []schema.Annotation{entsql.Annotation{Table: "system_artifact_events"}}
}

func (SystemArtifactEvent) Fields() []ent.Field {
	return []ent.Field{
		field.String("id").DefaultFunc(uuid.NewString).Immutable(),
		field.String("artifact_type").NotEmpty().Immutable(),
		// publish, activate, rollback or purge.
		field.String("action").NotEmpty().Immutable(),
		field.String("version_id").NotEmpty().Immutable(),
		field.String("from_version_id").Default("").Immutable(),
		field.String("sha256").Default("").Immutable(),
		field.String("actor").Default("").Immutable(),
		field.Time("created_at").Default(now).Immutable(),
	}
}

func (SystemArtifactEvent) Indexes() []ent.Index {
	return []ent.Index{index.Fields("artifact_type", "created_at")}
}
