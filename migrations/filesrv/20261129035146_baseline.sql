-- Create "files" table
CREATE TABLE "files" ("id" character varying NOT NULL, "file_ref" character varying NOT NULL, "owner_id" character varying NOT NULL, "namespace" character varying NOT NULL, "idempotency_key" character varying NOT NULL, "request_hash" character varying NOT NULL, "state" character varying NOT NULL DEFAULT 'pending', "upload_key" character varying NOT NULL, "object_key" character varying NOT NULL, "thumbnail_key" character varying NOT NULL, "filename" character varying NOT NULL, "content_type" character varying NOT NULL, "size_bytes" bigint NOT NULL, "sha256" character varying NOT NULL DEFAULT '', "width" bigint NOT NULL DEFAULT 0, "height" bigint NOT NULL DEFAULT 0, "has_thumbnail" boolean NOT NULL DEFAULT false, "upload_expires_at" timestamptz NOT NULL, "created_at" timestamptz NOT NULL, "updated_at" timestamptz NOT NULL, PRIMARY KEY ("id"));
-- Create index "file_file_ref" to table: "files"
CREATE UNIQUE INDEX "file_file_ref" ON "files" ("file_ref");
-- Create index "file_owner_id_namespace_created_at" to table: "files"
CREATE INDEX "file_owner_id_namespace_created_at" ON "files" ("owner_id", "namespace", "created_at");
-- Create index "file_owner_id_namespace_idempotency_key" to table: "files"
CREATE UNIQUE INDEX "file_owner_id_namespace_idempotency_key" ON "files" ("owner_id", "namespace", "idempotency_key");
-- Create index "file_state_upload_expires_at" to table: "files"
CREATE INDEX "file_state_upload_expires_at" ON "files" ("state", "upload_expires_at");
-- Create "file_cleanup_objects" table
CREATE TABLE "file_cleanup_objects" ("id" character varying NOT NULL, "object_key" character varying NOT NULL, "attempts" bigint NOT NULL DEFAULT 0, "delete_after" timestamptz NOT NULL, PRIMARY KEY ("id"));
-- Create index "filecleanupobject_delete_after" to table: "file_cleanup_objects"
CREATE INDEX "filecleanupobject_delete_after" ON "file_cleanup_objects" ("delete_after");
-- Create index "filecleanupobject_object_key" to table: "file_cleanup_objects"
CREATE UNIQUE INDEX "filecleanupobject_object_key" ON "file_cleanup_objects" ("object_key");
-- Create "file_claims" table
CREATE TABLE "file_claims" ("id" character varying NOT NULL, "consumer" character varying NOT NULL, "consumer_ref" character varying NOT NULL, "created_at" timestamptz NOT NULL, "file_id" character varying NOT NULL, PRIMARY KEY ("id"), CONSTRAINT "file_claims_files_claims" FOREIGN KEY ("file_id") REFERENCES "files" ("id") ON UPDATE NO ACTION ON DELETE CASCADE);
-- Create index "fileclaim_file_id_consumer_consumer_ref" to table: "file_claims"
CREATE UNIQUE INDEX "fileclaim_file_id_consumer_consumer_ref" ON "file_claims" ("file_id", "consumer", "consumer_ref");
