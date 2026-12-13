// Builds src/data/places.generated.ts, the offline city and airport catalogue behind the map's search box,
// from three local inputs: data/places.seed.json (curated, committed), OurAirports `airports.csv` and GeoNames
// `cities15000.txt`. It reads files only: no network, no clock, so the same inputs and flags give the same
// bytes. See docs/maps/search-catalog.md for where to get the inputs and what the licences require.
//
//   node apps/maps/scripts/build-places.mjs \
//     --airports ~/data/airports.csv --airports-snapshot 2026-12-13 \
//     --cities ~/data/cities15000.txt --cities-snapshot 2026-12-13 --retrieved 2026-12-14
import { createHash } from "node:crypto";
import { readFileSync, writeFileSync } from "node:fs";

const here = new URL(".", import.meta.url);
const flags = {};
for (let i = 2; i < process.argv.length; i += 2) {
  const name = process.argv[i];
  if (!name.startsWith("--") || process.argv[i + 1] === undefined) fail(`usage: ${name} needs a value`);
  flags[name.slice(2)] = process.argv[i + 1];
}
function fail(message) {
  console.error(`build-places: ${message}`);
  process.exit(1);
}
for (const required of ["airports", "cities", "airports-snapshot", "cities-snapshot", "retrieved"]) {
  if (!flags[required]) fail(`--${required} is required`);
}
for (const key of ["airports-snapshot", "cities-snapshot", "retrieved"]) {
  if (!/^\d{4}-\d{2}-\d{2}$/.test(flags[key])) fail(`--${key} must be YYYY-MM-DD`);
}
const out = flags.out ?? new URL("../src/data/places.generated.ts", here).pathname;

const seed = JSON.parse(readFileSync(new URL("../data/places.seed.json", here), "utf8"));
const airportsBytes = readFileSync(flags.airports);
const citiesBytes = readFileSync(flags.cities);
const sha = (bytes) => createHash("sha256").update(bytes).digest("hex");

/** A small RFC 4180 reader: quoted fields, doubled quotes, newlines inside quotes. */
function parseCsv(text) {
  const rows = [];
  let row = [];
  let field = "";
  let quoted = false;
  for (let i = 0; i < text.length; i++) {
    const c = text[i];
    if (quoted) {
      if (c === '"') {
        if (text[i + 1] === '"') {
          field += '"';
          i++;
        } else quoted = false;
      } else field += c;
    } else if (c === '"') quoted = true;
    else if (c === ",") {
      row.push(field);
      field = "";
    } else if (c === "\n" || c === "\r") {
      if (c === "\r" && text[i + 1] === "\n") i++;
      row.push(field);
      field = "";
      if (row.length > 1 || row[0] !== "") rows.push(row);
      row = [];
    } else field += c;
  }
  if (field !== "" || row.length) {
    row.push(field);
    rows.push(row);
  }
  return rows;
}

const csv = parseCsv(airportsBytes.toString("utf8").replace(/^\uFEFF/, ""));
const header = csv[0];
const col = (name) => {
  const index = header.indexOf(name);
  if (index < 0) fail(`airports.csv has no ${name} column`);
  return index;
};
const A = Object.fromEntries(["id", "type", "name", "latitude_deg", "longitude_deg", "iso_country", "municipality", "scheduled_service", "icao_code", "iata_code"].map((n) => [n, col(n)]));

const byIata = new Map();
for (const row of csv.slice(1)) {
  const iata = row[A.iata_code];
  if (!iata) continue;
  // A closed airport can keep a code that now belongs to another; it is never the one meant.
  if (row[A.type] === "closed" || row[A.type] === "heliport") continue;
  if (!byIata.has(iata)) byIata.set(iata, []);
  byIata.get(iata).push(row);
}

const geo = citiesBytes
  .toString("utf8")
  .split("\n")
  .filter(Boolean)
  .map((line) => {
    const f = line.split("\t");
    return { id: f[0], name: f[1], ascii: f[2], lat: Number(f[4]), lng: Number(f[5]), country: f[8], admin1: f[10], population: Number(f[14]) };
  });

const round = (value) => Math.round(value * 1e4) / 1e4;
const errors = [];
const places = [];

