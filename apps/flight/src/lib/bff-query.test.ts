import assert from "node:assert/strict";
import { test } from "node:test";
import { createBffAirportQuery } from "./bff-query.ts";
import { failureOf } from "./query.ts";

const BASE = "https://api.example.com/api";
const HKG = { sourceId: "3077", iataCode: "HKG", icaoCode: "VHHH", name: "Hong Kong International Airport", serviceCity: "Hong Kong", countryCode: "HK", latitudeDeg: 22.308, longitudeDeg: 113.918, timezone: "Asia/Hong_Kong" };
const CATALOG = { schemaVersion: 1, sourceName: "OurAirports", sourceUrl: "https://ourairports.com/data/", license: "Public Domain", inputSha256: "0".repeat(64), timezoneSourceName: "IANA tz", timezoneSourceVersion: "2026a", airportCount: 6 };

interface Seen {
  url: string;
  method: string | undefined;
  credentials: RequestCredentials | undefined;
  headers: Headers;
  body: string;
}

/** A fake BFF: records what the page sent and answers each call with `reply`. */
function fakeBff(reply: (url: string) => Response | Promise<Response>) {
  const seen: Seen[] = [];
  const fake: typeof fetch = async (input, init) => {
    const request = new Request(input as string | URL, init);
    seen.push({ url: request.url, method: init?.method, credentials: init?.credentials, headers: request.headers, body: await request.clone().text() });
    return reply(request.url);
  };
  return { fake, seen };
}

const json = (status: number, body: unknown) => new Response(JSON.stringify(body), { status, headers: { "content-type": "application/json" } });

test("GetAirport goes to the BFF's absolute address, anonymously", async () => {
  const { fake, seen } = fakeBff(() => json(200, { airport: HKG, catalog: CATALOG }));
  const answer = await createBffAirportQuery({ baseUrl: BASE, fetch: fake }).getAirport({ type: "iata", value: "HKG" });
  assert.equal(seen.length, 1);
  assert.equal(seen[0].url, `${BASE}/bff.flight.v1.AirportService/GetAirport`);
  assert.equal(seen[0].method, "POST");
  assert.deepEqual(JSON.parse(seen[0].body), { iataCode: "HKG" });
  // The browser is nobody: no cookie jar, no Authorization, no CSRF token, no user claim.
  assert.equal(seen[0].credentials, "omit");
  for (const name of ["authorization", "cookie", "x-csrf-token", "x-kongken-user"]) assert.equal(seen[0].headers.has(name), false, name);
  assert.equal(answer.airport.iataCode, "HKG");
  assert.equal(answer.airport.timezone, "Asia/Hong_Kong");
  // The upstream id is carried through unchanged: it is the only key the pilot and the global directory can be joined on.
  assert.equal(answer.airport.sourceId, "3077");
  assert.equal(answer.catalog.sourceName, "OurAirports");
});

test("an ICAO code is sent as an ICAO code", async () => {
  const { fake, seen } = fakeBff(() => json(200, { airport: HKG, catalog: CATALOG }));
  await createBffAirportQuery({ baseUrl: BASE, fetch: fake }).getAirport({ type: "icao", value: "VHHH" });
  assert.deepEqual(JSON.parse(seen[0].body), { icaoCode: "VHHH" });
});

test("ListAirports carries the query and limit and keeps the totals", async () => {
  const { fake, seen } = fakeBff(() => json(200, { airports: [HKG], totalMatches: 3, truncated: true, catalog: CATALOG }));
  const list = await createBffAirportQuery({ baseUrl: BASE, fetch: fake }).listAirports({ query: "hong", limit: 1 });
  assert.equal(seen[0].url, `${BASE}/bff.flight.v1.AirportService/ListAirports`);
  assert.deepEqual(JSON.parse(seen[0].body), { query: "hong", limit: 1 });
  assert.equal(seen[0].credentials, "omit");
  assert.equal(list.airports.length, 1);
  assert.equal(list.airports[0].sourceId, "3077");
  assert.equal(list.totalMatches, 3);
  assert.equal(list.truncated, true);
});

