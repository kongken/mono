import assert from "node:assert/strict";
import { test } from "node:test";
import { isUsableZone, localTimeIn } from "./local-time.ts";

const noon = new Date("2026-12-10T08:00:00Z");

test("a reviewed zone gives its wall clock and offset", () => {
  assert.deepEqual(localTimeIn("Asia/Hong_Kong", noon), { date: "2026-12-10", time: "16:00", offset: "UTC+8" });
  assert.deepEqual(localTimeIn("Asia/Kolkata", noon), { date: "2026-12-10", time: "13:30", offset: "UTC+5:30" });
  assert.deepEqual(localTimeIn("America/Argentina/Buenos_Aires", noon), { date: "2026-12-10", time: "05:00", offset: "UTC-3" });
  assert.deepEqual(localTimeIn("UTC", noon), { date: "2026-12-10", time: "08:00", offset: "UTC" });
});

test("the date follows the zone across midnight", () => {
  assert.deepEqual(localTimeIn("Asia/Singapore", new Date("2026-12-10T17:30:00Z")), { date: "2026-12-11", time: "01:30", offset: "UTC+8" });
});

test("an unknown or unloadable zone gives no time instead of a guess", () => {
  assert.equal(localTimeIn("unknown", noon), null);
  assert.equal(localTimeIn("", noon), null);
  assert.equal(localTimeIn("Mars/Olympus", noon), null);
  assert.equal(isUsableZone("unknown"), false);
  assert.equal(isUsableZone("Asia/Hong_Kong"), true);
});
