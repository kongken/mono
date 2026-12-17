import assert from "node:assert/strict";
import { test } from "node:test";
import { LoadTracker, PROBLEMS } from "./loadState.ts";

const tileError = { tile: {}, sourceId: "openmaptiles", error: { status: 503 } };

test("a style that fails before it is ready is fatal and can be retried", () => {
  const load = new LoadTracker();
  load.reset(0);
  const problem = load.error({ error: { status: 503 } });
  assert.equal(problem?.kind, "style");
  assert.ok(problem?.fatal && problem.retry);
});

test("one failed tile is no alarm; every tile failing is, and the board stays playable", () => {
  const load = new LoadTracker();
  load.reset(0);
  load.styleLoaded();
  assert.equal(load.error(tileError), null);
  assert.equal(load.error(tileError), null);
  const problem = load.error(tileError);
  assert.equal(problem?.kind, "tiles");
  assert.equal(problem?.fatal, false);
  assert.equal(problem?.retry, true);
});

test("a map that drew a tile is not unavailable however many others fail", () => {
  const load = new LoadTracker();
  load.reset(0);
  load.styleLoaded();
  load.tileLoaded();
  for (let i = 0; i < 6; i++) assert.equal(load.error(tileError), null);
  assert.equal(load.drawn, true);
  assert.deepEqual(load.idle(), { ready: true, problem: null });
});

test("idle with a style but no tile at all, after failures, says the tiles are unavailable but is ready", () => {
  const load = new LoadTracker();
  load.reset(0);
  assert.deepEqual(load.idle(), { ready: false, problem: null });
  load.styleLoaded();
  assert.equal(load.error(tileError), null);
  const idle = load.idle();
  assert.equal(idle.ready, true);
  assert.equal(idle.problem?.kind, "tiles");
});

test("a font that fails after the style loaded is a resource warning; other diagnostics are ignored", () => {
  const load = new LoadTracker();
  load.reset(0);
  load.styleLoaded();
  assert.equal(load.error({ error: { status: 404 } })?.kind, "resource");
  assert.equal(load.error({ error: { message: 'Source layer "place" does not exist on source "openmaptiles"' } }), null);
  assert.equal(load.error({ sourceId: "openmaptiles", error: { status: 500 } }), null, "a source's own failure is shown through its tiles");
});

test("a slow load is reported only after the timeout and only while nothing is drawn", () => {
  const load = new LoadTracker();
  load.reset(1000);
  assert.equal(load.slow(2000), null);
  assert.equal(load.slow(1000 + 15000)?.kind, "slow");
  load.styleLoaded();
  load.tileLoaded();
  assert.equal(load.slow(1000 + 60000), null);
});

test("the fixed problems carry the words the player reads", () => {
  assert.match(PROBLEMS.config("not a url").text, /地图样式地址配置无效：not a url/);
  assert.match(PROBLEMS.webgl().text, /WebGL 2/);
  assert.equal(PROBLEMS.webgl().retry, false);
  assert.equal(PROBLEMS.config("x").fatal, true);
});
