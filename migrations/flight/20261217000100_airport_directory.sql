-- Create "flight_directory_versions" table
CREATE TABLE "flight_directory_versions" (
  "id" bigint NOT NULL GENERATED ALWAYS AS IDENTITY,
  "snapshot_id" character varying NOT NULL,
  "format" character varying NOT NULL,
  "schema_version" integer NOT NULL,
  "data_dictionary" character varying NOT NULL,
  "manifest" text NOT NULL,
  "report" text NOT NULL,
  "sources" jsonb NOT NULL,
  "airport_count" integer NOT NULL,
  "country_count" integer NOT NULL,
  "region_count" integer NOT NULL,
  "default_scope_count" integer NOT NULL,
  "imported_at" timestamptz NOT NULL DEFAULT now(),
  PRIMARY KEY ("id"),
  CONSTRAINT "flight_directory_versions_snapshot_id_key" UNIQUE ("snapshot_id"),
  CONSTRAINT "flight_directory_versions_snapshot_id_hex" CHECK (snapshot_id ~ '^[0-9a-f]{64}$'),
  -- The snapshot identity is the SHA-256 of the exact manifest bytes: the database refuses a row whose
  -- identity and manifest disagree.
  CONSTRAINT "flight_directory_versions_snapshot_is_manifest_digest" CHECK (snapshot_id = encode(sha256(convert_to(manifest, 'UTF8')), 'hex')),
  CONSTRAINT "flight_directory_versions_counts" CHECK (airport_count > 0 AND country_count > 0 AND region_count > 0 AND default_scope_count >= 0 AND default_scope_count <= airport_count)
);
-- Create "flight_directory_countries" table
CREATE TABLE "flight_directory_countries" (
  "version_id" bigint NOT NULL,
  "id" bigint NOT NULL,
  "code" character varying NOT NULL,
  "name" character varying NOT NULL,
  "continent" character varying NOT NULL,
  "wikipedia_link" character varying NOT NULL,
  "keywords" character varying NOT NULL,
  PRIMARY KEY ("version_id", "id"),
  CONSTRAINT "flight_directory_countries_version_fkey" FOREIGN KEY ("version_id") REFERENCES "flight_directory_versions" ("id") ON UPDATE NO ACTION ON DELETE NO ACTION,
  CONSTRAINT "flight_directory_countries_id_positive" CHECK (id > 0)
);
-- Create index "flight_directory_countries_code" to table: "flight_directory_countries"
CREATE INDEX "flight_directory_countries_code" ON "flight_directory_countries" ("version_id", "code");
-- Create "flight_directory_regions" table
CREATE TABLE "flight_directory_regions" (
  "version_id" bigint NOT NULL,
  "id" bigint NOT NULL,
  "code" character varying NOT NULL,
  "local_code" character varying NOT NULL,
  "name" character varying NOT NULL,
  "continent" character varying NOT NULL,
  "iso_country" character varying NOT NULL,
  "wikipedia_link" character varying NOT NULL,
  "keywords" character varying NOT NULL,
  PRIMARY KEY ("version_id", "id"),
  CONSTRAINT "flight_directory_regions_version_fkey" FOREIGN KEY ("version_id") REFERENCES "flight_directory_versions" ("id") ON UPDATE NO ACTION ON DELETE NO ACTION,
  CONSTRAINT "flight_directory_regions_id_positive" CHECK (id > 0)
);
-- Create index "flight_directory_regions_code" to table: "flight_directory_regions"
CREATE INDEX "flight_directory_regions_code" ON "flight_directory_regions" ("version_id", "code");
-- Create "flight_directory_airports" table
-- One row per OurAirports airport record of one version. The source columns keep the source strings
-- ('' means the source has no value); rank, in_default_scope and the *_fold / *_key columns are
-- derived once by the importer with the same rules as the in-memory directory (airportdir), so a
-- query against a version answers exactly what the snapshot would. A *_key column is the upper-cased
-- code and NULL when the source has none; the partial indexes over them skip the empty codes.
CREATE TABLE "flight_directory_airports" (
  "version_id" bigint NOT NULL,
  "id" bigint NOT NULL,
  "rank" integer NOT NULL,
  "ident" character varying NOT NULL,
  "type" character varying NOT NULL,
  "name" character varying NOT NULL,
  "latitude_deg" character varying NOT NULL,
  "longitude_deg" character varying NOT NULL,
  "elevation_ft" character varying NOT NULL,
  "continent" character varying NOT NULL,
  "iso_country" character varying NOT NULL,
  "iso_region" character varying NOT NULL,
  "municipality" character varying NOT NULL,
  "scheduled_service" character varying NOT NULL,
  "icao_code" character varying NOT NULL,
  "iata_code" character varying NOT NULL,
  "gps_code" character varying NOT NULL,
  "local_code" character varying NOT NULL,
  "home_link" character varying NOT NULL,
  "wikipedia_link" character varying NOT NULL,
  "keywords" character varying NOT NULL,
  "in_default_scope" boolean NOT NULL,
  "name_fold" character varying NOT NULL,
  "city_fold" character varying NOT NULL,
  "country_key" character varying NULL,
  "region_key" character varying NULL,
  "iata_key" character varying NULL,
  "icao_key" character varying NULL,
  "ident_key" character varying NULL,
  "gps_key" character varying NULL,
  "local_key" character varying NULL,
  PRIMARY KEY ("version_id", "id"),
  CONSTRAINT "flight_directory_airports_version_fkey" FOREIGN KEY ("version_id") REFERENCES "flight_directory_versions" ("id") ON UPDATE NO ACTION ON DELETE NO ACTION,
  CONSTRAINT "flight_directory_airports_rank_key" UNIQUE ("version_id", "rank"),
  CONSTRAINT "flight_directory_airports_id_positive" CHECK (id > 0),
  CONSTRAINT "flight_directory_airports_rank_nonnegative" CHECK (rank >= 0),
  -- The default passenger scope is part of the stored version: scheduled service and a fixed-wing class.
  CONSTRAINT "flight_directory_airports_default_scope" CHECK (in_default_scope = (scheduled_service = 'yes' AND type IN ('large_airport', 'medium_airport', 'small_airport')))
);
-- Create index "flight_directory_airports_default_rank" to table: "flight_directory_airports"
CREATE INDEX "flight_directory_airports_default_rank" ON "flight_directory_airports" ("version_id", "rank") WHERE in_default_scope;
-- Create index "flight_directory_airports_country_rank" to table: "flight_directory_airports"
CREATE INDEX "flight_directory_airports_country_rank" ON "flight_directory_airports" ("version_id", "country_key", "rank") WHERE country_key IS NOT NULL;
-- Create index "flight_directory_airports_region_rank" to table: "flight_directory_airports"
CREATE INDEX "flight_directory_airports_region_rank" ON "flight_directory_airports" ("version_id", "region_key", "rank") WHERE region_key IS NOT NULL;
-- Create index "flight_directory_airports_iata_key" to table: "flight_directory_airports"
CREATE INDEX "flight_directory_airports_iata_key" ON "flight_directory_airports" ("version_id", "iata_key", "rank") WHERE iata_key IS NOT NULL;
-- Create index "flight_directory_airports_icao_key" to table: "flight_directory_airports"
CREATE INDEX "flight_directory_airports_icao_key" ON "flight_directory_airports" ("version_id", "icao_key", "rank") WHERE icao_key IS NOT NULL;
-- Create index "flight_directory_airports_ident_key" to table: "flight_directory_airports"
CREATE INDEX "flight_directory_airports_ident_key" ON "flight_directory_airports" ("version_id", "ident_key", "rank") WHERE ident_key IS NOT NULL;
-- Create index "flight_directory_airports_gps_key" to table: "flight_directory_airports"
CREATE INDEX "flight_directory_airports_gps_key" ON "flight_directory_airports" ("version_id", "gps_key", "rank") WHERE gps_key IS NOT NULL;
-- Create index "flight_directory_airports_local_key" to table: "flight_directory_airports"
CREATE INDEX "flight_directory_airports_local_key" ON "flight_directory_airports" ("version_id", "local_key", "rank") WHERE local_key IS NOT NULL;
-- Create "flight_directory_active" table
-- At most one row: the version every reader answers from. Publishing and rolling back replace it in
-- one transaction; a version that is not referenced here is never served.
CREATE TABLE "flight_directory_active" (
  "singleton" boolean NOT NULL DEFAULT true,
  "version_id" bigint NOT NULL,
  "activated_at" timestamptz NOT NULL DEFAULT now(),
  PRIMARY KEY ("singleton"),
  CONSTRAINT "flight_directory_active_version_fkey" FOREIGN KEY ("version_id") REFERENCES "flight_directory_versions" ("id") ON UPDATE NO ACTION ON DELETE NO ACTION,
  CONSTRAINT "flight_directory_active_singleton" CHECK (singleton)
);
-- Create "flight_directory_publications" table
CREATE TABLE "flight_directory_publications" (
  "id" bigint NOT NULL GENERATED ALWAYS AS IDENTITY,
  "version_id" bigint NOT NULL,
  "previous_version_id" bigint NULL,
  "action" character varying NOT NULL,
  "actor" character varying NOT NULL DEFAULT '',
  "created_at" timestamptz NOT NULL DEFAULT now(),
  PRIMARY KEY ("id"),
  CONSTRAINT "flight_directory_publications_version_fkey" FOREIGN KEY ("version_id") REFERENCES "flight_directory_versions" ("id") ON UPDATE NO ACTION ON DELETE NO ACTION,
  CONSTRAINT "flight_directory_publications_previous_fkey" FOREIGN KEY ("previous_version_id") REFERENCES "flight_directory_versions" ("id") ON UPDATE NO ACTION ON DELETE NO ACTION,
  CONSTRAINT "flight_directory_publications_action" CHECK (action IN ('publish', 'rollback'))
);
-- Create function "flight_directory_analyze"
-- Refreshes the planner statistics after a bulk import. ANALYZE needs table ownership, which the import login
-- deliberately does not have, so the owner lends exactly this one operation (SECURITY DEFINER, the search path
-- pinned to the one the migration ran with, executable by the import group only: see roles.sql.example).
CREATE FUNCTION "flight_directory_analyze"() RETURNS void LANGUAGE plpgsql SECURITY DEFINER SET search_path FROM CURRENT AS $$
BEGIN
  ANALYZE flight_directory_airports, flight_directory_countries, flight_directory_regions;
END
$$;
REVOKE ALL ON FUNCTION "flight_directory_analyze"() FROM PUBLIC;
