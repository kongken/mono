import assert from "node:assert/strict";
import { test } from "node:test";
import { refusedLines, savedText, selectableLines } from "./batch.ts";

const line = (code: string, status = 1) => ({ code, name: `${code} 号`, status });

test("a batch takes the lines that can be marked and have no record", () => {
  const lines = [line("a"), line("b"), line("c", 2), line("d")];
  assert.deepEqual(selectableLines(lines, new Map([["b", 2019]]), (status) => status === 1).map((l) => l.code), ["a", "d"]);
  // No year is a record too.
  assert.deepEqual(selectableLines([line("a")], new Map([["a", 0]]), () => true), []);
});

test("refused lines are named by their place in the request", () => {
  const sent = ["c", "a", "b"];
  const lines = [line("a"), line("b")];
  const at = (field: string) => ({ field, reason: "line not found" });
  assert.deepEqual(refusedLines([at("line_codes[1]"), at("line_codes[0]")], sent, lines), ["a 号", "c"]);
  // A problem with something else names no line.
  assert.deepEqual(refusedLines([at("ridden_year"), at("line_codes"), at("line_codes[9]")], sent, lines), []);
});

test("the result tells added lines from the ones that were recorded already", () => {
  assert.equal(savedText(3, 3), "已标记 3 条线路。");
  assert.equal(savedText(2, 3), "已标记 2 条线路；另有 1 条已有记录，保持不变。");
  assert.equal(savedText(0, 2), "这 2 条线路都已有记录，没有重复添加。");
});
