import assert from "node:assert/strict";
import test from "node:test";
import { locationErrorMessage } from "./geolocation.ts";

test("each geolocation failure has its own plain message", () => {
  const messages = [1, 2, 3, 99, "unsupported" as const].map((code) => locationErrorMessage(code, true));
  assert.equal(new Set(messages).size, messages.length);
  assert.match(locationErrorMessage(1, true), /拒绝/);
  assert.match(locationErrorMessage(3, true), /超时/);
});

test("an insecure page is told why, whatever the browser code", () => {
  assert.match(locationErrorMessage(1, false), /HTTPS/);
  assert.match(locationErrorMessage(2, false), /HTTPS/);
});
