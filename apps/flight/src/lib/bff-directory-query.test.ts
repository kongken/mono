import assert from "node:assert/strict";
import { test } from "node:test";
import { createBffDirectoryQuery } from "./bff-directory-query.ts";
import { EMPTY_FILTERS, PROBE_TIMEOUT_MS } from "./directory.ts";
import { failureOf } from "./query.ts";

const BASE = "https://api.example.com/api";
const INFO = {
  format: "ourairports_offline",
  schemaVersion: 1,
  snapshotId: "f".repeat(64),
  dataDictionaryUrl: "https://ourairports.com/help/data-dictionary.html",
  airportCount: 86529,
  defaultScopeAirportCount: 4138,
  sources: [{ table: "airports", url: "https://davidmegginson.github.io/ourairports-data/airports.csv", license: "Public Domain", licenseUrl: "", retrievedAt: "2026-12-14", inputSha256: "a".repeat(64), rows: 86529 }],
};
const CLOSED = { sourceId: "3", ident: "ZCCC", type: "closed", name: "Gamma Closed", latitudeDeg: "1.5", longitudeDeg: "2.5", isoCountry: "ZZ", scheduledService: "yes", iataCode: "CCC", inDefaultScope: false };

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
const anonymous = (s: Seen) => {
  assert.equal(s.method, "POST");
  assert.equal(s.credentials, "omit");
  for (const name of ["authorization", "cookie", "x-csrf-token", "x-kongken-user"]) assert.equal(s.headers.has(name), false, name);
};

test("GetDirectoryInfo reads the three states and nothing is guessed from a missing one", async () => {
  for (const [state, kind] of [["DIRECTORY_STATE_NOT_CONFIGURED", "not_configured"], ["DIRECTORY_STATE_UNAVAILABLE", "unavailable"]] as const) {
    const { fake, seen } = fakeBff(() => json(200, { state }));
    const got = await createBffDirectoryQuery({ baseUrl: BASE, fetch: fake }).getInfo();
    assert.equal(got.kind, kind);
    assert.equal(seen[0].url, `${BASE}/bff.flight.v1.AirportDirectoryService/GetDirectoryInfo`);
    anonymous(seen[0]);
  }
  const { fake } = fakeBff(() => json(200, { state: "DIRECTORY_STATE_READY", info: INFO }));
  const ready = await createBffDirectoryQuery({ baseUrl: BASE, fetch: fake }).getInfo();
  assert.equal(ready.kind, "ready");
  if (ready.kind === "ready") {
    assert.equal(ready.info.airportCount, 86529);
    assert.equal(ready.info.defaultScopeAirportCount, 4138);
    assert.equal(ready.info.sources[0].table, "airports");
  }
  // READY without its snapshot, or a state the contract does not have, is "cannot answer", never "ready".
  for (const body of [{ state: "DIRECTORY_STATE_READY" }, {}]) {
    const { fake: bad } = fakeBff(() => json(200, body));
    await assert.rejects(createBffDirectoryQuery({ baseUrl: BASE, fetch: bad }).getInfo(), (e: unknown) => failureOf(e) === "unavailable");
  }
});

test("a search sends every condition, anonymously, and keeps the page token as the service gave it", async () => {
  const { fake, seen } = fakeBff(() => json(200, { airports: [CLOSED], totalMatches: 9, nextPageToken: "next-token", info: INFO }));
  const page = await createBffDirectoryQuery({ baseUrl: BASE, fetch: fake }).search(
    { scope: "all", q: "gamma", country: "ZZ", region: "ZZ-1", type: "closed", code: "CCC", field: "iata" },
    "tok-1",
  );
  assert.equal(seen[0].url, `${BASE}/bff.flight.v1.AirportDirectoryService/SearchDirectoryAirports`);
  anonymous(seen[0]);
  assert.deepEqual(JSON.parse(seen[0].body), {
    scope: "DIRECTORY_SCOPE_ALL",
    query: "gamma",
    countryCode: "ZZ",
    regionCode: "ZZ-1",
    airportTypes: ["closed"],
    code: "CCC",
    codeField: "DIRECTORY_CODE_FIELD_IATA",
    pageSize: 50,
    pageToken: "tok-1",
  });
  assert.equal(page.totalMatches, 9);
  assert.equal(page.nextPageToken, "next-token");
  assert.equal(page.airports[0].type, "closed");
  assert.equal(page.airports[0].inDefaultScope, false);
  // A value the source did not give stays empty.
  assert.equal(page.airports[0].icaoCode, "");
  assert.equal(page.airports[0].elevationFt, "");
});

test("the default request asks for the passenger scope, no types, no code field", async () => {
  const { fake, seen } = fakeBff(() => json(200, { info: INFO }));
  const page = await createBffDirectoryQuery({ baseUrl: BASE, fetch: fake }).search(EMPTY_FILTERS, "");
  const sent = JSON.parse(seen[0].body);
  assert.equal(sent.scope, "DIRECTORY_SCOPE_PASSENGER");
  assert.equal(sent.pageSize, 50);
  assert.equal(sent.airportTypes, undefined);
  assert.equal(sent.codeField, undefined);
  assert.deepEqual(page.airports, []);
  assert.equal(page.totalMatches, 0);
  assert.equal(page.nextPageToken, "");
});

