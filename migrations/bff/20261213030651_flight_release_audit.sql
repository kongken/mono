-- Create "bff_flight_release_audit" table
CREATE TABLE "bff_flight_release_audit" ("id" character varying NOT NULL, "actor" character varying NOT NULL, "action" character varying NOT NULL, "result" character varying NOT NULL, "target_version_id" character varying NOT NULL DEFAULT '', "previous_version_id" character varying NOT NULL DEFAULT '', "sha256" character varying NOT NULL DEFAULT '', "error_class" character varying NOT NULL DEFAULT '', "client_ip" character varying NOT NULL DEFAULT '', "request_id" character varying NOT NULL DEFAULT '', "created_at" timestamptz NOT NULL, PRIMARY KEY ("id"));
-- Create index "bff_flight_release_audit_created_at" to table: "bff_flight_release_audit"
CREATE INDEX "bff_flight_release_audit_created_at" ON "bff_flight_release_audit" ("created_at");
