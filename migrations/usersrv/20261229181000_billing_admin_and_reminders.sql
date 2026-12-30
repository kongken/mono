-- Ent does not diff replacement CHECK expressions on existing tables, so they are widened here; existing rows are intact.
-- Modify "user_roles" table: admit the role "billing-admin" (payments and refunds).
ALTER TABLE "user_roles" DROP CONSTRAINT "user_roles_role", ADD CONSTRAINT "user_roles_role" CHECK ((role)::text = ANY ((ARRAY['metro-admin'::character varying, 'ozid-admin'::character varying, 'mail-admin'::character varying, 'billing-admin'::character varying])::text[]));
-- Modify "mail_jobs" table: admit the expiry reminder of a mailbox.
ALTER TABLE "mail_jobs" DROP CONSTRAINT "mail_jobs_template",
  ADD CONSTRAINT "mail_jobs_template" CHECK (template IN ('verify_email', 'reset_password', 'external_registration', 'identity_operation', 'identity_link', 'identity_unlink', 'password_set_first', 'mailbox_expiry')),
  DROP CONSTRAINT "mail_jobs_source",
  ADD CONSTRAINT "mail_jobs_source" CHECK (source_kind IN ('account_token','auth_challenge','notification','reminder'));
