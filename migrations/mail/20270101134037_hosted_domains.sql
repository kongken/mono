-- Modify "audit_logs" table
ALTER TABLE "audit_logs" ADD COLUMN "changes" jsonb NULL;
-- Modify "hosted_domains" table
ALTER TABLE "hosted_domains" ADD CONSTRAINT "hosted_domains_managed_is_complete" CHECK (((status)::text = 'unmanaged'::text) OR (((admin_subject)::text <> ''::text) AND (max_accounts > 0))), ADD COLUMN "admin_subject" character varying NOT NULL DEFAULT '', ADD COLUMN "max_accounts" bigint NOT NULL DEFAULT 0, ADD COLUMN "status" character varying NOT NULL DEFAULT 'unmanaged', ADD COLUMN "revision" bigint NOT NULL DEFAULT 1, ADD COLUMN "updated_at" timestamptz NULL;
