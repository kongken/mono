import assert from "node:assert/strict";
import { test } from "node:test";
import { coordinate, EMPTY_FILTERS, filterProblem, filtersKey, hasCodes, httpsLink, isClosed, isSourceId, normalizeFilters, typeLabel, type DirectoryAirport } from "./directory.ts";
import { directoryParams, parseDirectoryRoute } from "./directory-route.ts";
import { isDetail, parseRoute, routeUrl } from "./route.ts";
import { parseDirectoryFlag } from "./source-gate.ts";

test("filters are normalised the way the service reads them", () => {
  const f = normalizeFilters({ scope: "all", q: "  tokyo   bay ", country: " jp ", region: "jp-13", type: "heliport", code: " hnd ", field: "iata" });
  assert.deepEqual(f, { scope: "all", q: "tokyo bay", country: "JP", region: "JP-13", type: "heliport", code: "HND", field: "iata" });
  // A code field without a code means nothing.
  assert.equal(normalizeFilters({ ...EMPTY_FILTERS, field: "icao" }).field, "any");
});

test("conditions that cannot be valid are refused before anything is sent", () => {
  assert.equal(filterProblem(EMPTY_FILTERS), null);
  assert.match(filterProblem({ ...EMPTY_FILTERS, q: "x".repeat(101) }) ?? "", /100/);
  assert.match(filterProblem({ ...EMPTY_FILTERS, country: "JPN" }) ?? "", /两个字母/);
  assert.match(filterProblem({ ...EMPTY_FILTERS, country: "J1" }) ?? "", /两个字母/);
  assert.match(filterProblem({ ...EMPTY_FILTERS, region: "JP" }) ?? "", /US-CA/);
  assert.match(filterProblem({ ...EMPTY_FILTERS, code: "AB CD" }) ?? "", /连字符/);
  assert.equal(filterProblem({ ...EMPTY_FILTERS, country: "JP", region: "JP-13", code: "HND", q: "tokyo" }), null);
});

test("every condition is part of a result list's identity", () => {
  const base = filtersKey(EMPTY_FILTERS);
  for (const change of [{ scope: "all" }, { q: "a" }, { country: "JP" }, { region: "JP-13" }, { type: "closed" }, { code: "HND" }, { field: "iata" }] as const) {
    assert.notEqual(filtersKey({ ...EMPTY_FILTERS, ...change }), base, JSON.stringify(change));
  }
});

test("the directory address round-trips every condition and never carries a page token", () => {
  const route = parseDirectoryRoute("?view=directory&scope=all&q=tokyo&country=jp&region=JP-13&type=heliport&code=hnd&field=icao");
  assert.deepEqual(route, { dir: "", filters: { scope: "all", q: "tokyo", country: "JP", region: "JP-13", type: "heliport", code: "HND", field: "icao" } });
  assert.equal(directoryParams(route!).toString(), "view=directory&scope=all&q=tokyo&country=JP&region=JP-13&type=heliport&code=HND&field=icao");
  assert.equal(parseDirectoryRoute("?view=directory&page_token=abc")?.filters.q, "");
  assert.equal(directoryParams(parseDirectoryRoute("?view=directory&page_token=abc")!).toString(), "view=directory");
  // Unknown values fall back to the default scope and code field.
  assert.deepEqual(parseDirectoryRoute("?view=directory&scope=everything&field=gps")?.filters, EMPTY_FILTERS);
});

test("a detail address is a source id; anything else is flagged, and the other views win as they always did", () => {
  assert.deepEqual(parseDirectoryRoute("?dir=4170"), { dir: "4170", filters: EMPTY_FILTERS });
  assert.equal(parseDirectoryRoute("?dir=04")?.dir, "invalid");
  assert.equal(parseDirectoryRoute("?dir=abc")?.dir, "invalid");
  assert.equal(parseDirectoryRoute("?airport=HKG&dir=3"), null);
  assert.equal(parseDirectoryRoute("?airline=CX&view=directory"), null);
  assert.equal(parseDirectoryRoute("?q=hong"), null);
  assert.equal(parseDirectoryRoute(""), null);
});

