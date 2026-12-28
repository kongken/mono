import assert from "node:assert/strict";
import { test } from "node:test";
import { coordinate, EMPTY_FILTERS, filterProblem, filtersKey, hasCodes, httpsLink, isClosed, isSourceId, normalizeFilters, typeLabel, type DirectoryAirport } from "./directory.ts";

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
