import assert from "node:assert/strict";
import { test } from "node:test";
import {
  fitExtent,
  geoPackageUrl,
  GEO_ATTRIBUTION,
  GEO_NOTE,
  GEO_NOTE_PLAIN,
  GEO_STATION_MIN_ZOOM,
  GEO_UNKNOWN_COLOR,
  linesInDrawOrder,
  lineStyle,
  lineWidthAt,
  parseGeoBaseUrl,
  parseGeoCity,
  parseGeoManifest,
  planLinePaint,
  stationsVisibleAt,
  type GeoBBox,
} from "./geo-package.ts";

const BASE = "https://geo.example.test/metro";

test("the package address is optional, and when set it must be a usable http(s) base without a key", () => {
  assert.deepEqual(parseGeoBaseUrl(undefined), { ok: true, url: null });
  assert.deepEqual(parseGeoBaseUrl(""), { ok: true, url: null });
  assert.deepEqual(parseGeoBaseUrl("   "), { ok: true, url: null });
  assert.deepEqual(parseGeoBaseUrl(BASE), { ok: true, url: BASE });
  // A trailing slash is kept out of the base: every request appends its own path.
  assert.deepEqual(parseGeoBaseUrl(`${BASE}/`), { ok: true, url: BASE });
  assert.deepEqual(parseGeoBaseUrl("https://geo.example.test"), { ok: true, url: "https://geo.example.test" });
  assert.deepEqual(parseGeoBaseUrl("http://127.0.0.1:8080/geo/"), { ok: true, url: "http://127.0.0.1:8080/geo" });
});

test("an unusable package address is refused, naming the build variable", () => {
  for (const raw of ["geo.example.test", "/geo", "ftp://geo.example.test", `${BASE}?key=1`, `${BASE}#top`, "https://user:pw@geo.example.test"]) {
    const result = parseGeoBaseUrl(raw, { name: "VITE_METRO_GEOJSON_BASE_URL" });
    assert.equal(result.ok, false, raw);
    if (!result.ok) assert.match(result.error, /VITE_METRO_GEOJSON_BASE_URL/);
  }
  const query = parseGeoBaseUrl(`${BASE}?`);
  assert.equal(query.ok, false);
  if (!query.ok) assert.match(query.error, /query string or fragment/);
});

test("a path inside the package cannot leave the package", () => {
  assert.equal(geoPackageUrl(BASE, "manifest.json"), `${BASE}/manifest.json`);
  assert.equal(geoPackageUrl(BASE, "0f3a/beijing.geojson"), `${BASE}/0f3a/beijing.geojson`);
  assert.equal(geoPackageUrl("https://geo.example.test", "NOTICE"), "https://geo.example.test/NOTICE");
  for (const bad of ["", " ", "/manifest.json", "//other.example.test/x", "../manifest.json", "a/../../manifest.json", "https://evil.example.test/x", "javascript:alert(1)", "a/./b"]) {
    assert.equal(geoPackageUrl(BASE, bad), null, bad);
  }
});

const manifest = {
  format: "metro-osm-geo",
  schema_version: 1,
  built_at: "2026-12-31T09:00:00Z",
  snapshot: { id: "0f3a1c9d2b7e4a55", directory: "0f3a1c9d2b7e4a55", extracts: [], replication_timestamp: "2026-12-30T21:21:26Z", writing_tools: [] },
  source: { provider: "OpenStreetMap", copyright_url: "https://www.openstreetmap.org/copyright" },
  license: { id: "ODbL-1.0", url: "https://opendatacommons.org/licenses/odbl/1-0/", attribution_text: "© OpenStreetMap contributors · ODbL 1.0" },
  files: { notice: { path: "NOTICE" }, report: { path: "report.json" }, city_pattern: "0f3a1c9d2b7e4a55/{city_slug}.geojson" },
  cities: [
    {
      slug: "beijing",
      path: "0f3a1c9d2b7e4a55/beijing.geojson",
      line_codes: ["beijing-1", "beijing-batong"],
      lines: 2,
      stations: 3,
      bbox: [116.1, 39.7, 116.8, 40.1],
      center: [116.45, 39.9],
    },
    { slug: "macau", path: "0f3a1c9d2b7e4a55/macau.geojson", line_codes: [], lines: 1, stations: 0 },
    // Malformed entries are skipped, not fatal.
    { slug: "", path: "0f3a1c9d2b7e4a55/empty.geojson" },
    { slug: "nowhere" },
  ],
};