test("the app route reads directory addresses and leaves every other address as it was", () => {
  assert.equal(parseRoute("?view=directory").view, "directory");
  assert.equal(parseRoute("?dir=3").view, "directory");
  assert.equal(isDetail(parseRoute("?dir=3")), true);
  assert.equal(isDetail(parseRoute("?view=directory&q=x")), false);
  assert.deepEqual(parseRoute("?airport=HKG&dir=3"), { view: "airports", q: "", airport: "HKG", airline: "" });
  assert.deepEqual(parseRoute("?q=hong"), { view: "airports", q: "hong", airport: "", airline: "" });
});

test("routeUrl writes the directory address, and nothing else mentions it", () => {
  Object.assign(globalThis, { window: { location: { pathname: "/" } } });
  assert.equal(routeUrl({ view: "directory" }), "/?view=directory");
  assert.equal(routeUrl({ view: "directory", directory: { dir: "", filters: { ...EMPTY_FILTERS, scope: "all", country: "JP" } } }), "/?view=directory&scope=all&country=JP");
  assert.equal(routeUrl({ view: "directory", directory: { dir: "3", filters: EMPTY_FILTERS } }), "/?dir=3");
  assert.equal(routeUrl({ view: "airports", q: "hong" }), "/?q=hong");
  assert.equal(routeUrl({ airport: "HKG" }), "/?airport=HKG");
  assert.equal(routeUrl({}), "/");
});

test("the build switch is off unless it is asked for, and a typo fails the build", () => {
  for (const raw of [undefined, "", "  ", "0", "false", "OFF"]) assert.deepEqual(parseDirectoryFlag(raw), { ok: true, enabled: false }, String(raw));
  for (const raw of ["1", "true", "On", " 1 "]) assert.deepEqual(parseDirectoryFlag(raw), { ok: true, enabled: true }, raw);
  for (const raw of ["yes", "2", "enable", "truee"]) assert.equal(parseDirectoryFlag(raw).ok, false, raw);
});

const record = (over: Partial<DirectoryAirport>): DirectoryAirport => ({
  sourceId: "1", ident: "", type: "small_airport", name: "n", latitudeDeg: "", longitudeDeg: "", elevationFt: "", isoCountry: "", isoRegion: "", municipality: "",
  scheduledService: "", icaoCode: "", iataCode: "", gpsCode: "", localCode: "", homeLink: "", wikipediaLink: "", inDefaultScope: false, countryName: "", regionName: "", ...over,
});

test("a closed airport is recognised, and a record without codes says so", () => {
  assert.equal(isClosed(record({ type: "closed" })), true);
  assert.equal(isClosed(record({ type: "small_airport" })), false);
  assert.equal(hasCodes(record({})), false);
  assert.equal(hasCodes(record({ gpsCode: "ZAAA", localCode: "X" })), false, "GPS and local codes are not IATA or ICAO codes");
  assert.equal(hasCodes(record({ iataCode: "HND" })), true);
  assert.equal(typeLabel("closed"), "已关闭");
  assert.equal(typeLabel("weird_type"), "类型：weird_type");
  assert.equal(typeLabel(""), "类型未提供");
});

test("only https addresses are links, and the source id is the canonical decimal", () => {
  assert.equal(httpsLink("https://example.test/a"), "https://example.test/a");
  for (const bad of ["http://example.test", "javascript:alert(1)", "ftp://x", "https://u:p@example.test", "example.test", ""]) assert.equal(httpsLink(bad), null, bad);
  assert.equal(isSourceId("4170"), true);
  for (const bad of ["", "0", "04", "-1", "1.5", "abc", "1".repeat(21)]) assert.equal(isSourceId(bad), false, bad);
});

test("coordinates keep their hemisphere and are never filled in", () => {
  assert.equal(coordinate("22.3089", "lat"), "22.3089° 北纬");
  assert.equal(coordinate("-34.5592", "lat"), "34.5592° 南纬");
  assert.equal(coordinate("-58.4156", "lon"), "58.4156° 西经");
  for (const bad of ["", " ", "x", "91", "181", "NaN"]) assert.equal(coordinate(bad, bad === "181" ? "lon" : "lat"), null, bad);
});
