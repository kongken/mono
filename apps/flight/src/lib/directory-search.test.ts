import assert from "node:assert/strict";
import { test } from "node:test";
import { EMPTY_FILTERS } from "./directory.ts";
import { directoryFiltersFromText } from "./directory-search.ts";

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