test("a manifest of the contract is read into the cities it lists", () => {
  const result = parseGeoManifest(manifest);
  assert.equal(result.ok, true);
  if (!result.ok) return;
  assert.equal(result.manifest.snapshot, "0f3a1c9d2b7e4a55");
  assert.equal(result.manifest.attribution, GEO_ATTRIBUTION);
  assert.equal(result.manifest.notice, "NOTICE");
  assert.deepEqual([...result.manifest.cities.keys()], ["beijing", "macau"]);
  const beijing = result.manifest.cities.get("beijing")!;
  assert.deepEqual(beijing.lineCodes, ["beijing-1", "beijing-batong"]);
  assert.deepEqual(beijing.bbox, [116.1, 39.7, 116.8, 40.1]);
  assert.deepEqual(beijing.center, [116.45, 39.9]);
  // A city without an extent is still a city: the catalog position is the fallback, not a reason to drop it.
  assert.equal(result.manifest.cities.get("macau")!.bbox, undefined);
});

test("a manifest of another format, another schema, or with no usable city is refused", () => {
  for (const broken of [
    null,
    [],
    "manifest",
    { ...manifest, format: "metro-geo" },
    { ...manifest, schema_version: 2 },
    { ...manifest, snapshot: {} },
    { ...manifest, cities: [] },
    { ...manifest, cities: [{ slug: "", path: "" }] },
  ]) {
    assert.equal(parseGeoManifest(broken).ok, false, JSON.stringify(broken)?.slice(0, 60));
  }
});

test("the manifest's credit is used when it states one, and the standard credit otherwise", () => {
  const stated = parseGeoManifest({ ...manifest, license: { attribution_text: "© OpenStreetMap contributors, ODbL" } });
  assert.equal(stated.ok && stated.manifest.attribution, "© OpenStreetMap contributors, ODbL");
  const missing = parseGeoManifest({ ...manifest, license: {} });
  assert.equal(missing.ok && missing.manifest.attribution, GEO_ATTRIBUTION);
});

const city = {
  type: "FeatureCollection",
  features: [
    {
      type: "Feature",
      properties: { kind: "line", line_code: "beijing-1" },
      geometry: { type: "MultiLineString", coordinates: [[[116.2, 39.8], [116.4, 39.9]], [[116.5, 39.9], [116.7, 40.0]]] },
    },
    {
      type: "Feature",
      properties: { kind: "line", line_code: "beijing-batong" },
      geometry: { type: "LineString", coordinates: [[116.4, 39.9], [116.6, 39.95]] },
    },
    // No line_code: the display cannot name it, so it is dropped rather than drawn grey.
    { type: "Feature", properties: { kind: "line" }, geometry: { type: "LineString", coordinates: [[116, 39], [116.1, 39.1]] } },
    // A track of one point is not a track.
    { type: "Feature", properties: { kind: "line", line_code: "beijing-1" }, geometry: { type: "LineString", coordinates: [[116.4, 39.9]] } },
    {
      type: "Feature",
      properties: { kind: "station", name: "四惠", line_codes: ["beijing-1", "beijing-batong"], station_id: 1 },
      geometry: { type: "Point", coordinates: [116.5, 39.9] },
    },
    // A station outside the lines still widens the extent: it is drawn, so it must be reachable.
    {
      type: "Feature",
      properties: { kind: "station", name: "环球度假区", line_codes: ["beijing-batong"] },
      geometry: { type: "Point", coordinates: [116.67, 39.86] },
    },
    { type: "Feature", properties: { kind: "station", name: "broken" }, geometry: { type: "Point", coordinates: ["116.5", null] } },
  ],
};

