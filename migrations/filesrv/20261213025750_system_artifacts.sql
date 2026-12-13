-- Create "system_artifacts" table
CREATE TABLE "system_artifacts" ("id" character varying NOT NULL, "version_id" character varying NOT NULL, "artifact_type" character varying NOT NULL, "sequence" bigint NOT NULL, "object_key" character varying NOT NULL, "size_bytes" bigint NOT NULL, "sha256" character varying NOT NULL, "state" character varying NOT NULL DEFAULT 'pending', "publisher" character varying NOT NULL, "published_at" timestamptz NOT NULL, "retain_until" timestamptz NOT NULL, PRIMARY KEY ("id"));
-- Create index "systemartifact_artifact_type_sequence" to table: "system_artifacts"
CREATE UNIQUE INDEX "systemartifact_artifact_type_sequence" ON "system_artifacts" ("artifact_type", "sequence");
-- Create index "systemartifact_artifact_type_sha256" to table: "system_artifacts"
CREATE UNIQUE INDEX "systemartifact_artifact_type_sha256" ON "system_artifacts" ("artifact_type", "sha256");
-- Create index "systemartifact_state_retain_until" to table: "system_artifacts"
CREATE INDEX "systemartifact_state_retain_until" ON "system_artifacts" ("state", "retain_until");
-- Create index "systemartifact_version_id" to table: "system_artifacts"
CREATE UNIQUE INDEX "systemartifact_version_id" ON "system_artifacts" ("version_id");
-- Create "system_artifact_events" table
CREATE TABLE "system_artifact_events" ("id" character varying NOT NULL, "artifact_type" character varying NOT NULL, "action" character varying NOT NULL, "version_id" character varying NOT NULL, "from_version_id" character varying NOT NULL DEFAULT '', "sha256" character varying NOT NULL DEFAULT '', "actor" character varying NOT NULL DEFAULT '', "created_at" timestamptz NOT NULL, PRIMARY KEY ("id"));
-- Create index "systemartifactevent_artifact_type_created_at" to table: "system_artifact_events"
CREATE INDEX "systemartifactevent_artifact_type_created_at" ON "system_artifact_events" ("artifact_type", "created_at");
-- Create "system_artifact_pointers" table
CREATE TABLE "system_artifact_pointers" ("id" character varying NOT NULL, "artifact_type" character varying NOT NULL, "last_sequence" bigint NOT NULL DEFAULT 0, "active_version_id" character varying NOT NULL DEFAULT '', "previous_version_id" character varying NOT NULL DEFAULT '', "updated_by" character varying NOT NULL DEFAULT '', "updated_at" timestamptz NOT NULL, PRIMARY KEY ("id"));
-- Create index "systemartifactpointer_artifact_type" to table: "system_artifact_pointers"
CREATE UNIQUE INDEX "systemartifactpointer_artifact_type" ON "system_artifact_pointers" ("artifact_type");
-- Create "flight_catalog_snapshots" table
CREATE TABLE "flight_catalog_snapshots" ("id" character varying NOT NULL, "catalog_schema_version" bigint NOT NULL, "source_name" character varying NOT NULL, "source_url" character varying NULL, "source_version" character varying NULL, "snapshot_date" character varying NULL, "retrieved_at" character varying NULL, "license" character varying NOT NULL, "license_note" character varying NULL, "input_sha256" character varying NOT NULL, "airport_count" bigint NOT NULL, "artifact_id" character varying NOT NULL, PRIMARY KEY ("id"), CONSTRAINT "flight_catalog_snapshots_system_artifacts_flight_catalog" FOREIGN KEY ("artifact_id") REFERENCES "system_artifacts" ("id") ON UPDATE NO ACTION ON DELETE CASCADE);
-- Create index "flight_catalog_snapshots_artifact_id_key" to table: "flight_catalog_snapshots"
CREATE UNIQUE INDEX "flight_catalog_snapshots_artifact_id_key" ON "flight_catalog_snapshots" ("artifact_id");
