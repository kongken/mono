-- reviewed-destructive: drops the legacy object columns and the cleanup queue; guarded below so it can only run on an
-- install that holds no attachment rows and no pending physical deletions.
-- Timeline no longer holds object storage: attachments keep only the opaque file_ref that filesrv issued, and the
-- physical cleanup queue moved to filesrv (ADR 0003). No attachment was ever uploaded in production, so nothing is
-- converted; the checks below refuse the upgrade when that turns out to be wrong, instead of losing the link
-- between a row and its object.
DO $$
BEGIN
  IF EXISTS (SELECT 1 FROM "timeline_media_objects") THEN
    RAISE EXCEPTION 'timeline_media_objects still holds rows whose objects live under their own keys; they cannot be moved to filesrv by this migration';
  END IF;
  IF EXISTS (SELECT 1 FROM "timeline_cleanup_objects" WHERE "status" = 'pending') THEN
    RAISE EXCEPTION 'timeline_cleanup_objects still has pending objects; drain the queue (run the previous Timeline version until it is empty) before upgrading';
  END IF;
END $$;
ALTER TABLE "timeline_media_objects" DROP COLUMN "object_key", DROP COLUMN "thumbnail_key", DROP COLUMN "upload_key", ADD COLUMN "file_ref" character varying NOT NULL;
DROP TABLE "timeline_cleanup_objects";
