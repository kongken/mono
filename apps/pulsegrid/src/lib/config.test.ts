import assert from "node:assert/strict";
import { test } from "node:test";
import { DEFAULT_STYLE_URL, parseMapId, parseRunOptions, resolveStyleUrl, STYLE_URL_NAME } from "./config.ts";

test("an unset or blank style address means the public default", () => {
  for (const raw of [undefined, "", "   "]) assert.deepEqual(resolveStyleUrl(raw), { ok: true, url: DEFAULT_STYLE_URL });
});

test("a usable style address is taken as written, with surrounding space removed", () => {
  const result = resolveStyleUrl("  https://tiles.example.test/styles/liberty ");
  assert.deepEqual(result, { ok: true, url: "https://tiles.example.test/styles/liberty" });
});

test("an unusable style address is an error that names the variable, never the default", () => {
  for (const bad of ["liberty", "ftp://tiles.example.test/s", "https://tiles.example.test/s?key=abc", "https://tiles.example.test/s#x", "https://user:pass@tiles.example.test/s", "https://tiles.example.test/s?"]) {
    const result = resolveStyleUrl(bad);
    assert.equal(result.ok, false, bad);
    if (!result.ok) assert.ok(result.error.includes(STYLE_URL_NAME), result.error);
  }
});

test("play-test options: speed 1 to 8 and a numeric seed, anything else is ignored", () => {
  assert.deepEqual(parseRunOptions(""), { speed: 1, seed: null });
  assert.deepEqual(parseRunOptions("?speed=4&seed=12"), { speed: 4, seed: 12 });
  assert.deepEqual(parseRunOptions("?speed=8"), { speed: 8, seed: null });
  for (const bad of ["?speed=0", "?speed=9", "?speed=abc", "?speed=-2", "?speed=NaN", "?speed="]) assert.equal(parseRunOptions(bad).speed, 1, bad);
  for (const bad of ["?seed=abc", "?seed=-1", "?seed=1e3", "?seed=1234567890123", "?seed="]) assert.equal(parseRunOptions(bad).seed, null, bad);
});

test("the map in the page address is a plain id or nothing", () => {
  assert.equal(parseMapId(""), null);
  assert.equal(parseMapId("?map=guangzhou-liwan"), "guangzhou-liwan");
  assert.equal(parseMapId("?seed=3&map=shanghai-bund&speed=2"), "shanghai-bund");
  for (const bad of ["?map=", "?map=../x", "?map=A", "?map=a b", "?map=1abc", `?map=${"a".repeat(60)}`]) assert.equal(parseMapId(bad), null, bad);
});
