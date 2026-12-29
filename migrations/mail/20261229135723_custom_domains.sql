-- Create "domains" table
CREATE TABLE "domains" ("id" character varying NOT NULL, "user_id" character varying NULL, "name" character varying NOT NULL, "host_domain" character varying NOT NULL, "status" character varying NOT NULL DEFAULT 'provisioning', "verification_token" character varying NOT NULL DEFAULT '', "verified_at" timestamptz NULL, "provider_claimed_at" timestamptz NULL, "suspended_at" timestamptz NULL, "delete_after" timestamptz NULL, "auto_delete" boolean NOT NULL DEFAULT false, "released_at" timestamptz NULL, "last_error_code" character varying NOT NULL DEFAULT '', "revision" bigint NOT NULL DEFAULT 1, "created_at" timestamptz NOT NULL, "updated_at" timestamptz NOT NULL, "order_id" character varying NOT NULL, PRIMARY KEY ("id"), CONSTRAINT "domains_orders_domains" FOREIGN KEY ("order_id") REFERENCES "orders" ("id") ON UPDATE NO ACTION ON DELETE NO ACTION, CONSTRAINT "domains_active_is_verified" CHECK (((status)::text <> 'active'::text) OR (verified_at IS NOT NULL)), CONSTRAINT "domains_name_lowercase" CHECK ((name)::text = lower((name)::text)), CONSTRAINT "domains_released_is_deleted" CHECK ((released_at IS NULL) = ((status)::text <> 'deleted'::text)));
-- Create index "domain_created_at_id" to table: "domains"
CREATE INDEX "domain_created_at_id" ON "domains" ("created_at", "id");
-- Create index "domain_name" to table: "domains"
CREATE UNIQUE INDEX "domain_name" ON "domains" ("name") WHERE (released_at IS NULL);
-- Create index "domain_order_id" to table: "domains"
CREATE UNIQUE INDEX "domain_order_id" ON "domains" ("order_id");
-- Create index "domain_status_delete_after" to table: "domains"
CREATE INDEX "domain_status_delete_after" ON "domains" ("status", "delete_after");
-- Create index "domain_user_id" to table: "domains"
CREATE INDEX "domain_user_id" ON "domains" ("user_id");
-- Modify "mailboxes" table
ALTER TABLE "mailboxes" ADD COLUMN "domain_id" character varying NULL, ADD CONSTRAINT "mailboxes_domains_mailboxes" FOREIGN KEY ("domain_id") REFERENCES "domains" ("id") ON UPDATE NO ACTION ON DELETE SET NULL;
-- Create index "mailbox_domain_id" to table: "mailboxes"
CREATE INDEX "mailbox_domain_id" ON "mailboxes" ("domain_id");
