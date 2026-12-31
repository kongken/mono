import assert from "node:assert/strict";
import { test } from "node:test";
import { anonymousRequest } from "./request.ts";

test("a map request keeps its address and carries no credentials", () => {
  assert.deepEqual(anonymousRequest("https://tiles.example.test/planet/v1/11/1688/898.pbf"), {
    url: "https://tiles.example.test/planet/v1/11/1688/898.pbf",
    credentials: "omit",
  });
});
