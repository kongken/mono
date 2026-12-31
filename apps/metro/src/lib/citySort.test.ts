import assert from "node:assert/strict";
import { test } from "node:test";
import { citySorts, sortCities, type SortableCity } from "./citySort.ts";

const city = (slug: string, name: string, totalLengthKm: number, lineCount = 1): SortableCity => ({ slug, name, totalLengthKm, lineCount });

test("the default order is total length descending", () => {
  const got = sortCities([city("chengdu", "成都", 558.1), city("shanghai", "上海", 831.2), city("beijing", "北京", 699.3)]);
  assert.deepEqual(got.map((c) => c.slug), ["shanghai", "beijing", "chengdu"]);
});

test("equal lengths fall back to more lines, then name, then slug", () => {
  // 36.9 + 64.0 and 100.9 are the same length at the stored precision; binary noise must not decide.
  const noisy = city("noisy", "噪声", 36.9 + 64.0);
  const exact = city("exact", "精确", 100.9);
  assert.deepEqual(sortCities([noisy, exact]).map((c) => c.slug), ["exact", "noisy"]);
  assert.deepEqual(sortCities([city("a", "甲", 10, 2), city("b", "乙", 10, 5)]).map((c) => c.slug), ["b", "a"]);
  // Same length and same count: the name decides, and the slug only when the names are equal too.
  assert.deepEqual(sortCities([city("x", "上海", 10), city("y", "北京", 10)]).map((c) => c.slug), ["y", "x"]);
  assert.deepEqual(sortCities([city("b", "同名", 10), city("a", "同名", 10)]).map((c) => c.slug), ["a", "b"]);
});

test("every order is total: any input permutation gives the same result", () => {
  const all = [city("s1", "上海", 0), city("s2", "上海", 0, 3), city("s3", "北京", 0, 3), city("s4", "北京", 0), city("s5", "上海", 12.5, 2), city("s6", "成都", 12.5, 2)];
  const want = sortCities(all).map((c) => c.slug);
  // Same length and count: 北京 sorts before 上海 in Chinese collation.
  assert.deepEqual(want, ["s6", "s5", "s3", "s2", "s4", "s1"]);
  assert.deepEqual(sortCities([...all].reverse()).map((c) => c.slug), want);
  // A city without operating lines still sorts last by length.
  assert.deepEqual(sortCities([city("empty", "空", 0, 0), city("one", "一", 0.01, 1)]).map((c) => c.slug), ["one", "empty"]);
});

test("the other orders, and the input is left alone", () => {
  const input = [city("shanghai", "上海", 831.2, 20), city("beijing", "北京", 699.3, 27), city("chengdu", "成都", 558.1, 13)];
  assert.deepEqual(sortCities(input, "lines").map((c) => c.slug), ["beijing", "shanghai", "chengdu"]);
  assert.deepEqual(sortCities(input, "name").map((c) => c.slug), ["beijing", "chengdu", "shanghai"]);
  assert.deepEqual(input.map((c) => c.slug), ["shanghai", "beijing", "chengdu"]);
  assert.deepEqual(sortCities([]), []);
  assert.equal(citySorts[0].value, "km", "the first option is the default");
});
