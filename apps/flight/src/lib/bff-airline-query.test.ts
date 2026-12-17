import assert from "node:assert/strict";
import { test } from "node:test";
import { createBffAirlineQuery } from "./bff-airline-query.ts";
import { failureOf } from "./query.ts";

const BASE = "https://api.example.com/api";
const EVIDENCE = { kind: "airport_official", sourceUrl: "https://airport.example/airlines", reviewedAt: "2026-12-10" };
const CX = {
  wikidataId: "Q32141",
  name: "Cathay Pacific",
  iataCode: "CX",
  icaoCode: "CPA",
  wikidataReviewedAt: "2026-12-10",
  pilotBasis: { value: "Listed in the directory", evidence: EVIDENCE },
  operatingModel: { value: "Unknown" },
  hubs: [],
};
const CATALOG = {
  schemaVersion: 1,
  sourceName: "Wikidata",
  sourceUrl: "https://www.wikidata.org/",
  license: "CC0 1.0",
  licenseUrl: "https://www.wikidata.org/wiki/Wikidata:Licensing",
  iataProperty: "P229",
  icaoProperty: "P230",
  scopeStatus: "explicit",
  scopeBasis: "A lookup sample. Not current flights, route coverage, a complete airline list or a list of actual operating carriers.",
  scopeReviewedAt: "2026-12-13",
  inputSha256: "0".repeat(64),
  airlineCount: 23,
};

interface Seen {
  url: string;
  method: string | undefined;
  credentials: RequestCredentials | undefined;
  headers: Headers;
  body: string;
}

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

test("GetAirline goes to the BFF's absolute address, anonymously", async () => {
  const { fake, seen } = fakeBff(() => json(200, { airline: CX, catalog: CATALOG }));
  const answer = await createBffAirlineQuery({ baseUrl: BASE, fetch: fake }).getAirline({ type: "iata", value: "CX" });
  assert.equal(seen.length, 1);
  assert.equal(seen[0].url, `${BASE}/bff.flight.v1.AirlineService/GetAirline`);
  assert.equal(seen[0].method, "POST");
  assert.deepEqual(JSON.parse(seen[0].body), { iataCode: "CX" });
  assert.equal(seen[0].credentials, "omit");
  for (const name of ["authorization", "cookie", "x-csrf-token", "x-kongken-user"]) assert.equal(seen[0].headers.has(name), false, name);
  assert.equal(answer.airline.name, "Cathay Pacific");
  assert.equal(answer.airline.iataCode, "CX");
  assert.equal(answer.catalog.scopeStatus, "explicit");
  assert.equal(answer.catalog.airlineCount, 23);
});

test("an ICAO designator is sent as an ICAO designator", async () => {
  const { fake, seen } = fakeBff(() => json(200, { airline: CX, catalog: CATALOG }));
  await createBffAirlineQuery({ baseUrl: BASE, fetch: fake }).getAirline({ type: "icao", value: "CPA" });
  assert.deepEqual(JSON.parse(seen[0].body), { icaoCode: "CPA" });
});

test("ListAirlines carries the query and limit and keeps the totals", async () => {
  const { fake, seen } = fakeBff(() => json(200, { airlines: [CX], totalMatches: 5, truncated: true, catalog: CATALOG }));
  const list = await createBffAirlineQuery({ baseUrl: BASE, fetch: fake }).listAirlines({ query: "cathay", limit: 1 });
  assert.equal(seen[0].url, `${BASE}/bff.flight.v1.AirlineService/ListAirlines`);
  assert.deepEqual(JSON.parse(seen[0].body), { query: "cathay", limit: 1 });
  assert.equal(seen[0].credentials, "omit");
  assert.equal(list.airlines.length, 1);
  assert.equal(list.totalMatches, 5);
  assert.equal(list.truncated, true);
});

test("an empty list is a list, not an error", async () => {
  const { fake } = fakeBff(() => json(200, { catalog: CATALOG }));
  const list = await createBffAirlineQuery({ baseUrl: BASE, fetch: fake }).listAirlines({ query: "atlantis" });
  assert.deepEqual(list.airlines, []);
  assert.equal(list.totalMatches, 0);
  assert.equal(list.truncated, false);
});

