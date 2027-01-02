import assert from "node:assert/strict";
import { test } from "node:test";
import { BAR, barField, crest, PITCH, ROW, TONES } from "./bar-field.ts";

/** Every cell of a path as the top-left corner it starts from. */
const cells = (path: string) => [...path.matchAll(/M(-?[\d.]+) (-?[\d.]+)h/g)].map((m) => ({ x: Number(m[1]), y: Number(m[2]) }));
const all = (width: number, height: number, room: number) => barField(width, height, room).rest.flatMap(cells);

test("the same size always gives the same field", () => {
  assert.deepEqual(barField(1064, 380, 144), barField(1064, 380, 144));
});

test("every bar stays inside the band, at phone and desktop width", () => {
  for (const [width, height, room] of [[366, 340, 144], [1064, 380, 144], [296, 400, 80]] as const) {
    const field = all(width, height, room);
    assert.ok(field.length > 0);
    for (const { x, y } of field) {
      assert.ok(x >= 0 && x + BAR <= width, `x ${x} at ${width}`);
      assert.ok(y + ROW <= height, `y ${y} at ${height}`);
    }
  }
});

test("the bars never reach the words: under them in the middle, beside them only where the band is wide", () => {
  const highest = (width: number, height: number, room: number, from: number, to: number) =>
    Math.max(...all(width, height, room).filter((c) => c.x >= width * from && c.x <= width * to).map((c) => height - c.y));
  for (const room of [80, 144]) {
    assert.ok(highest(1064, 380, room, 0.2, 0.8) < room);
    assert.ok(highest(366, 340, room, 0, 1) < room);
  }
  assert.ok(highest(1064, 380, 144, 0, 0.1) > 190);
  assert.equal(crest(0, 1064, 380, 144), crest(1, 1064, 380, 144));
});

test("the light reaches every resting bar exactly once, left to right", () => {
  const { rest, beams } = barField(1064, 380, 144);
  assert.equal(rest.length, TONES);
  const key = (c: { x: number; y: number }) => `${c.x},${c.y}`;
  const lit = beams.flatMap((beam) => cells(beam.path).map(key));
  assert.deepEqual([...lit].sort(), rest.flatMap(cells).map(key).sort());
  const centre = (path: string) => cells(path).reduce((sum, c) => sum + c.x, 0) / cells(path).length;
  const order = beams.map((beam) => beam.at);
  assert.deepEqual(order, [...order].sort((a, b) => a - b));
  assert.ok(centre(beams[0].path) < 10 * PITCH);
  assert.ok(centre(beams[beams.length - 1].path) > 1064 - 10 * PITCH);
});

test("a band with no size, or no room under the words, draws nothing", () => {
  assert.deepEqual(barField(0, 0, 0).beams, []);
  assert.deepEqual(all(0, 300, 100), []);
  assert.deepEqual(all(1064, 300, 0), []);
});
