import assert from "node:assert/strict";
import { test } from "node:test";
import { OFFICIAL_DEPARTURES, officialDeparturesFor } from "./official-links.ts";

test("HKG has the hand-checked official departures page", () => {
  assert.equal(officialDeparturesFor("HKG")?.url, "https://www.hongkongairport.com/en/flights/departures/passenger.page");
});

test("an airport that was not checked has no link", () => {
  assert.equal(officialDeparturesFor("SZX"), null);
  assert.equal(officialDeparturesFor("VHHH"), null); // keyed by IATA: the page resolves ICAO to IATA first
  assert.equal(officialDeparturesFor("toString"), null);
  assert.equal(officialDeparturesFor("__proto__"), null);
});

test("every entry is a keyed, https, dated link", () => {
  for (const [iata, link] of Object.entries(OFFICIAL_DEPARTURES)) {
    assert.match(iata, /^[A-Z]{3}$/);
    assert.equal(new URL(link.url).protocol, "https:");
    assert.match(link.checkedOn, /^\d{4}-\d{2}-\d{2}$/);
    assert.notEqual(link.operator, "");
  }
});