test("a city document keeps the lines the catalog can name, and the extent of everything it draws", () => {
  const result = parseGeoCity(city);
  assert.equal(result.ok, true);
  if (!result.ok) return;
  assert.deepEqual(result.city.lines.map((l) => l.code), ["beijing-1", "beijing-batong"]);
  // A LineString becomes one segment; a MultiLineString keeps its parts.
  assert.equal(result.city.lines[0]!.segments.length, 2);
  assert.equal(result.city.lines[1]!.segments.length, 1);
  assert.deepEqual(result.city.stations.map((s) => s.name), ["四惠", "环球度假区"]);
  assert.deepEqual(result.city.stations[0]!.lineCodes, ["beijing-1", "beijing-batong"]);
  assert.deepEqual(result.city.bbox, [116.2, 39.8, 116.7, 40.0]);
});

test("a city document that draws no line, or is not a FeatureCollection, is refused", () => {
  for (const broken of [
    null,
    {},
    { type: "FeatureCollection" },
    { type: "Feature", features: [] },
    { type: "FeatureCollection", features: [] },
    { type: "FeatureCollection", features: [{ type: "Feature", properties: { kind: "line" }, geometry: { type: "Point", coordinates: [1, 2] } }] },
  ]) {
    assert.equal(parseGeoCity(broken).ok, false, JSON.stringify(broken)?.slice(0, 60));
  }
});

test("a visitor's network is drawn whole, and a rider's ridden lines are drawn on top of the rest", () => {
  const catalog = new Set(["beijing-1", "beijing-batong", "beijing-2"]);
  // Nobody signed in: nothing is marked ridden, and lineStyle paints every known line at full strength.
  const visitor = planLinePaint(["beijing-1", "beijing-batong"], catalog, { ridden: null });
  assert.deepEqual(visitor, [
    { code: "beijing-1", tier: "base" },
    { code: "beijing-batong", tier: "base" },
  ]);
  assert.equal(lineStyle("#E4002B", { tier: "base", hasRideSet: false }).highlighted, true);
  // The ridden line is on top; the through-running overlap cannot hide it.
  const rider = planLinePaint(["beijing-1", "beijing-batong"], catalog, { ridden: new Set(["beijing-1"]) });
  assert.deepEqual(linesInDrawOrder(rider), [
    { code: "beijing-batong", tier: "base" },
    { code: "beijing-1", tier: "ridden" },
  ]);
  // A rider with no record in this city gets the visitor's view of it: nothing recedes.
  const elsewhere = planLinePaint(["beijing-1", "beijing-batong"], catalog, { ridden: new Set(["shanghai-1"]) });
  assert.deepEqual(elsewhere.map((l) => l.tier), ["base", "base"]);
});

test("the page's own filter is reflected in the map without hiding the filtered lines entirely", () => {
  const catalog = new Set(["beijing-1", "beijing-batong"]);
  const ridden = new Set(["beijing-1"]);
  // "已坐过" keeps the ridden line at full strength and lets the other recede.
  const onlyRidden = planLinePaint(["beijing-1", "beijing-batong"], catalog, { ridden, filter: "ridden" });
  assert.deepEqual(onlyRidden, [
    { code: "beijing-1", tier: "ridden" },
    { code: "beijing-batong", tier: "muted" },
  ]);
  // "未坐过" keeps the unridden line at full strength, in the band a narrowing filter draws kept lines in.
  const onlyTodo = planLinePaint(["beijing-1", "beijing-batong"], catalog, { ridden, filter: "todo" });
  assert.deepEqual(onlyTodo, [
    { code: "beijing-1", tier: "muted" },
    { code: "beijing-batong", tier: "focus" },
  ]);
  // Drawing order puts the muted band under the kept one, whatever order the document gave them in.
  assert.deepEqual(linesInDrawOrder(onlyTodo), [
    { code: "beijing-1", tier: "muted" },
    { code: "beijing-batong", tier: "focus" },
  ]);
  // A filter is only meaningful against a ride set: for a visitor "all" is the only view that exists.
  assert.deepEqual(planLinePaint(["beijing-1"], catalog, { ridden: null, filter: "todo" }), [{ code: "beijing-1", tier: "base" }]);
});