test("unknown values stay unknown: no code, no group, no hubs, no evidence, no applicable date", async () => {
  const { fake } = fakeBff(() => json(200, { airline: { ...CX, iataCode: undefined, group: undefined }, catalog: CATALOG }));
  const { airline } = await createBffAirlineQuery({ baseUrl: BASE, fetch: fake }).getAirline({ type: "icao", value: "CPA" });
  assert.equal(airline.iataCode, undefined);
  assert.equal(airline.icaoCode, "CPA");
  assert.equal(airline.group, undefined);
  assert.deepEqual(airline.hubs, []);
  assert.equal(airline.operatingModel.value, "Unknown");
  assert.equal(airline.operatingModel.evidence, undefined);
  assert.equal(airline.pilotBasis.evidence?.asOf, undefined);
  assert.equal(airline.pilotBasis.evidence?.reviewedAt, "2026-12-10");
});

test("claims with evidence, a group and hubs are passed on as they are", async () => {
  const evidence = { ...EVIDENCE, kind: "airline_official", asOf: "2026-01-01" };
  const full = { ...CX, operatingModel: { value: "FSC", evidence }, group: { value: "Example Group", evidence }, hubs: [{ value: "HKG", evidence }] };
  const { fake } = fakeBff(() => json(200, { airline: full, catalog: CATALOG }));
  const { airline } = await createBffAirlineQuery({ baseUrl: BASE, fetch: fake }).getAirline({ type: "iata", value: "CX" });
  assert.equal(airline.operatingModel.value, "FSC");
  assert.equal(airline.operatingModel.evidence?.asOf, "2026-01-01");
  assert.equal(airline.group?.value, "Example Group");
  assert.deepEqual(airline.hubs.map((h) => h.value), ["HKG"]);
});

async function failureFor(status: number, body: unknown) {
  const { fake } = fakeBff(() => json(status, body));
  return createBffAirlineQuery({ baseUrl: BASE, fetch: fake })
    .getAirline({ type: "iata", value: "ZZ" })
    .then(
      () => "answered",
      (error: unknown) => failureOf(error),
    );
}

test("NOT_FOUND, INVALID_ARGUMENT, not configured and UNAVAILABLE are told apart", async () => {
  assert.equal(await failureFor(404, { code: "not_found", message: "airline is not in the loaded catalog" }), "not_found");
  assert.equal(await failureFor(400, { code: "invalid_argument", message: "bad code" }), "invalid");
  assert.equal(await failureFor(400, { code: "failed_precondition", message: "airline catalog is not configured" }), "not_configured");
  assert.equal(await failureFor(503, { code: "unavailable", message: "service unavailable" }), "unavailable");
});

test("every other failure is unavailable, never a no-match or a missing configuration", async () => {
  assert.equal(await failureFor(429, { code: "resource_exhausted", message: "slow down" }), "unavailable");
  assert.equal(await failureFor(504, { code: "deadline_exceeded", message: "" }), "unavailable");
  assert.equal(await failureFor(500, { code: "internal", message: "" }), "unavailable");
  assert.equal(await failureFor(404, { code: "unimplemented", message: "no such method" }), "unavailable");
  assert.equal(await failureFor(502, { message: "bad gateway, not a Connect error" }), "unavailable");
});

test("a network failure is unavailable", async () => {
  const query = createBffAirlineQuery({ baseUrl: BASE, fetch: () => Promise.reject(new TypeError("Failed to fetch")) });
  await assert.rejects(query.listAirlines({ query: "" }), (error: unknown) => failureOf(error) === "unavailable");
});

test("an answer without its record or catalogue information is unavailable, not an empty airline", async () => {
  assert.equal(await failureFor(200, {}), "unavailable");
  const { fake } = fakeBff(() => json(200, { airlines: [CX] }));
  await assert.rejects(createBffAirlineQuery({ baseUrl: BASE, fetch: fake }).listAirlines({ query: "" }), (error: unknown) => failureOf(error) === "unavailable");
});
