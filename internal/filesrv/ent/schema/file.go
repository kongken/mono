// Package schema defines the filesrv database: the only place that knows which
// S3 objects exist, who owns them and which business records still use them.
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

// File is one uploaded file. The three object keys are random and opaque: they
// carry no user, namespace or file name, so a cleanup queue built from them
// holds no personal data.
type File struct{ ent.Schema }

func (File) Annotations() []schema.Annotation {
	return []schema.Annotation{entsql.Annotation{Table: "files"}}
}

func (File) Fields() []ent.Field {
	return []ent.Field{
		field.String("id").DefaultFunc(uuid.NewString).Immutable(),
		// fil_ + 26 lowercase hex digits; the only identifier other services see.
		field.String("file_ref").NotEmpty().Immutable(),
		field.String("owner_id").NotEmpty().Immutable(),
		field.String("namespace").NotEmpty().Immutable(),
		field.String("idempotency_key").NotEmpty().Immutable(),
		// Hash of the PrepareUpload parameters, to reject a reused key with other content.
		field.String("request_hash").NotEmpty().Immutable(),
		field.Enum("state").Values("pending", "ready", "deleting").Default("pending"),
		field.String("upload_key").NotEmpty().Immutable(),
		field.String("object_key").NotEmpty().Immutable(),
		field.String("thumbnail_key").NotEmpty().Immutable(),
		field.String("filename").NotEmpty(),
		field.String("content_type").NotEmpty(),
		field.Int64("size_bytes").Positive(),
		field.String("sha256").Default(""),
		field.Int("width").Default(0),
		field.Int("height").Default(0),
		field.Bool("has_thumbnail").Default(false),
		field.Time("upload_expires_at"),
		field.Time("created_at").Default(now).Immutable(),
		field.Time("updated_at").Default(now).UpdateDefault(now),
	}
}

func (File) Edges() []ent.Edge {
	return []ent.Edge{edge.To("claims", FileClaim.Type).Annotations(entsql.OnDelete(entsql.Cascade))}
}

func (File) Indexes() []ent.Index {
	return []ent.Index{
		index.Fields("file_ref").Unique(),
		index.Fields("owner_id", "namespace", "idempotency_key").Unique(),
		index.Fields("owner_id", "namespace", "created_at"),
		index.Fields("state", "upload_expires_at"),
	}
}

// FileClaim records that a business record uses a file. A file may have several
// claims and is deleted only when the last one is released.
type FileClaim struct{ ent.Schema }

func (FileClaim) Annotations() []schema.Annotation {
	return []schema.Annotation{entsql.Annotation{Table: "file_claims"}}
}

func (FileClaim) Fields() []ent.Field {
	return []ent.Field{
		field.String("id").DefaultFunc(uuid.NewString).Immutable(),
		field.String("file_id").NotEmpty().Immutable(),
		field.String("consumer").NotEmpty().Immutable(),
		field.String("consumer_ref").NotEmpty().Immutable(),
		field.Time("created_at").Default(now).Immutable(),
	}
}

func (FileClaim) Edges() []ent.Edge {
	return []ent.Edge{edge.From("file", File.Type).Ref("claims").Field("file_id").Unique().Required().Immutable()}
}

func (FileClaim) Indexes() []ent.Index {
	return []ent.Index{index.Fields("file_id", "consumer", "consumer_ref").Unique()}
}

// FileCleanupObject is the physical deletion queue. It deliberately stores no
// owner, file name or business reference: only the opaque key, the attempt
// count and when the deletion may run.
type FileCleanupObject struct{ ent.Schema }

func (FileCleanupObject) Annotations() []schema.Annotation {
	return []schema.Annotation{entsql.Annotation{Table: "file_cleanup_objects"}}
}

func (FileCleanupObject) Fields() []ent.Field {
	return []ent.Field{
		field.String("id").DefaultFunc(uuid.NewString).Immutable(),
		field.String("object_key").NotEmpty().Immutable(),
		field.Int("attempts").Default(0),
		field.Time("delete_after").Default(now),
	}
}

func (FileCleanupObject) Indexes() []ent.Index {
	return []ent.Index{index.Fields("object_key").Unique(), index.Fields("delete_after")}
}
