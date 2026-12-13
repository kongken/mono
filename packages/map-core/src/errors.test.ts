import assert from "node:assert/strict";
import { test } from "node:test";
import { classifyMapError, isSlowLoad, LOAD_TIMEOUT_MS, TILE_FAILURE_LIMIT, tilesUnavailable } from "./errors.ts";

test("a tile error is a tile error before and after the style loads", () => {
  assert.equal(classifyMapError({ tile: {}, error: { status: 503 } }, { styleReady: false }), "tile");
  assert.equal(classifyMapError({ tile: {}, error: { status: 503 } }, { styleReady: true }), "tile");
});

test("an error before the style is ready is a style error, whatever it says", () => {
  assert.equal(classifyMapError({ error: { status: 503 } }, { styleReady: false }), "style");
  assert.equal(classifyMapError({ error: {} }, { styleReady: false }), "style");
  assert.equal(classifyMapError(null, { styleReady: false }), "style");
});

test("after the style is ready a failed request is a resource problem and a diagnostic is ignored", () => {
  assert.equal(classifyMapError({ error: { status: 404 } }, { styleReady: true }), "resource");
  assert.equal(classifyMapError({ error: { status: 0 } }, { styleReady: true }), "resource");
  assert.equal(classifyMapError({ error: { status: "503" } }, { styleReady: true }), "ignore");
  assert.equal(classifyMapError({ error: new TypeError("Failed to fetch") }, { styleReady: true }), "resource");
  assert.equal(classifyMapError({ error: {} }, { styleReady: true }), "ignore");
  assert.equal(classifyMapError(undefined, { styleReady: true }), "ignore");
});

test("a source's own failure after the style loaded is a source error, not a resource problem", () => {
  assert.equal(classifyMapError({ sourceId: "openmaptiles", error: { status: 503 } }, { styleReady: true }), "source");
  assert.equal(classifyMapError({ sourceId: "openmaptiles", error: new TypeError("Failed to fetch") }, { styleReady: true }), "source");
  assert.equal(classifyMapError({ sourceId: "openmaptiles", error: { message: "NetworkError when attempting to fetch resource." } }, { styleReady: true }), "source");
  // A diagnostic about a missing layer names the source too, but nothing failed.
  assert.equal(classifyMapError({ sourceId: "openmaptiles", error: { message: 'Source layer "poi" does not exist on source "openmaptiles"' } }, { styleReady: true }), "ignore");
  assert.equal(classifyMapError({ sourceId: "", error: { status: 500 } }, { styleReady: true }), "resource");
});

test("tiles are unavailable only when none ever loaded", () => {
  assert.equal(tilesUnavailable({ ok: 0, failed: 0 }), false);
  assert.equal(tilesUnavailable({ ok: 0, failed: TILE_FAILURE_LIMIT - 1 }), false);
  assert.equal(tilesUnavailable({ ok: 0, failed: TILE_FAILURE_LIMIT }), true);
  assert.equal(tilesUnavailable({ ok: 1, failed: 50 }), false);
  assert.equal(tilesUnavailable({ ok: 0, failed: 1 }, { limit: 1 }), true);
});

test("once the map is idle a single failure with no success is enough", () => {
  assert.equal(tilesUnavailable({ ok: 0, failed: 1 }, { settled: true }), true);
  assert.equal(tilesUnavailable({ ok: 0, failed: 0 }, { settled: true }), false);
  assert.equal(tilesUnavailable({ ok: 2, failed: 1 }, { settled: true }), false);
});

test("loading is slow only past the timeout and only without a style and a first tile", () => {
  assert.equal(isSlowLoad({ styleReady: false, tilesOk: 0, elapsedMs: LOAD_TIMEOUT_MS - 1 }), false);
  assert.equal(isSlowLoad({ styleReady: false, tilesOk: 0, elapsedMs: LOAD_TIMEOUT_MS }), true);
  assert.equal(isSlowLoad({ styleReady: true, tilesOk: 0, elapsedMs: LOAD_TIMEOUT_MS }), true);
  assert.equal(isSlowLoad({ styleReady: false, tilesOk: 3, elapsedMs: LOAD_TIMEOUT_MS }), true);
  assert.equal(isSlowLoad({ styleReady: true, tilesOk: 1, elapsedMs: LOAD_TIMEOUT_MS * 10 }), false);
  assert.equal(isSlowLoad({ styleReady: false, tilesOk: 0, elapsedMs: 50 }, 50), true);
});
