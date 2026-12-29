-- Create "audit_logs" table
CREATE TABLE "audit_logs" ("id" character varying NOT NULL, "actor_id" character varying NOT NULL DEFAULT '', "actor_kind" character varying NOT NULL, "action" character varying NOT NULL, "target" character varying NOT NULL DEFAULT '', "result" character varying NOT NULL, "created_at" timestamptz NOT NULL, PRIMARY KEY ("id"));
-- Create index "auditlog_actor_id" to table: "audit_logs"
CREATE INDEX "auditlog_actor_id" ON "audit_logs" ("actor_id");
-- Create index "auditlog_created_at_id" to table: "audit_logs"
CREATE INDEX "auditlog_created_at_id" ON "audit_logs" ("created_at", "id");
-- Create index "auditlog_target_created_at" to table: "audit_logs"
CREATE INDEX "auditlog_target_created_at" ON "audit_logs" ("target", "created_at");
-- Create "payments" table
CREATE TABLE "payments" ("id" character varying NOT NULL, "user_id" character varying NULL, "product" character varying NOT NULL, "reference" character varying NOT NULL, "amount_minor" bigint NOT NULL, "currency" character varying NOT NULL, "status" character varying NOT NULL DEFAULT 'created', "close_reason" character varying NOT NULL DEFAULT '', "provider_session_id" character varying NOT NULL DEFAULT '', "provider_payment_id" character varying NOT NULL DEFAULT '', "livemode" boolean NOT NULL, "expires_at" timestamptz NOT NULL, "paid_at" timestamptz NULL, "close_requested" character varying NOT NULL DEFAULT '', "refunded_minor" bigint NOT NULL DEFAULT 0, "dispute_status" character varying NOT NULL DEFAULT '', "last_error_code" character varying NOT NULL DEFAULT '', "next_check_at" timestamptz NULL, "check_attempts" bigint NOT NULL DEFAULT 0, "check_lease_until" timestamptz NULL, "revision" bigint NOT NULL DEFAULT 1, "created_at" timestamptz NOT NULL, "updated_at" timestamptz NOT NULL, PRIMARY KEY ("id"), CONSTRAINT "payments_amount_positive" CHECK (amount_minor > 0), CONSTRAINT "payments_open_has_session" CHECK (((status)::text <> ALL ((ARRAY['open'::character varying, 'paid'::character varying, 'refunded'::character varying])::text[])) OR ((provider_session_id)::text <> ''::text)), CONSTRAINT "payments_paid_is_known" CHECK (((status)::text <> ALL ((ARRAY['paid'::character varying, 'refunded'::character varying])::text[])) OR ((paid_at IS NOT NULL) AND ((provider_payment_id)::text <> ''::text))), CONSTRAINT "payments_refunded_range" CHECK ((refunded_minor >= 0) AND (refunded_minor <= amount_minor)));
-- Create index "payment_created_at_id" to table: "payments"
CREATE INDEX "payment_created_at_id" ON "payments" ("created_at", "id");
-- Create index "payment_next_check_at" to table: "payments"
CREATE INDEX "payment_next_check_at" ON "payments" ("next_check_at");
-- Create index "payment_product_reference" to table: "payments"
CREATE UNIQUE INDEX "payment_product_reference" ON "payments" ("product", "reference");
-- Create index "payment_provider_payment_id" to table: "payments"
CREATE UNIQUE INDEX "payment_provider_payment_id" ON "payments" ("provider_payment_id") WHERE ((provider_payment_id)::text <> ''::text);
-- Create index "payment_provider_session_id" to table: "payments"
CREATE UNIQUE INDEX "payment_provider_session_id" ON "payments" ("provider_session_id") WHERE ((provider_session_id)::text <> ''::text);
-- Create index "payment_status_created_at" to table: "payments"
CREATE INDEX "payment_status_created_at" ON "payments" ("status", "created_at");
-- Create index "payment_user_id" to table: "payments"
CREATE INDEX "payment_user_id" ON "payments" ("user_id");
-- Create "provider_events" table
CREATE TABLE "provider_events" ("event_id" character varying NOT NULL, "type" character varying NOT NULL, "processed_at" timestamptz NULL, "created_at" timestamptz NOT NULL, "payment_id" character varying NOT NULL, PRIMARY KEY ("event_id"), CONSTRAINT "provider_events_payments_events" FOREIGN KEY ("payment_id") REFERENCES "payments" ("id") ON UPDATE NO ACTION ON DELETE NO ACTION);
-- Create index "providerevent_payment_id_processed_at" to table: "provider_events"
CREATE INDEX "providerevent_payment_id_processed_at" ON "provider_events" ("payment_id", "processed_at");
-- Create "refunds" table
CREATE TABLE "refunds" ("id" character varying NOT NULL, "amount_minor" bigint NOT NULL, "reason_code" character varying NOT NULL, "note" character varying NOT NULL DEFAULT '', "status" character varying NOT NULL DEFAULT 'requested', "provider_refund_id" character varying NOT NULL DEFAULT '', "requested_by" character varying NOT NULL DEFAULT '', "last_error_code" character varying NOT NULL DEFAULT '', "created_at" timestamptz NOT NULL, "updated_at" timestamptz NOT NULL, "payment_id" character varying NOT NULL, PRIMARY KEY ("id"), CONSTRAINT "refunds_payments_refunds" FOREIGN KEY ("payment_id") REFERENCES "payments" ("id") ON UPDATE NO ACTION ON DELETE NO ACTION, CONSTRAINT "refunds_amount_positive" CHECK (amount_minor > 0));
-- Create index "refund_payment_id_created_at" to table: "refunds"
CREATE INDEX "refund_payment_id_created_at" ON "refunds" ("payment_id", "created_at");
-- Create index "refund_payment_id_unfailed" to table: "refunds"
CREATE UNIQUE INDEX "refund_payment_id_unfailed" ON "refunds" ("payment_id") WHERE ((status)::text <> 'failed'::text);
-- Create index "refund_status" to table: "refunds"
CREATE INDEX "refund_status" ON "refunds" ("status");
-- Create "settlements" table
CREATE TABLE "settlements" ("id" character varying NOT NULL, "kind" character varying NOT NULL, "attempts" bigint NOT NULL DEFAULT 0, "next_run_at" timestamptz NULL, "lease_until" timestamptz NULL, "result" character varying NOT NULL DEFAULT '', "reason" character varying NOT NULL DEFAULT '', "acked_at" timestamptz NULL, "created_at" timestamptz NOT NULL, "updated_at" timestamptz NOT NULL, "payment_id" character varying NOT NULL, PRIMARY KEY ("id"), CONSTRAINT "settlements_payments_settlements" FOREIGN KEY ("payment_id") REFERENCES "payments" ("id") ON UPDATE NO ACTION ON DELETE NO ACTION);
-- Create index "settlement_next_run_at" to table: "settlements"
CREATE INDEX "settlement_next_run_at" ON "settlements" ("next_run_at") WHERE (acked_at IS NULL);
-- Create index "settlement_payment_id_kind" to table: "settlements"
CREATE UNIQUE INDEX "settlement_payment_id_kind" ON "settlements" ("payment_id", "kind");
