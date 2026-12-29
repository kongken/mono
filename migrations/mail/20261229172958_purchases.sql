-- Modify "plans" table
ALTER TABLE "plans" ADD CONSTRAINT "plans_sellable" CHECK ((NOT (purchasable OR renewable)) OR (((kind)::text = 'mailbox'::text) AND ((currency)::text = 'USD'::text) AND (price_minor > 0))), ADD COLUMN "purchasable" boolean NOT NULL DEFAULT false, ADD COLUMN "renewable" boolean NOT NULL DEFAULT false;
-- Create "purchases" table
CREATE TABLE "purchases" ("id" character varying NOT NULL, "user_id" character varying NULL, "kind" character varying NOT NULL, "local_part" character varying NOT NULL, "domain" character varying NOT NULL, "years" bigint NOT NULL, "amount_minor" bigint NOT NULL, "currency" character varying NOT NULL, "status" character varying NOT NULL DEFAULT 'awaiting_payment', "reason_code" character varying NOT NULL DEFAULT '', "reserved_until" timestamptz NOT NULL, "payment_id" character varying NOT NULL DEFAULT '', "fulfilled_at" timestamptz NULL, "period_starts_at" timestamptz NULL, "period_ends_at" timestamptz NULL, "revision" bigint NOT NULL DEFAULT 1, "created_at" timestamptz NOT NULL, "updated_at" timestamptz NOT NULL, "order_id" character varying NULL, "plan_id" character varying NOT NULL, PRIMARY KEY ("id"), CONSTRAINT "purchases_orders_purchases" FOREIGN KEY ("order_id") REFERENCES "orders" ("id") ON UPDATE NO ACTION ON DELETE SET NULL, CONSTRAINT "purchases_plans_purchases" FOREIGN KEY ("plan_id") REFERENCES "plans" ("id") ON UPDATE NO ACTION ON DELETE NO ACTION, CONSTRAINT "purchases_amount_positive" CHECK (amount_minor > 0), CONSTRAINT "purchases_currency" CHECK ((currency)::text = 'USD'::text), CONSTRAINT "purchases_fulfilled_has_order" CHECK (((status)::text <> 'fulfilled'::text) OR ((order_id IS NOT NULL) AND (fulfilled_at IS NOT NULL))), CONSTRAINT "purchases_renewal_has_order" CHECK (((kind)::text <> 'renew'::text) OR (order_id IS NOT NULL)), CONSTRAINT "purchases_years" CHECK ((years >= 1) AND (years <= 10)));
-- Create index "purchase_address_waiting" to table: "purchases"
CREATE UNIQUE INDEX "purchase_address_waiting" ON "purchases" ("domain", "local_part") WHERE (((status)::text = 'awaiting_payment'::text) AND ((kind)::text = 'new'::text));
-- Create index "purchase_order_id_fulfilled_at" to table: "purchases"
CREATE INDEX "purchase_order_id_fulfilled_at" ON "purchases" ("order_id", "fulfilled_at");
-- Create index "purchase_order_id_waiting" to table: "purchases"
CREATE UNIQUE INDEX "purchase_order_id_waiting" ON "purchases" ("order_id") WHERE (((status)::text = 'awaiting_payment'::text) AND ((kind)::text = 'renew'::text));
-- Create index "purchase_payment_id" to table: "purchases"
CREATE UNIQUE INDEX "purchase_payment_id" ON "purchases" ("payment_id") WHERE ((payment_id)::text <> ''::text);
-- Create index "purchase_status_reserved_until" to table: "purchases"
CREATE INDEX "purchase_status_reserved_until" ON "purchases" ("status", "reserved_until");
-- Create index "purchase_user_id_created_at" to table: "purchases"
CREATE INDEX "purchase_user_id_created_at" ON "purchases" ("user_id", "created_at");
-- Create index "purchase_user_id_waiting" to table: "purchases"
CREATE UNIQUE INDEX "purchase_user_id_waiting" ON "purchases" ("user_id") WHERE (((status)::text = 'awaiting_payment'::text) AND ((kind)::text = 'new'::text));
