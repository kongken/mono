import assert from "node:assert/strict";
import { test } from "node:test";
import { DEFAULT_STYLE_URL, STYLE_VARIABLE, parseStyleSetting } from "./config.ts";

test("an unset or blank style address means the public default", () => {
  assert.deepEqual(parseStyleSetting(undefined), { ok: true, url: DEFAULT_STYLE_URL });
  assert.deepEqual(parseStyleSetting(""), { ok: true, url: DEFAULT_STYLE_URL });
  assert.deepEqual(parseStyleSetting("   "), { ok: true, url: DEFAULT_STYLE_URL });
});

test("a usable address is kept as written", () => {
  assert.deepEqual(parseStyleSetting("https://tiles.example.test/styles/liberty"), { ok: true, url: "https://tiles.example.test/styles/liberty" });
  assert.deepEqual(parseStyleSetting("  http://tiles.example.test/styles/liberty "), { ok: true, url: "http://tiles.example.test/styles/liberty" });
});

test("an address that cannot be used is an error naming the variable, never the default", () => {
  for (const bad of ["liberty", "ftp://tiles.example.test/s", "https://tiles.example.test/s?key=abc", "https://tiles.example.test/s#x", "https://user:pass@tiles.example.test/s", "https://tiles.example.test/s?"]) {
    const result = parseStyleSetting(bad);
    assert.ok(!result.ok, bad);
    assert.ok(!result.ok && result.error.includes(STYLE_VARIABLE), bad);
  }
  assert.equal(STYLE_VARIABLE, "VITE_CITY_OPERATOR_STYLE_URL");
});
