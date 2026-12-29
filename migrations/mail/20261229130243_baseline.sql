-- Create "audit_logs" table
CREATE TABLE "audit_logs" ("id" character varying NOT NULL, "actor_id" character varying NOT NULL DEFAULT '', "actor_kind" character varying NOT NULL, "action" character varying NOT NULL, "target" character varying NOT NULL DEFAULT '', "result" character varying NOT NULL, "created_at" timestamptz NOT NULL, PRIMARY KEY ("id"));
-- Create index "auditlog_actor_id" to table: "audit_logs"
CREATE INDEX "auditlog_actor_id" ON "audit_logs" ("actor_id");
-- Create index "auditlog_created_at_id" to table: "audit_logs"
CREATE INDEX "auditlog_created_at_id" ON "audit_logs" ("created_at", "id");
-- Create index "auditlog_target_created_at" to table: "audit_logs"
CREATE INDEX "auditlog_target_created_at" ON "audit_logs" ("target", "created_at");
-- Create "hosted_domains" table
CREATE TABLE "hosted_domains" ("name" character varying NOT NULL, "created_at" timestamptz NOT NULL, PRIMARY KEY ("name"));
-- Create "plans" table
CREATE TABLE "plans" ("id" character varying NOT NULL, "kind" character varying NOT NULL, "name" character varying NOT NULL, "domain" character varying NOT NULL, "price_minor" bigint NOT NULL DEFAULT 0, "currency" character varying NOT NULL, "max_mailboxes" bigint NOT NULL DEFAULT 1, "active" boolean NOT NULL DEFAULT true, "revision" bigint NOT NULL DEFAULT 1, "created_at" timestamptz NOT NULL, "updated_at" timestamptz NOT NULL, PRIMARY KEY ("id"), CONSTRAINT "plans_max_mailboxes" CHECK (max_mailboxes > 0), CONSTRAINT "plans_price_not_negative" CHECK (price_minor >= 0));
-- Create "provider_jobs" table
CREATE TABLE "provider_jobs" ("id" character varying NOT NULL, "target_kind" character varying NOT NULL, "target_id" character varying NOT NULL, "action" character varying NOT NULL, "generation" bigint NOT NULL DEFAULT 1, "attempts" bigint NOT NULL DEFAULT 0, "next_run_at" timestamptz NOT NULL, "lease_until" timestamptz NULL, "last_error_code" character varying NOT NULL DEFAULT '', "created_at" timestamptz NOT NULL, "updated_at" timestamptz NOT NULL, PRIMARY KEY ("id"));
-- Create index "providerjob_next_run_at" to table: "provider_jobs"
CREATE INDEX "providerjob_next_run_at" ON "provider_jobs" ("next_run_at");
-- Create index "providerjob_target_kind_target_id_action" to table: "provider_jobs"
CREATE UNIQUE INDEX "providerjob_target_kind_target_id_action" ON "provider_jobs" ("target_kind", "target_id", "action");
-- Create "mutation_receipts" table
CREATE TABLE "mutation_receipts" ("id" character varying NOT NULL, "actor_id" character varying NOT NULL, "mutation_id" character varying NOT NULL, "operation" character varying NOT NULL, "request_hash" character varying NOT NULL, "target_id" character varying NOT NULL DEFAULT '', "created_at" timestamptz NOT NULL, PRIMARY KEY ("id"));
-- Create index "receipt_actor_id_mutation_id" to table: "mutation_receipts"
CREATE UNIQUE INDEX "receipt_actor_id_mutation_id" ON "mutation_receipts" ("actor_id", "mutation_id");
-- Create "orders" table
CREATE TABLE "orders" ("id" character varying NOT NULL, "user_id" character varying NULL, "kind" character varying NOT NULL, "status" character varying NOT NULL DEFAULT 'active', "price_minor" bigint NOT NULL, "currency" character varying NOT NULL, "starts_at" timestamptz NOT NULL, "expires_at" timestamptz NOT NULL, "revision" bigint NOT NULL DEFAULT 1, "created_at" timestamptz NOT NULL, "updated_at" timestamptz NOT NULL, "plan_id" character varying NOT NULL, PRIMARY KEY ("id"), CONSTRAINT "orders_plans_orders" FOREIGN KEY ("plan_id") REFERENCES "plans" ("id") ON UPDATE NO ACTION ON DELETE NO ACTION, CONSTRAINT "orders_period" CHECK (expires_at > starts_at), CONSTRAINT "orders_price_not_negative" CHECK (price_minor >= 0));
-- Create index "order_status_expires_at" to table: "orders"
CREATE INDEX "order_status_expires_at" ON "orders" ("status", "expires_at");
-- Create index "order_user_id" to table: "orders"
CREATE INDEX "order_user_id" ON "orders" ("user_id");
-- Create "mailboxes" table
CREATE TABLE "mailboxes" ("id" character varying NOT NULL, "user_id" character varying NULL, "email" character varying NOT NULL, "domain" character varying NOT NULL, "given_name" character varying NOT NULL DEFAULT '', "family_name" character varying NOT NULL DEFAULT '', "status" character varying NOT NULL DEFAULT 'provisioning', "provider_user_id" character varying NOT NULL DEFAULT '', "password_set_at" timestamptz NULL, "suspended_at" timestamptz NULL, "delete_after" timestamptz NULL, "auto_delete" boolean NOT NULL DEFAULT false, "released_at" timestamptz NULL, "last_error_code" character varying NOT NULL DEFAULT '', "revision" bigint NOT NULL DEFAULT 1, "created_at" timestamptz NOT NULL, "updated_at" timestamptz NOT NULL, "order_id" character varying NOT NULL, PRIMARY KEY ("id"), CONSTRAINT "mailboxes_orders_mailboxes" FOREIGN KEY ("order_id") REFERENCES "orders" ("id") ON UPDATE NO ACTION ON DELETE NO ACTION, CONSTRAINT "mailboxes_email_lowercase" CHECK ((email)::text = lower((email)::text)), CONSTRAINT "mailboxes_released_is_deleted" CHECK ((released_at IS NULL) = ((status)::text <> 'deleted'::text)));
-- Create index "mailbox_created_at_id" to table: "mailboxes"
CREATE INDEX "mailbox_created_at_id" ON "mailboxes" ("created_at", "id");
-- Create index "mailbox_domain" to table: "mailboxes"
CREATE INDEX "mailbox_domain" ON "mailboxes" ("domain") WHERE (released_at IS NULL);
-- Create index "mailbox_email" to table: "mailboxes"
CREATE UNIQUE INDEX "mailbox_email" ON "mailboxes" ("email") WHERE (released_at IS NULL);
-- Create index "mailbox_status_delete_after" to table: "mailboxes"
CREATE INDEX "mailbox_status_delete_after" ON "mailboxes" ("status", "delete_after");
-- Create index "mailbox_user_id" to table: "mailboxes"
CREATE INDEX "mailbox_user_id" ON "mailboxes" ("user_id");
