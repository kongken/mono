-- Modify "user_roles" table: admit the role "mail-admin" (OzMail administrators) next to "metro-admin" and "ozid-admin".
ALTER TABLE "user_roles" DROP CONSTRAINT "user_roles_role", ADD CONSTRAINT "user_roles_role" CHECK ((role)::text = ANY ((ARRAY['metro-admin'::character varying, 'ozid-admin'::character varying, 'mail-admin'::character varying])::text[]));
