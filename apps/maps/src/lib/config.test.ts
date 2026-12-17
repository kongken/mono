import assert from "node:assert/strict";
import test from "node:test";
import { DEFAULT_STYLE_URL, parseStyleUrl } from "./config.ts";

test("unset or blank configuration means the default style", () => {
  assert.deepEqual(parseStyleUrl(undefined), { ok: true, url: DEFAULT_STYLE_URL });
  assert.deepEqual(parseStyleUrl("   "), { ok: true, url: DEFAULT_STYLE_URL });
});

test("an absolute http(s) style address is used as given", () => {
  assert.deepEqual(parseStyleUrl("https://tiles.example.test/styles/liberty"), { ok: true, url: "https://tiles.example.test/styles/liberty" });
  assert.deepEqual(parseStyleUrl(" http://127.0.0.1:8080/style.json "), { ok: true, url: "http://127.0.0.1:8080/style.json" });
});

test("the default style names no versioned tile path", () => {
  assert.doesNotMatch(DEFAULT_STYLE_URL, /\d{8}/);
});

test("a configured value that cannot be used is an error, not the default", () => {
  for (const raw of ["liberty", "/styles/liberty", "ftp://tiles.example.test/s", "javascript:alert(1)", "https://u:p@tiles.example.test/s", "https://tiles.example.test/s?key=abc", "https://tiles.example.test/s#x"]) {
    assert.equal(parseStyleUrl(raw).ok, false, raw);
  }
});
