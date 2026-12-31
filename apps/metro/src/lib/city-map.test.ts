import assert from "node:assert/strict";
import { test } from "node:test";
import { cityPosition, mapAriaLabel, mapLocale } from "./city-map.ts";

test("a city has a map position only when both coordinates are set and in range", () => {
  assert.deepEqual(cityPosition({ latitudeDeg: 31.2304, longitudeDeg: 121.4737 }), { latitude: 31.2304, longitude: 121.4737 });
  // Zero is a coordinate, not "unset".
  assert.deepEqual(cityPosition({ latitudeDeg: 0, longitudeDeg: 0 }), { latitude: 0, longitude: 0 });
  assert.equal(cityPosition({}), null);
  assert.equal(cityPosition({ latitudeDeg: 31.2 }), null);
  assert.equal(cityPosition({ longitudeDeg: 121.4 }), null);
  assert.equal(cityPosition({ latitudeDeg: 91, longitudeDeg: 0 }), null);
  assert.equal(cityPosition({ latitudeDeg: 0, longitudeDeg: -181 }), null);
  assert.equal(cityPosition({ latitudeDeg: Number.NaN, longitudeDeg: 0 }), null);
});

test("the map's own text names the city and is in Chinese", () => {
  assert.equal(mapLocale(mapAriaLabel("上海"))["Map.Title"], "上海地理底图");
  assert.match(mapLocale(mapAriaLabel("上海"))["CooperativeGesturesHandler.MobileHelpText"]!, /两根手指/);
});
