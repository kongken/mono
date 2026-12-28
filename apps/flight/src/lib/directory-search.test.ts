import assert from "node:assert/strict";
import { test } from "node:test";
import { EMPTY_FILTERS, type DirectoryFilters } from "./directory.ts";
import { addressFilters, addressForm, directoryFiltersFromText, formFilters } from "./directory-search.ts";
import { parseRoute, routeUrl } from "./route.ts";

// The one search box of the airport entry: what the directory does with what was typed there. A name or city is its
// keyword condition; something shaped like a code goes to its code condition, because the directory's keyword search
// does not look at codes (and a code typed in the one box must keep working, as it always did in the pilot).

test("a name or city is the directory's keyword condition", () => {
  assert.deepEqual(directoryFiltersFromText("tokyo", EMPTY_FILTERS), { ...EMPTY_FILTERS, q: "tokyo" });
  assert.deepEqual(directoryFiltersFromText("  tokyo   bay ", EMPTY_FILTERS), { ...EMPTY_FILTERS, q: "tokyo bay" });
});

test("something shaped like a code is the directory's code condition", () => {
  // Three letters are IATA; three or four letters or digits otherwise are ICAO (the pilot's own rule).
  assert.deepEqual(directoryFiltersFromText("HKG", EMPTY_FILTERS), { ...EMPTY_FILTERS, code: "HKG", field: "iata" });
  assert.deepEqual(directoryFiltersFromText("vhhh", EMPTY_FILTERS), { ...EMPTY_FILTERS, code: "VHHH", field: "icao" });
  assert.deepEqual(directoryFiltersFromText("  hkg ", EMPTY_FILTERS), { ...EMPTY_FILTERS, code: "HKG", field: "iata" });
  // Longer words are not codes, and neither are two letters (the directory's code condition would accept them, but the
  // one box has always treated them as text: only 3 and 3–4 are codes).
  assert.deepEqual(directoryFiltersFromText("hong kong", EMPTY_FILTERS), { ...EMPTY_FILTERS, q: "hong kong" });
  assert.deepEqual(directoryFiltersFromText("CX", EMPTY_FILTERS), { ...EMPTY_FILTERS, q: "CX" });
});

test("a code typed in the code field itself wins, and the box only carries the keyword", () => {
  const withCode = { ...EMPTY_FILTERS, code: "SCC", field: "iata" as const };
  assert.deepEqual(directoryFiltersFromText("hkg", withCode), { ...withCode, q: "hkg" });
  assert.deepEqual(directoryFiltersFromText("", withCode), { ...withCode, q: "" });
});

test("the other conditions are left exactly as they were", () => {
  const advanced = { ...EMPTY_FILTERS, scope: "all" as const, country: "JP", region: "JP-13", type: "heliport" };
  assert.deepEqual(directoryFiltersFromText("tokyo", advanced), { ...advanced, q: "tokyo" });
  assert.deepEqual(directoryFiltersFromText("hnd", advanced), { ...advanced, q: "", code: "HND", field: "iata" });
});

// The form and the address say the same thing in both directions: what Back, a reload or a shared link puts in the form
// asks for exactly what that address shows, so submitting it unchanged never changes the answer.
const ADDRESSES = [
  "",
  "?q=tokyo",
  "?q=HKG",
  "?q=hong",
  "?scope=passenger&q=hong",
  "?code=HKG&field=iata",
  "?code=VHHH&field=icao",
  "?code=HKG",
  "?code=VHHH&field=iata",
  "?scope=all&code=SCC&field=iata",
  "?country=NO&q=oslo",
  "?q=tokyo&code=HND&field=iata",
  "?view=directory&q=hnd",
  "?scope=all&country=JP&region=JP-13&type=heliport",
];

test("an address and the form it puts on screen ask for the same thing", () => {
  for (const search of ADDRESSES) {
    const route = parseRoute(search);
    assert.deepEqual(formFilters(addressForm(route)), addressFilters(route), search);
  }
});

test("writing the conditions of an address and reading them back changes nothing", () => {
  Object.assign(globalThis, { window: { location: { pathname: "/" } } });
  for (const search of ADDRESSES) {
    const filters = addressFilters(parseRoute(search));
    const written = routeUrl({ directory: { dir: "", filters } });
    assert.deepEqual(addressFilters(parseRoute(written.slice(1))), filters, `${search} -> ${written}`);
  }
});

test("a bare q is the box: a code in it is the code condition, and it stays in the box", () => {
  assert.deepEqual(addressFilters(parseRoute("?q=HKG")), { ...EMPTY_FILTERS, code: "HKG", field: "iata" });
  assert.deepEqual(addressForm(parseRoute("?q=HKG")), { text: "HKG", keyword: false, conditions: EMPTY_FILTERS });
  assert.deepEqual(addressFilters(parseRoute("?q=tokyo")), { ...EMPTY_FILTERS, q: "tokyo" });
});

test("a code the box produced goes back to the box, so the next search is not narrowed by it", () => {
  const form = addressForm(parseRoute("?code=HKG&field=iata"));
  assert.equal(form.text, "HKG");
  assert.equal(form.conditions.code, "");
  const next = (text: string): DirectoryFilters => formFilters({ ...form, text });
  assert.deepEqual(next("SBB"), { ...EMPTY_FILTERS, code: "SBB", field: "iata" });
  assert.deepEqual(next("tokyo"), { ...EMPTY_FILTERS, q: "tokyo" });
  // The other conditions stay.
  assert.deepEqual(addressForm(parseRoute("?scope=all&code=SCC&field=iata")).conditions, { ...EMPTY_FILTERS, scope: "all" });
});

test("a code only the code field can ask for stays in the code field", () => {
  for (const search of ["?code=HKG", "?code=ZZ-0004", "?code=VHHH&field=iata", "?q=tokyo&code=HND&field=iata"]) {
    const { filters } = parseRoute(search).directory!;
    assert.equal(addressForm(parseRoute(search)).conditions.code, filters.code, search);
  }
});

test("a keyword shaped like a code stays a keyword until the box is edited", () => {
  const form = addressForm(parseRoute("?scope=passenger&q=hong"));
  assert.deepEqual(form, { text: "hong", keyword: true, conditions: EMPTY_FILTERS });
  assert.deepEqual(formFilters({ ...form, conditions: { ...form.conditions, scope: "all" } }), { ...EMPTY_FILTERS, scope: "all", q: "hong" });
  assert.deepEqual(formFilters({ ...form, keyword: false }), { ...EMPTY_FILTERS, code: "HONG", field: "icao" });
});