test("an empty list is a list, not an error", async () => {
  const { fake } = fakeBff(() => json(200, { catalog: CATALOG }));
  const list = await createBffAirportQuery({ baseUrl: BASE, fetch: fake }).listAirports({ query: "atlantis" });
  assert.deepEqual(list.airports, []);
  assert.equal(list.totalMatches, 0);
  assert.equal(list.truncated, false);
});

test("optional catalogue values the import did not have stay unset", async () => {
  const { fake } = fakeBff(() => json(200, { airport: { ...HKG, serviceCity: "", timezone: "unknown" }, catalog: CATALOG }));
  const { airport, catalog } = await createBffAirportQuery({ baseUrl: BASE, fetch: fake }).getAirport({ type: "iata", value: "HKG" });
  assert.equal(airport.serviceCity, "");
  assert.equal(airport.timezone, "unknown");
  assert.equal(catalog.sourceVersion, undefined);
  assert.equal(catalog.snapshotDate, undefined);
  assert.equal(catalog.retrievedAt, undefined);
});

test("dates and versions the catalogue has are passed on as they are", async () => {
  const { fake } = fakeBff(() => json(200, { airport: HKG, catalog: { ...CATALOG, sourceVersion: "v7", snapshotDate: "2026-12-08", retrievedAt: "2026-12-09" } }));
  const { catalog } = await createBffAirportQuery({ baseUrl: BASE, fetch: fake }).getAirport({ type: "iata", value: "HKG" });
  assert.equal(catalog.sourceVersion, "v7");
  assert.equal(catalog.snapshotDate, "2026-12-08");
  assert.equal(catalog.retrievedAt, "2026-12-09");
});

async function failureFor(status: number, body: unknown) {
  const { fake } = fakeBff(() => json(status, body));
  const query = createBffAirportQuery({ baseUrl: BASE, fetch: fake });
  return query.getAirport({ type: "iata", value: "QQQ" }).then(
    () => "answered",
    (error: unknown) => failureOf(error),
  );
}

test("NOT_FOUND, INVALID_ARGUMENT and UNAVAILABLE are told apart", async () => {
  assert.equal(await failureFor(404, { code: "not_found", message: "airport not found" }), "not_found");
  assert.equal(await failureFor(400, { code: "invalid_argument", message: "bad code" }), "invalid");
  assert.equal(await failureFor(503, { code: "unavailable", message: "flight is unavailable" }), "unavailable");
});

test("every other failure is unavailable, never a no-match", async () => {
  assert.equal(await failureFor(429, { code: "resource_exhausted", message: "slow down" }), "unavailable");
  assert.equal(await failureFor(504, { code: "deadline_exceeded", message: "" }), "unavailable");
  assert.equal(await failureFor(500, { code: "internal", message: "" }), "unavailable");
  assert.equal(await failureFor(403, { code: "permission_denied", message: "" }), "unavailable");
  assert.equal(await failureFor(502, { message: "bad gateway, not a Connect error" }), "unavailable");
});

test("a network failure is unavailable", async () => {
  const query = createBffAirportQuery({
    baseUrl: BASE,
    fetch: () => Promise.reject(new TypeError("Failed to fetch")),
  });
  await assert.rejects(query.listAirports({ query: "" }), (error: unknown) => failureOf(error) === "unavailable");
});

test("an answer without its record or catalogue information is unavailable, not an empty airport", async () => {
  assert.equal(await failureFor(200, {}), "unavailable");
  const { fake } = fakeBff(() => json(200, { airports: [HKG] }));
  await assert.rejects(createBffAirportQuery({ baseUrl: BASE, fetch: fake }).listAirports({ query: "" }), (error: unknown) => failureOf(error) === "unavailable");
});