seed.cities.forEach((city) => {
  const found = geo
    .filter((g) => (g.name === city.name || g.ascii === city.name) && g.country === city.country && (!city.admin1 || g.admin1 === city.admin1))
    .sort((a, b) => b.population - a.population || Number(a.id) - Number(b.id));
  if (found.length === 0) {
    errors.push(`city ${city.name} (${city.country}${city.admin1 ? `/${city.admin1}` : ""}) not found in cities15000`);
    return;
  }
  const g = found[0];
  places.push({
    id: `city:${g.id}`,
    kind: "city",
    name: city.zh,
    nameEn: g.name,
    aliases: [...new Set(city.aliases ?? [])],
    country: g.country,
    ...(city.region ? { region: city.region } : {}),
    lat: round(g.lat),
    lng: round(g.lng),
  });
});

seed.airports.forEach((airport) => {
  const rows = byIata.get(airport.iata) ?? [];
  if (rows.length !== 1) {
    errors.push(`airport ${airport.iata}: ${rows.length} open rows in airports.csv (need exactly 1)`);
    return;
  }
  const row = rows[0];
  const lat = Number(row[A.latitude_deg]);
  const lng = Number(row[A.longitude_deg]);
  if (!Number.isFinite(lat) || !Number.isFinite(lng) || Math.abs(lat) > 90 || Math.abs(lng) > 180) {
    errors.push(`airport ${airport.iata}: bad coordinates`);
    return;
  }
  if (row[A.scheduled_service] !== "yes") errors.push(`airport ${airport.iata}: no scheduled service in the snapshot`);
  places.push({
    id: `airport:${airport.iata}`,
    kind: "airport",
    name: airport.zh,
    nameEn: row[A.name],
    aliases: [],
    country: row[A.iso_country],
    lat: round(lat),
    lng: round(lng),
    iata: airport.iata,
    ...(row[A.icao_code] ? { icao: row[A.icao_code] } : {}),
    cityZh: airport.cityZh,
    // Filled in below: the name of the catalogue city it serves, or else the source's municipality.
    cityEn: row[A.municipality].split(/[(,]/)[0].trim(),
  });
});

// An airport serves the catalogue city of the same Chinese name; where two cities share a name (伦敦, 圣地亚哥)
// the source's municipality stays, because the name alone cannot say which city is meant.
for (const place of places) {
  if (place.kind !== "airport") continue;
  const same = places.filter((p) => p.kind === "city" && p.name === place.cityZh);
  if (same.length === 1) place.cityEn = same[0].nameEn;
  else if (same.length === 0 && !place.cityEn) delete place.cityEn;
}

const ids = new Set();
for (const place of places) {
  if (ids.has(place.id)) errors.push(`duplicate place ${place.id}`);
  ids.add(place.id);
}
if (errors.length) fail(`\n  ${errors.join("\n  ")}`);

const cities = places.filter((p) => p.kind === "city").length;
const info = {
  cities,
  airports: places.length - cities,
  sources: {
    airports: { name: "OurAirports", url: "https://ourairports.com/data/", file: "airports.csv", license: "Public Domain", snapshotDate: flags["airports-snapshot"], retrievedAt: flags.retrieved, sha256: sha(airportsBytes) },
    cities: { name: "GeoNames", url: "https://www.geonames.org/", file: "cities15000.txt", license: "CC BY 4.0", snapshotDate: flags["cities-snapshot"], retrievedAt: flags.retrieved, sha256: sha(citiesBytes) },
  },
};

const lines = [
  "// Generated by apps/maps/scripts/build-places.mjs from data/places.seed.json, OurAirports airports.csv and GeoNames",
  "// cities15000.txt. Do not edit by hand; see docs/maps/search-catalog.md.",
  'import type { CatalogInfo, Place } from "../lib/places.ts";',
  "",
  `export const CATALOG_INFO: CatalogInfo = ${JSON.stringify(info, null, 2)};`,
  "",
  "export const PLACES: readonly Place[] = [",
  ...places.map((p) => `  ${JSON.stringify(p)},`),
  "];",
  "",
];
writeFileSync(out, lines.join("\n"));
console.log(`build-places: ${cities} cities, ${info.airports} airports -> ${out}`);
