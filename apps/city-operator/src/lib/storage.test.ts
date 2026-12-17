import assert from "node:assert/strict";
import { test } from "node:test";
import { SHANGHAI_PACK } from "../data/shanghai-core.generated.ts";
import { decodeCity } from "../engine/city.ts";
import { advanceDay, createGame } from "../engine/game.ts";
import { SAVE_KEY, clearGame, loadGame, saveGame, type StorageLike } from "./storage.ts";

const city = decodeCity(SHANGHAI_PACK);

function memory(): StorageLike & { data: Map<string, string> } {
  const data = new Map<string, string>();
  return { data, getItem: (k) => data.get(k) ?? null, setItem: (k, v) => void data.set(k, v), removeItem: (k) => void data.delete(k) };
}

test("a game saved is the game loaded", () => {
  const storage = memory();
  const game = advanceDay(createGame(city), city);
  assert.equal(saveGame(storage, game), null);
  assert.ok(storage.data.has(SAVE_KEY));
  const loaded = loadGame(storage, city);
  assert.equal(loaded.problem, null);
  assert.equal(JSON.stringify(loaded.state), JSON.stringify(game));
});

test("nothing saved yet is no state and no problem", () => {
  assert.deepEqual(loadGame(memory(), city), { state: null, problem: null });
});

test("a damaged save is reported, not loaded, and is not overwritten by loading", () => {
  const storage = memory();
  storage.data.set(SAVE_KEY, "{not json");
  const loaded = loadGame(storage, city);
  assert.equal(loaded.state, null);
  assert.match(loaded.problem ?? "", /无法读取/);
  assert.equal(storage.data.get(SAVE_KEY), "{not json");
});

test("storage that is missing, full or throwing is said, not thrown", () => {
  const game = createGame(city);
  assert.match(saveGame(null, game) ?? "", /不允许本地存储/);
  assert.match(loadGame(null, city).problem ?? "", /不允许本地存储/);
  const full: StorageLike = {
    getItem: () => null,
    setItem: () => {
      throw new DOMException("full", "QuotaExceededError");
    },
    removeItem: () => {},
  };
  assert.match(saveGame(full, game) ?? "", /已满或不可用/);
  const broken: StorageLike = {
    getItem: () => {
      throw new Error("denied");
    },
    setItem: () => {},
    removeItem: () => {
      throw new Error("denied");
    },
  };
  assert.match(loadGame(broken, city).problem ?? "", /读取本地存档失败/);
  assert.match(clearGame(broken) ?? "", /清除本地存档失败/);
});

test("resetting the save removes it", () => {
  const storage = memory();
  saveGame(storage, createGame(city));
  assert.equal(clearGame(storage), null);
  assert.equal(storage.data.has(SAVE_KEY), false);
  assert.equal(clearGame(null), null);
});
