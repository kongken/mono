import assert from "node:assert/strict";
import { test } from "node:test";
import { EMPTY_FILTERS } from "./directory.ts";
import { directoryParams, parseDirectoryRoute } from "./directory-route.ts";
import { isDetail, parseRoute, routeUrl } from "./route.ts";

test("the plain addresses of the one airport entry", () => {
  assert.deepEqual(parseRoute(""), { view: "airports", q: "", airport: "", airline: "" });
  assert.deepEqual(parseRoute("?q=hong"), { view: "airports", q: "hong", airport: "", airline: "" });
  assert.deepEqual(parseRoute("?airport=HKG"), { view: "airports", q: "", airport: "HKG", airline: "" });
});

test("the airline addresses select the airline view", () => {
  assert.deepEqual(parseRoute("?view=airlines"), { view: "airlines", q: "", airport: "", airline: "" });
  assert.deepEqual(parseRoute("?view=airlines&q=cathay"), { view: "airlines", q: "cathay", airport: "", airline: "" });
  assert.deepEqual(parseRoute("?airline=CX"), { view: "airlines", q: "", airport: "", airline: "CX" });
});

test("a detail wins over a list, and an airport detail over an airline one", () => {
  assert.deepEqual(parseRoute("?airline=CX&view=airlines&q=x"), { view: "airlines", q: "x", airport: "", airline: "CX" });
  assert.deepEqual(parseRoute("?airport=HKG&airline=CX"), { view: "airports", q: "", airport: "HKG", airline: "" });
  assert.deepEqual(parseRoute("?airport=HKG&view=airlines"), { view: "airports", q: "", airport: "HKG", airline: "" });
  assert.equal(isDetail(parseRoute("?airline=CX")), true);
  assert.equal(isDetail(parseRoute("?airport=HKG")), true);
  assert.equal(isDetail(parseRoute("?view=airlines&q=x")), false);
  assert.equal(isDetail(parseRoute("")), false);
});

test("an unknown view is the airport view", () => {
  assert.equal(parseRoute("?view=flights").view, "airports");
  assert.equal(parseRoute("?view=").view, "airports");
});

// The entry is one tab: a directory address is the airport view's address, never a third view.
test("a directory address is the airport view, with the directory's conditions attached", () => {
  const route = parseRoute("?view=directory&scope=all&q=tokyo");
  assert.equal(route.view, "airports");
  assert.equal(route.q, "tokyo");
  assert.deepEqual(route.directory, { dir: "", filters: { ...EMPTY_FILTERS, scope: "all", q: "tokyo" } });
  assert.equal(isDetail(parseRoute("?dir=3")), true);
  assert.equal(isDetail(parseRoute("?view=directory&q=x")), false);
  assert.deepEqual(parseRoute("?airport=HKG&dir=3"), { view: "airports", q: "", airport: "HKG", airline: "" });
});

// The address older links use keeps working; new addresses never write it.
test("the older view=directory links are read and never written", () => {
  const older = parseDirectoryRoute("?view=directory&scope=all&q=tokyo&country=jp&region=JP-13&type=heliport&code=hnd&field=icao");
  assert.deepEqual(older, { dir: "", filters: { scope: "all", q: "tokyo", country: "JP", region: "JP-13", type: "heliport", code: "HND", field: "icao" } });
  assert.equal(directoryParams(older!).toString(), "scope=all&q=tokyo&country=JP&region=JP-13&type=heliport&code=HND&field=icao");
  assert.equal(parseDirectoryRoute("?view=directory&page_token=abc")?.filters.q, "");
  assert.equal(directoryParams(parseDirectoryRoute("?view=directory&page_token=abc")!).toString(), "");
  assert.deepEqual(parseDirectoryRoute("?view=directory&scope=everything&field=gps")?.filters, EMPTY_FILTERS);
  // A new address that carries only the conditions round-trips without the older `view`.
  assert.equal(directoryParams({ dir: "", filters: { ...EMPTY_FILTERS, scope: "all", country: "JP" } }).toString(), "scope=all&country=JP");
  assert.equal(parseDirectoryRoute("?scope=all&country=JP")?.filters.country, "JP");
});

test("the directory's own parameters make an address a directory one; a bare q does not", () => {
  // Both sources answer this same address; only the directory's own parameters (or the older view) make it a directory one.
  assert.equal(parseDirectoryRoute("?q=tokyo"), null);
  assert.equal(parseDirectoryRoute("?view=airlines&q=tokyo"), null);
  for (const search of ["?country=JP", "?region=JP-13", "?type=heliport", "?code=HND", "?scope=all", "?dir=3", "?view=directory"]) {
    assert.notEqual(parseDirectoryRoute(search), null, search);
  }
});

test("a detail address is a source id; anything else is flagged", () => {
  assert.deepEqual(parseDirectoryRoute("?dir=4170"), { dir: "4170", filters: EMPTY_FILTERS });
  assert.equal(parseDirectoryRoute("?dir=04")?.dir, "invalid");
  assert.equal(parseDirectoryRoute("?dir=abc")?.dir, "invalid");
  assert.equal(parseDirectoryRoute("?airport=HKG&dir=3"), null);
  assert.equal(parseDirectoryRoute("?airline=CX&view=directory"), null);
  assert.equal(parseDirectoryRoute(""), null);
});

test("routeUrl writes clean root addresses and keeps the older ones readable", () => {
  Object.assign(globalThis, { window: { location: { pathname: "/" } } });
  // The same address as before for a plain search: one box, whichever source answers it.
  assert.equal(routeUrl({ q: "hong" }), "/?q=hong");
  assert.equal(routeUrl({ view: "airports", q: "hong" }), "/?q=hong");
  assert.equal(routeUrl({ view: "airports" }), "/");
  // The directory's own conditions, with no `view=directory` in front of them.
  assert.equal(routeUrl({ directory: { dir: "", filters: EMPTY_FILTERS } }), "/");
  assert.equal(routeUrl({ directory: { dir: "", filters: { ...EMPTY_FILTERS, q: "tokyo" } } }), "/?q=tokyo");
  assert.equal(routeUrl({ directory: { dir: "", filters: { ...EMPTY_FILTERS, scope: "all", country: "JP" } } }), "/?scope=all&country=JP");
  // A keyword shaped like a code writes its scope out, or the bare `?q=` would be read as that code.
  assert.equal(routeUrl({ directory: { dir: "", filters: { ...EMPTY_FILTERS, q: "hong" } } }), "/?scope=passenger&q=hong");
  assert.equal(routeUrl({ directory: { dir: "", filters: { ...EMPTY_FILTERS, q: "oslo", country: "NO" } } }), "/?q=oslo&country=NO");
  assert.equal(routeUrl({ directory: { dir: "3", filters: EMPTY_FILTERS } }), "/?dir=3");
  assert.equal(routeUrl({ view: "airlines" }), "/?view=airlines");
  assert.equal(routeUrl({ view: "airlines", q: "cathay" }), "/?view=airlines&q=cathay");
  assert.equal(routeUrl({ airport: "HKG" }), "/?airport=HKG");
  assert.equal(routeUrl({ airline: "CX" }), "/?airline=CX");
  assert.equal(routeUrl({}), "/");
  // A directory record's own filters are not carried in its address (as before).
  assert.equal(routeUrl({ directory: { dir: "3", filters: { ...EMPTY_FILTERS, q: "tokyo" } } }), "/?dir=3");
});
