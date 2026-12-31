import assert from "node:assert/strict";
import { test } from "node:test";
import { cachedGeoCity, cachedGeoManifest, createGeoCache, loadGeoCity, loadGeoManifest, type GeoFetch } from "./geo-fetch.ts";
import { GEO_FORMAT, type GeoCityEntry } from "./geo-package.ts";

const BASE = "https://geo.example.test/metro";

const manifest = {
  format: GEO_FORMAT,
  schema_version: 1,
  built_at: "2026-12-31T09:00:00Z",
  snapshot: { directory: "0f3a1c9d2b7e4a55" },
  license: { attribution_text: "© OpenStreetMap contributors · ODbL 1.0" },
  files: { notice: { path: "NOTICE" } },
  cities: [{ slug: "beijing", path: "0f3a1c9d2b7e4a55/beijing.geojson", line_codes: ["beijing-1"], lines: 1, stations: 1 }],
};

const city = {
  type: "FeatureCollection",
  features: [
    { type: "Feature", properties: { kind: "line", line_code: "beijing-1" }, geometry: { type: "LineString", coordinates: [[116.2, 39.8], [116.4, 39.9]] } },
  ],
};

/** A fetch that answers from a table and records what it was asked, with which options. */
function serve(routes: Record<string, { status?: number; body?: unknown; json?: string }>): GeoFetch & { calls: { url: string; credentials: string | undefined; referrerPolicy: string | undefined }[] } {
  const calls: { url: string; credentials: string | undefined; referrerPolicy: string | undefined }[] = [];
  const fetchImpl = (async (input: RequestInfo | URL, init?: RequestInit) => {
    const url = String(input);
    calls.push({ url, credentials: init?.credentials, referrerPolicy: init?.referrerPolicy });
    const route = routes[url];
    if (!route) return new Response("", { status: 404 });
    if (route.status && route.status >= 400) return new Response("", { status: route.status });
    if (route.json !== undefined) return new Response(route.json, { status: 200, headers: { "content-type": "application/json" } });
    return new Response(JSON.stringify(route.body), { status: 200, headers: { "content-type": "application/json" } });
  }) as unknown as GeoFetch;
  return Object.assign(fetchImpl, { calls });
}

const MANIFEST_URL = `${BASE}/manifest.json`;
const CITY_URL = `${BASE}/0f3a1c9d2b7e4a55/beijing.geojson`;

test("the manifest is read from the package base, anonymously", async () => {
  const fetchImpl = serve({ [MANIFEST_URL]: { body: manifest } });
  const read = await loadGeoManifest(BASE, { fetch: fetchImpl });
  assert.equal(read.ok, true);
  assert.equal(read.ok && read.value.cities.get("beijing")?.path, "0f3a1c9d2b7e4a55/beijing.geojson");
  assert.equal(fetchImpl.calls.length, 1);
  // The session Cookie never travels to the package host, and the host is not told which page drew the map.
  assert.equal(fetchImpl.calls[0]!.credentials, "omit");
  assert.equal(fetchImpl.calls[0]!.referrerPolicy, "no-referrer");
});

test("a city document is read from the path the manifest names", async () => {
  const entry: GeoCityEntry = { slug: "beijing", path: "0f3a1c9d2b7e4a55/beijing.geojson", lineCodes: ["beijing-1"], lines: 1, stations: 1 };
  const fetchImpl = serve({ [CITY_URL]: { body: city } });
  const read = await loadGeoCity(BASE, entry, { fetch: fetchImpl });
  assert.equal(read.ok, true);
  assert.equal(read.ok && read.value.lines[0]?.code, "beijing-1");
  assert.equal(fetchImpl.calls[0]!.url, CITY_URL);
  assert.equal(fetchImpl.calls[0]!.credentials, "omit");
});

test("a missing, failing, unreadable or malformed package says which, in words a reader can act on", async () => {
  const cases: [string, Record<string, { status?: number; body?: unknown; json?: string }>, RegExp][] = [
    ["a package that is not there", {}, /不存在/],
    ["a host that fails", { [MANIFEST_URL]: { status: 500 } }, /暂时不可用/],
    ["a document that is not JSON", { [MANIFEST_URL]: { json: "{not json" } }, /无法解析|不可用/],
    ["a document of another format", { [MANIFEST_URL]: { body: { ...manifest, format: "other" } } }, /format/],
  ];
  for (const [what, routes, expected] of cases) {
    const read = await loadGeoManifest(BASE, { fetch: serve(routes) });
    assert.equal(read.ok, false, what);
    if (!read.ok) assert.match(read.error, expected, what);
  }
});

test("a city document the manifest cannot address is refused without a request", async () => {
  const fetchImpl = serve({});
  for (const path of ["/beijing.geojson", "../beijing.geojson", "https://other.example.test/beijing.geojson"]) {
    const read = await loadGeoCity(BASE, { slug: "beijing", path, lineCodes: [], lines: 0, stations: 0 }, { fetch: fetchImpl });
    assert.equal(read.ok, false, path);
  }
  assert.equal(fetchImpl.calls.length, 0);
});

test("a read that never answers times out instead of hanging the page", async () => {
  const hang = (async (_input: RequestInfo | URL, init?: RequestInit) => {
    // Only the abort ends it, as a host that accepts the connection and says nothing.
    return new Promise<Response>((_resolve, reject) => {
      init?.signal?.addEventListener("abort", () => reject(new DOMException("The operation was aborted.", "AbortError")));
    });
  }) as unknown as GeoFetch;
  const read = await loadGeoManifest(BASE, { fetch: hang, timeoutMs: 10 });
  assert.equal(read.ok, false);
  if (!read.ok) assert.match(read.error, /超时/);
});

test("the page's cache reads the manifest once and a city once, and does not remember a failure", async () => {
  const fetchImpl = serve({ [MANIFEST_URL]: { body: manifest }, [CITY_URL]: { body: city } });
  const cache = createGeoCache();
  const [first, second] = await Promise.all([cachedGeoManifest(cache, BASE, { fetch: fetchImpl }), cachedGeoManifest(cache, BASE, { fetch: fetchImpl })]);
  assert.equal(first.ok && second.ok, true);
  // Two callers share one request rather than racing for it.
  assert.equal(fetchImpl.calls.length, 1);
  const third = await cachedGeoManifest(cache, BASE, { fetch: fetchImpl });
  assert.equal(third.ok, true);
  assert.equal(fetchImpl.calls.length, 1);

  const entry = cache.manifest!.cities.get("beijing")!;
  await cachedGeoCity(cache, BASE, entry, { fetch: fetchImpl });
  await cachedGeoCity(cache, BASE, entry, { fetch: fetchImpl });
  assert.equal(fetchImpl.calls.length, 2);

  // A failure is not kept: the retry reaches the host again.
  const broken = serve({});
  const failed = await cachedGeoManifest(createGeoCache(), BASE, { fetch: broken });
  assert.equal(failed.ok, false);
  assert.equal(broken.calls.length, 1);
  const retried = serve({ [MANIFEST_URL]: { body: manifest } });
  const cache2 = createGeoCache();
  assert.equal((await cachedGeoManifest(cache2, BASE, { fetch: broken })).ok, false);
  assert.equal((await cachedGeoManifest(cache2, BASE, { fetch: retried })).ok, true);
  assert.equal(retried.calls.length, 1);
});
