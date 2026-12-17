import assert from "node:assert/strict";
import { test } from "node:test";
import { isDetail, parseRoute } from "./route.ts";

test("the original airport addresses read as before", () => {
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
