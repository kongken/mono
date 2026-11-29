-- Create "bff_file_release_outbox" table
CREATE TABLE "bff_file_release_outbox" ("id" character varying NOT NULL, "file_ref" character varying NOT NULL, "consumer" character varying NOT NULL, "consumer_ref" character varying NOT NULL, "attempts" bigint NOT NULL DEFAULT 0, "last_error" character varying NOT NULL DEFAULT '', "lease_until" timestamptz NULL, "next_attempt_at" timestamptz NOT NULL, "created_at" timestamptz NOT NULL, PRIMARY KEY ("id"));
-- Create index "filereleaseoutbox_file_ref_consumer_consumer_ref" to table: "bff_file_release_outbox"
CREATE UNIQUE INDEX "filereleaseoutbox_file_ref_consumer_consumer_ref" ON "bff_file_release_outbox" ("file_ref", "consumer", "consumer_ref");
-- Create index "filereleaseoutbox_next_attempt_at" to table: "bff_file_release_outbox"
CREATE INDEX "filereleaseoutbox_next_attempt_at" ON "bff_file_release_outbox" ("next_attempt_at");
