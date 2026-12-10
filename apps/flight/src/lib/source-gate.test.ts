import assert from "node:assert/strict";
import { test } from "node:test";
import { resolveFlightSource } from "./source-gate.ts";

test("a build never falls back to synthetic data by itself", () => {
  for (const raw of [undefined, "", "   "]) {
    const decision = resolveFlightSource("build", raw);
    assert.equal(decision.ok, false);
    if (!decision.ok) {
      assert.match(decision.error, /VITE_FLIGHT_SOURCE/);
      assert.match(decision.error, /kongken\/mono#140/);
    }
  }
});

test("a build accepts the synthetic source only when it is asked for by name", () => {
  assert.deepEqual(resolveFlightSource("build", "test-fixture"), { ok: true, source: "test-fixture" });
  assert.equal(resolveFlightSource("build", "bff").ok, false); // the real source does not exist yet
  assert.equal(resolveFlightSource("build", "TEST-FIXTURE").ok, false);
});

test("the dev server may default to the synthetic source, but not to an unknown one", () => {
  assert.deepEqual(resolveFlightSource("serve", undefined), { ok: true, source: "test-fixture" });
  assert.equal(resolveFlightSource("serve", "bff").ok, false);
});
