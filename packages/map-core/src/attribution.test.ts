import assert from "node:assert/strict";
import { test } from "node:test";
import { attributionText, MAP_ATTRIBUTION } from "./attribution.ts";

test("the credit names OpenFreeMap, OpenMapTiles and OpenStreetMap in that order", () => {
  assert.deepEqual(
    MAP_ATTRIBUTION.map((link) => link.text),
    ["OpenFreeMap", "© OpenMapTiles", "Data from OpenStreetMap"],
  );
  assert.equal(attributionText(), "OpenFreeMap · © OpenMapTiles · Data from OpenStreetMap");
});

test("every credit links to an https page and ids are unique", () => {
  for (const link of MAP_ATTRIBUTION) {
    const url = new URL(link.url);
    assert.equal(url.protocol, "https:");
    assert.equal(url.username + url.password + url.search + url.hash, "");
  }
  assert.equal(new Set(MAP_ATTRIBUTION.map((link) => link.id)).size, MAP_ATTRIBUTION.length);
  assert.equal(new URL(MAP_ATTRIBUTION[2]!.url).pathname, "/copyright");
});
