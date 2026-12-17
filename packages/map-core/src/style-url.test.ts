import assert from "node:assert/strict";
import { test } from "node:test";
import { parseOptionalStyleUrl, parseStyleUrl } from "./style-url.ts";

const NAME = "VITE_EXAMPLE_STYLE_URL";

test("an absolute https or http address is accepted and normalised", () => {
  assert.deepEqual(parseStyleUrl("https://tiles.example.test/styles/liberty", { name: NAME }), { ok: true, url: "https://tiles.example.test/styles/liberty" });
  assert.deepEqual(parseStyleUrl("  http://127.0.0.1:8080/style.json  ", { name: NAME }), { ok: true, url: "http://127.0.0.1:8080/style.json" });
  assert.deepEqual(parseStyleUrl("https://tiles.example.test", { name: NAME }), { ok: true, url: "https://tiles.example.test/" });
});

test("a missing or blank address is an error for the required parser", () => {
  for (const raw of [undefined, null, "", "   "]) {
    const result = parseStyleUrl(raw, { name: NAME });
    assert.equal(result.ok, false);
    if (!result.ok) assert.match(result.error, new RegExp(`^${NAME} is required`));
  }
});

test("addresses that cannot be used are refused and name the variable", () => {
  const cases: Record<string, RegExp> = {
    liberty: /absolute http\(s\) URL/,
    "/styles/liberty": /absolute http\(s\) URL/,
    "//tiles.example.test/s": /absolute http\(s\) URL/,
    "https://": /absolute http\(s\) URL/,
    "ftp://tiles.example.test/s": /http or https/,
    "file:///tmp/style.json": /http or https/,
    "javascript:alert(1)": /http or https/,
    "https://user@tiles.example.test/s": /credentials/,
    "https://user:pass@tiles.example.test/s": /credentials/,
    "https://:pass@tiles.example.test/s": /credentials/,
    "https://tiles.example.test/s?key=abc": /query string or fragment/,
    "https://tiles.example.test/s?": /query string or fragment/,
    "https://tiles.example.test/s#frag": /query string or fragment/,
  };
  for (const [raw, expected] of Object.entries(cases)) {
    const result = parseStyleUrl(raw, { name: NAME });
    assert.equal(result.ok, false, raw);
    if (!result.ok) {
      assert.match(result.error, expected, raw);
      assert.ok(result.error.startsWith(NAME), raw);
    }
  }
});

test("the default variable name is used when none is given", () => {
  const result = parseStyleUrl("nope");
  assert.equal(result.ok, false);
  if (!result.ok) assert.ok(result.error.startsWith("VITE_MAP_STYLE_URL"));
});

test("the optional parser treats unset and blank as off and still refuses a bad value", () => {
  for (const raw of [undefined, null, "", "  \t "]) assert.deepEqual(parseOptionalStyleUrl(raw, { name: NAME }), { ok: true, url: null });
  assert.deepEqual(parseOptionalStyleUrl("https://tiles.example.test/styles/liberty", { name: NAME }), { ok: true, url: "https://tiles.example.test/styles/liberty" });
  for (const bad of ["nope", "ftp://tiles.example.test/s", "https://tiles.example.test/s?key=1", "https://u:p@tiles.example.test/s"]) {
    const result = parseOptionalStyleUrl(bad, { name: NAME });
    assert.equal(result.ok, false, bad);
  }
});
