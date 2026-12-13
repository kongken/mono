import assert from "node:assert/strict";
import { test } from "node:test";
import { MAX_QUERY_LENGTH, classifyAirlineCode, planAirlineSearch } from "./airline-search.ts";

test("two letters or digits with a letter are IATA, three letters are ICAO, upper-cased", () => {
  assert.deepEqual(classifyAirlineCode("cx"), { type: "iata", value: "CX" });
  assert.deepEqual(classifyAirlineCode("5j"), { type: "iata", value: "5J" });
  assert.deepEqual(classifyAirlineCode("j5"), { type: "iata", value: "J5" });
  assert.deepEqual(classifyAirlineCode("cpa"), { type: "icao", value: "CPA" });
  assert.equal(classifyAirlineCode("12"), null); // no letter: not an IATA designator
  assert.equal(classifyAirlineCode("C"), null);
  assert.equal(classifyAirlineCode("CP1"), null); // an ICAO designator is three letters
  assert.equal(classifyAirlineCode("CPAA"), null);
  assert.equal(classifyAirlineCode("C-X"), null);
  assert.equal(classifyAirlineCode("Cathay Pacific"), null);
});

test("planAirlineSearch sends designators to GetAirline and everything else to ListAirlines", () => {
  assert.deepEqual(planAirlineSearch("   "), { kind: "browse" });
  assert.deepEqual(planAirlineSearch(" cx "), { kind: "code", code: { type: "iata", value: "CX" }, text: "cx" });
  assert.deepEqual(planAirlineSearch("CPA"), { kind: "code", code: { type: "icao", value: "CPA" }, text: "CPA" });
  assert.deepEqual(planAirlineSearch("Cathay  Pacific"), { kind: "text", text: "Cathay Pacific" });
  assert.deepEqual(planAirlineSearch("国泰"), { kind: "text", text: "国泰" });
  assert.deepEqual(planAirlineSearch("peach"), { kind: "text", text: "peach" });
  assert.deepEqual(planAirlineSearch("x".repeat(MAX_QUERY_LENGTH + 1)), { kind: "too-long" });
  assert.equal(planAirlineSearch("x".repeat(MAX_QUERY_LENGTH)).kind, "text");
});
