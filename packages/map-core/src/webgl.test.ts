import assert from "node:assert/strict";
import { test } from "node:test";
import { webgl2Available } from "./webgl.ts";

test("a canvas that hands out a webgl2 context is available", () => {
  const asked: string[] = [];
  assert.equal(
    webgl2Available(() => ({
      getContext(id) {
        asked.push(id);
        return {};
      },
    })),
    true,
  );
  assert.deepEqual(asked, ["webgl2"]);
});

test("a canvas without a webgl2 context, or one that throws, is not available", () => {
  assert.equal(webgl2Available(() => ({ getContext: () => null })), false);
  assert.equal(
    webgl2Available(() => ({
      getContext() {
        throw new Error("blocked");
      },
    })),
    false,
  );
  assert.equal(
    webgl2Available(() => {
      throw new Error("no canvas");
    }),
    false,
  );
});

test("without a DOM and without a stub the answer is no, not a crash", () => {
  assert.equal(webgl2Available(), false);
});