test("GetDirectoryAirport sends the source id and returns the record with its snapshot", async () => {
  const { fake, seen } = fakeBff(() => json(200, { airport: CLOSED, info: INFO }));
  const got = await createBffDirectoryQuery({ baseUrl: BASE, fetch: fake }).getAirport("3");
  assert.deepEqual(JSON.parse(seen[0].body), { sourceId: "3" });
  anonymous(seen[0]);
  assert.equal(got.airport.sourceId, "3");
  assert.equal(got.info.snapshotId, "f".repeat(64));
});

async function failureFor(status: number, body: unknown) {
  const { fake } = fakeBff(() => json(status, body));
  return createBffDirectoryQuery({ baseUrl: BASE, fetch: fake })
    .search(EMPTY_FILTERS, "tok")
    .then(
      () => "answered",
      (error: unknown) => failureOf(error),
    );
}

test("not configured, an expired token, no such record and a bad request are told apart from an outage", async () => {
  assert.equal(await failureFor(400, { code: "failed_precondition", message: "the global airport directory is not configured" }), "not_configured");
  assert.equal(await failureFor(409, { code: "aborted", message: "page_token belongs to another snapshot or query" }), "expired_token");
  assert.equal(await failureFor(404, { code: "not_found", message: "no airport" }), "not_found");
  assert.equal(await failureFor(400, { code: "invalid_argument", message: "bad" }), "invalid");
  assert.equal(await failureFor(503, { code: "unavailable", message: "service unavailable" }), "unavailable");
});

test("every other failure is unavailable, never a no-match and never an expired token", async () => {
  assert.equal(await failureFor(429, { code: "resource_exhausted", message: "too many" }), "unavailable");
  assert.equal(await failureFor(504, { code: "deadline_exceeded", message: "" }), "unavailable");
  assert.equal(await failureFor(500, { code: "internal", message: "" }), "unavailable");
  assert.equal(await failureFor(502, { message: "bad gateway, not a Connect error" }), "unavailable");
  const query = createBffDirectoryQuery({ baseUrl: BASE, fetch: () => Promise.reject(new TypeError("Failed to fetch")) });
  await assert.rejects(query.search(EMPTY_FILTERS, ""), (error: unknown) => failureOf(error) === "unavailable");
});

test("a page without its snapshot information is unavailable, not an empty list", async () => {
  assert.equal(await failureFor(200, { airports: [CLOSED], totalMatches: 1 }), "unavailable");
  const { fake } = fakeBff(() => json(200, { airport: CLOSED }));
  await assert.rejects(createBffDirectoryQuery({ baseUrl: BASE, fetch: fake }).getAirport("3"), (error: unknown) => failureOf(error) === "unavailable");
});

test("a BFF without the method (an older BFF) is 'not offered', which is an answer; every other probe failure is not", async () => {
  for (const [status, body] of [
    [404, { code: "unimplemented", message: "not implemented" }],
    [404, { message: "404 page not found" }],
  ] as const) {
    const { fake, seen } = fakeBff(() => json(status, body));
    const got = await createBffDirectoryQuery({ baseUrl: BASE, fetch: fake }).getInfo();
    assert.deepEqual(got, { kind: "not_offered" });
    anonymous(seen[0]);
  }
  // 404 on a search or a detail is not "not offered": those methods only exist where the probe said ready.
  assert.equal(await failureFor(404, { message: "404 page not found" }), "unavailable");
  for (const [status, body] of [
    [503, { code: "unavailable", message: "" }],
    [429, { code: "resource_exhausted", message: "" }],
    [500, { code: "internal", message: "" }],
    [502, { message: "bad gateway" }],
    [200, { state: "DIRECTORY_STATE_UNSPECIFIED" }],
  ] as const) {
    const { fake } = fakeBff(() => json(status, body));
    await assert.rejects(createBffDirectoryQuery({ baseUrl: BASE, fetch: fake }).getInfo(), (e: unknown) => failureOf(e) === "unavailable", `${status}`);
  }
  const net = createBffDirectoryQuery({ baseUrl: BASE, fetch: () => Promise.reject(new TypeError("Failed to fetch")) });
  await assert.rejects(net.getInfo(), (e: unknown) => failureOf(e) === "unavailable");
});

test("the probe is bounded: it carries the probe timeout and gives up when it is aborted", async () => {
  const { fake, seen } = fakeBff(() => json(200, { state: "DIRECTORY_STATE_NOT_CONFIGURED" }));
  await createBffDirectoryQuery({ baseUrl: BASE, fetch: fake }).getInfo();
  assert.equal(seen[0].headers.get("connect-timeout-ms"), String(PROBE_TIMEOUT_MS));
  const controller = new AbortController();
  const hang: typeof fetch = (_input, init) => new Promise((_, reject) => init?.signal?.addEventListener("abort", () => reject(new DOMException("aborted", "AbortError"))));
  const pending = createBffDirectoryQuery({ baseUrl: BASE, fetch: hang }).getInfo(controller.signal);
  controller.abort();
  await assert.rejects(pending, (e: unknown) => failureOf(e) === "unavailable");
});
