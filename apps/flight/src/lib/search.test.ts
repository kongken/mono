import assert from "node:assert/strict";
import { test } from "node:test";
import { MAX_QUERY_LENGTH, classifyCode, normalizeQuery, planSearch } from "./search.ts";

test("normalizeQuery trims and folds white space", () => {
  assert.equal(normalizeQuery("  hong \t  kong\n"), "hong kong");
});

test("three letters are IATA, three or four letters or digits otherwise are ICAO, upper-cased", () => {
  assert.deepEqual(classifyCode("hkg"), { type: "iata", value: "HKG" });
  assert.deepEqual(classifyCode("VHHH"), { type: "icao", value: "VHHH" });
  assert.deepEqual(classifyCode("k2x"), { type: "icao", value: "K2X" });
  assert.equal(classifyCode("HK"), null);
  assert.equal(classifyCode("hong kong"), null);
  assert.equal(classifyCode("H-KG"), null);
  assert.equal(classifyCode("ABCDE"), null);
});

test("planSearch sends codes to GetAirport and everything else to ListAirports", () => {
  assert.deepEqual(planSearch("   "), { kind: "browse" });
  assert.deepEqual(planSearch(" hkg "), { kind: "code", code: { type: "iata", value: "HKG" }, text: "hkg" });
  assert.deepEqual(planSearch("vhhh"), { kind: "code", code: { type: "icao", value: "VHHH" }, text: "vhhh" });
  assert.deepEqual(planSearch("Hong Kong"), { kind: "text", text: "Hong Kong" });
  assert.deepEqual(planSearch("深圳"), { kind: "text", text: "深圳" });
  assert.deepEqual(planSearch("x".repeat(MAX_QUERY_LENGTH + 1)), { kind: "too-long" });
  assert.equal(planSearch("x".repeat(MAX_QUERY_LENGTH)).kind, "text");
});
