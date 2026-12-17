import assert from "node:assert/strict";
import { test } from "node:test";
import { parseApiBase, resolveFlightSource } from "./source-gate.ts";

const API = "https://api.example.com/api";

test("a build needs a valid BFF address and never falls back to synthetic data by itself", () => {
  for (const apiBase of [undefined, "", "   "]) {
    const decision = resolveFlightSource("build", { apiBase });
    assert.equal(decision.ok, false);
    if (!decision.ok) {
      assert.match(decision.error, /VITE_API_BASE_URL is required/);
      assert.match(decision.error, /never falls back to synthetic data/);
    }
  }
});

test("a build refuses an address that is not absolute https", () => {
  for (const apiBase of ["/api", "api.example.com/api", "http://api.example.com/api", "ftp://api.example.com", "https://user:pw@api.example.com/api", "https://api.example.com/api?x=1", "https://api.example.com/api#x"]) {
    assert.equal(resolveFlightSource("build", { apiBase }).ok, false, apiBase);
  }
});

test("a build with an address uses the BFF, trimming the trailing slash", () => {
  assert.deepEqual(resolveFlightSource("build", { apiBase: API }), { ok: true, source: "bff", apiBase: API });
  assert.deepEqual(resolveFlightSource("build", { apiBase: ` ${API}/ ` }), { ok: true, source: "bff", apiBase: API });
  assert.deepEqual(resolveFlightSource("build", { source: "bff", apiBase: "http://127.0.0.1:18081/api" }), { ok: true, source: "bff", apiBase: "http://127.0.0.1:18081/api" });
});

test("the synthetic source has to be asked for by name, and then needs no address", () => {
  assert.deepEqual(resolveFlightSource("build", { source: "test-fixture" }), { ok: true, source: "test-fixture" });
  assert.equal(resolveFlightSource("build", { source: "TEST-FIXTURE" }).ok, false);
  assert.equal(resolveFlightSource("build", { source: "mock", apiBase: API }).ok, false);
});

test("the dev server defaults to its own /api proxy to a local BFF, not to synthetic data", () => {
  assert.deepEqual(resolveFlightSource("serve", {}), { ok: true, source: "bff", apiBase: "/api" });
  assert.deepEqual(resolveFlightSource("serve", { apiBase: API }), { ok: true, source: "bff", apiBase: API });
  assert.equal(resolveFlightSource("serve", { apiBase: "not a url" }).ok, false);
  assert.deepEqual(resolveFlightSource("serve", { source: "test-fixture" }), { ok: true, source: "test-fixture" });
});

test("parseApiBase accepts plain http only for a loopback host", () => {
  assert.equal(parseApiBase("http://localhost:18081/api").ok, true);
  assert.equal(parseApiBase("http://[::1]:18081/api").ok, true);
  assert.equal(parseApiBase("http://192.0.2.1/api").ok, false);
});
