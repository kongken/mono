import assert from "node:assert/strict";
import { test } from "node:test";
import { LineStatus } from "@kongken/api-client/bff/metro/v1/catalog_pb";
import { riddenByCity } from "./progress.ts";

const city = (citySlug: string, ...statuses: LineStatus[]) => ({ citySlug, lines: statuses.map((status) => ({ status })) });

test("a city's progress counts its operating lines only", () => {
  const counts = riddenByCity([
    city("shanghai", LineStatus.OPERATING, LineStatus.OPERATING, LineStatus.RETIRED),
    city("beijing", LineStatus.OPERATING, LineStatus.SUSPENDED),
    city("closed", LineStatus.RETIRED),
  ]);
  assert.deepEqual([...counts], [["shanghai", 2], ["beijing", 1]]);
  assert.equal(riddenByCity([]).size, 0);
});
