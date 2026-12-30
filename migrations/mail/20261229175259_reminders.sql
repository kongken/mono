-- Create "reminders" table
CREATE TABLE "reminders" ("id" character varying NOT NULL, "ends_at" timestamptz NOT NULL, "days" bigint NOT NULL, "lease_until" timestamptz NULL, "sent_at" timestamptz NULL, "created_at" timestamptz NOT NULL, "order_id" character varying NOT NULL, PRIMARY KEY ("id"), CONSTRAINT "reminders_orders_reminders" FOREIGN KEY ("order_id") REFERENCES "orders" ("id") ON UPDATE NO ACTION ON DELETE NO ACTION, CONSTRAINT "reminders_days" CHECK (days = ANY (ARRAY[(30)::bigint, (7)::bigint, (1)::bigint])));
-- Create index "reminder_order_id_ends_at_days" to table: "reminders"
CREATE UNIQUE INDEX "reminder_order_id_ends_at_days" ON "reminders" ("order_id", "ends_at", "days");
