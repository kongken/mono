import assert from "node:assert/strict";
import test from "node:test";
import { DEFAULT_VIEW, formatLatLng, formatMapHash, parseMapHash, sameView, viewFromHash, wrapLongitude } from "./mapHash.ts";

test("parses the example link", () => {
  assert.deepEqual(parseMapHash("#map=3.53/26.35/119.96"), { zoom: 3.53, lat: 26.35, lng: 119.96 });
});

test("accepts a hash without the leading # and next to other parameters", () => {
  assert.deepEqual(parseMapHash("map=10/-33.87/151.21"), { zoom: 10, lat: -33.87, lng: 151.21 });
  assert.deepEqual(parseMapHash("#foo=1&map=5/0/0&bar=2"), { zoom: 5, lat: 0, lng: 0 });
});

test("accepts the edges of every range", () => {
  assert.ok(parseMapHash("#map=0/-85.0511/-180"));
  assert.ok(parseMapHash("#map=22/85.0511/180"));
});

test("missing or malformed hashes are not a view", () => {
  for (const hash of ["", "#", "#map", "#map=", "#map=1/2", "#map=1/2/3/4", "#map=a/b/c", "#map=1//3", "#map=/2/3", "#map=1/2/", "#other=1/2/3"]) {
    assert.equal(parseMapHash(hash), null, JSON.stringify(hash));
  }
});

test("numbers that are not plain decimals are rejected, not coerced", () => {
  for (const hash of ["#map=1e1/2/3", "#map=0x10/2/3", "#map=1/+2/3", "#map=1/2/ 3", "#map=Infinity/2/3", "#map=NaN/2/3", "#map=1/2/3.", "#map=1/.5/3", "#map=1,5/2/3"]) {
    assert.equal(parseMapHash(hash), null, hash);
  }
});

test("out-of-range values are rejected", () => {
  for (const hash of ["#map=-0.1/0/0", "#map=22.1/0/0", "#map=3/85.06/0", "#map=3/-90/0", "#map=3/0/180.01", "#map=3/0/-181", "#map=3/999/999"]) {
    assert.equal(parseMapHash(hash), null, hash);
  }
});

test("an invalid or missing hash falls back to the default view", () => {
  assert.deepEqual(viewFromHash(""), DEFAULT_VIEW);
  assert.deepEqual(viewFromHash("#map=nope"), DEFAULT_VIEW);
  assert.deepEqual(viewFromHash("#map=3/95/0"), DEFAULT_VIEW);
  assert.deepEqual(viewFromHash("#map=3.53/26.35/119.96"), { zoom: 3.53, lat: 26.35, lng: 119.96 });
});

test("formats with precision that follows the zoom", () => {
  assert.equal(formatMapHash({ zoom: 3.53, lat: 26.35, lng: 119.96 }), "#map=3.53/26.35/119.96");
  assert.equal(formatMapHash({ zoom: 3.5, lat: 30, lng: 105 }), "#map=3.50/30.00/105.00");
  assert.equal(formatMapHash({ zoom: 14, lat: 26.0745, lng: 119.2965 }), "#map=14.00/26.07450/119.29650");
  assert.equal(formatMapHash({ zoom: 22, lat: 1, lng: 2 }), "#map=22.00/1.0000000/2.0000000");
});

test("formatting wraps longitude, clamps latitude and zoom, and never prints -0", () => {
  assert.equal(formatMapHash({ zoom: 3, lat: 0, lng: 190 }), "#map=3.00/0.00/-170.00");
  assert.equal(formatMapHash({ zoom: 3, lat: 0, lng: -190 }), "#map=3.00/0.00/170.00");
  assert.equal(formatMapHash({ zoom: 3, lat: 89, lng: 0 }), "#map=3.00/85.05/0.00");
  assert.equal(formatMapHash({ zoom: 99, lat: 0, lng: 0 }).startsWith("#map=22.00/"), true);
  assert.equal(formatMapHash({ zoom: -4, lat: 0, lng: 0 }).startsWith("#map=0.00/"), true);
  assert.equal(formatMapHash({ zoom: 3, lat: -0.001, lng: -0.0001 }), "#map=3.00/0.00/0.00");
  assert.equal(wrapLongitude(540), -180);
  assert.equal(wrapLongitude(-180), -180);
});

test("a formatted hash parses back to the same place", () => {
  const views = [DEFAULT_VIEW, { zoom: 0, lat: 0, lng: 0 }, { zoom: 8.123, lat: -41.2865, lng: 174.7762 }, { zoom: 17.4, lat: 26.074508, lng: 119.296494 }, { zoom: 22, lat: -85, lng: -179.99 }];
  for (const view of views) {
    const parsed = parseMapHash(formatMapHash(view));
    assert.ok(parsed, JSON.stringify(view));
    assert.ok(sameView(parsed, view), JSON.stringify(view));
    assert.equal(formatMapHash(parsed), formatMapHash(view));
  }
});

test("coordinates for a picked point use fixed decimals and a wrapped longitude", () => {
  assert.equal(formatLatLng(26.345678, 119.96), "26.34568, 119.96000");
  assert.equal(formatLatLng(-0.000001, 540), "0.00000, -180.00000");
});