test("a reader with no record in this city sees the whole network, exactly as a visitor does", () => {
  const catalog = new Set(["beijing-1", "beijing-batong"]);
  // The page passes null when none of the reader's records touch this city: nothing is ridden here, so nothing recedes.
  const here = planLinePaint(["beijing-1", "beijing-batong"], catalog, { ridden: null });
  assert.deepEqual(here.map((l) => l.tier), ["base", "base"]);
  assert.equal(lineStyle("#E4002B", { tier: "base", hasRideSet: false }).highlighted, true);
  assert.equal(lineStyle("#E4002B", { tier: "base", hasRideSet: true }).highlighted, false);
});

test("a code the catalog does not have is neutral grey, and never takes a catalog colour", () => {
  const catalog = new Set(["beijing-1"]);
  const plan = planLinePaint(["beijing-1", "beijing-99", "beijing-1"], catalog, { ridden: new Set(["beijing-1"]) });
  assert.deepEqual(plan, [
    { code: "beijing-1", tier: "ridden" },
    { code: "beijing-99", tier: "unknown" },
  ]);
  // It is drawn under every known line, even the muted ones.
  assert.deepEqual(linesInDrawOrder(plan), [
    { code: "beijing-99", tier: "unknown" },
    { code: "beijing-1", tier: "ridden" },
  ]);
  const style = lineStyle("#E4002B", { tier: "unknown", hasRideSet: true });
  assert.equal(style.color, GEO_UNKNOWN_COLOR);
  assert.equal(style.highlighted, false);
});

test("the paint separates a ridden line from an unridden one, and a visitor sees the full-strength network", () => {
  const ridden = lineStyle("#E4002B", { tier: "ridden", hasRideSet: true });
  const rest = lineStyle("#97D700", { tier: "base", hasRideSet: true });
  const visitor = lineStyle("#97D700", { tier: "base", hasRideSet: false });
  const muted = lineStyle("#97D700", { tier: "muted", hasRideSet: true });
  const kept = lineStyle("#97D700", { tier: "focus", hasRideSet: true });
  assert.equal(ridden.color, "#E4002B");
  assert.equal(ridden.opacity, 1);
  assert.equal(ridden.highlighted, true);
  assert.ok(rest.opacity < ridden.opacity);
  assert.ok(rest.width < ridden.width);
  assert.equal(rest.highlighted, false);
  assert.ok(muted.opacity < rest.opacity);
  // The visitor's whole network reads like a ridden line: full colour, full width.
  assert.deepEqual(visitor, { ...ridden, color: "#97D700" });
  // What a narrowing filter keeps reads at full strength too: the map says what the list says.
  assert.deepEqual(kept, { ...ridden, color: "#97D700" });
  // A colour the catalog should never carry does not paint the map with nothing.
  assert.equal(lineStyle("E4002B", { tier: "ridden", hasRideSet: true }).color, "#5b6660");
  assert.equal(lineStyle("red", { tier: "ridden", hasRideSet: true }).color, "#5b6660");
});

test("a line is wider as the view closes in, and stations appear only when there is room for their names", () => {
  assert.ok(lineWidthAt(7) < lineWidthAt(10));
  assert.ok(lineWidthAt(10) < lineWidthAt(12));
  assert.ok(lineWidthAt(12) < lineWidthAt(14));
  assert.equal(stationsVisibleAt(GEO_STATION_MIN_ZOOM - 0.01), false);
  assert.equal(stationsVisibleAt(GEO_STATION_MIN_ZOOM), true);
});

test("the view fits the document's extent, then the manifest's, then the catalog position", () => {
  const document: GeoBBox = [116.2, 39.8, 116.7, 40.0];
  assert.deepEqual(fitExtent(document, [116.4, 39.9]), document);
  assert.deepEqual(fitExtent(undefined, [116.4, 39.9]), [116.4, 39.9, 116.4, 39.9]);
  assert.equal(fitExtent(null, undefined), null);
  assert.equal(fitExtent(null, null), null);
  assert.equal(fitExtent(null, [Number.NaN, 39.9]), null);
});

test("the note under the map names where the geometry came from and where the ride state did", () => {
  assert.match(GEO_NOTE, /OpenStreetMap（ODbL 1\.0）/);
  assert.match(GEO_NOTE, /乘坐记录/);
  assert.match(GEO_NOTE_PLAIN, /不含本站的线路与乘坐记录/);
  assert.notEqual(GEO_NOTE, GEO_NOTE_PLAIN);
});
