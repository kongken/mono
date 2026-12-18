import assert from "node:assert/strict";
import { test } from "node:test";
import { SHANGHAI_PACK } from "../data/shanghai-core.generated.ts";
import { decodeCity } from "../engine/city.ts";
import { advanceDay, createGame } from "../engine/game.ts";
import { CITIES, loadCity } from "../data/cities.ts";
import { serializeGame } from "../engine/save.ts";
import { chooseCity, cityAddress, savedProgress } from "./cityChoice.ts";
import { LAST_CITY_KEY, SAVE_KEY, clearGame, lastCity, loadGame, rememberCity, saveGame, saveKey, type StorageLike } from "./storage.ts";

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

/* ---------- one save per city ---------- */

const shanghai = CITIES[0];
const hangzhou = CITIES[1];
const hz = loadCity(hangzhou);

test("each city has its own key, and Shanghai's is the one that was always used", () => {
  assert.equal(saveKey("shanghai-core"), "city-operator:save:v1");
  assert.equal(saveKey("shanghai-core"), SAVE_KEY);
  assert.equal(saveKey("hangzhou-hubin-wulin"), "city-operator:save:v1:hangzhou-hubin-wulin");
  assert.notEqual(saveKey("hangzhou-hubin-wulin"), SAVE_KEY);
});

test("a Shanghai save made before the chooser existed still reads, and Hangzhou does not start from it", () => {
  const storage = memory();
  // Written exactly as an earlier version wrote it: the original key, version 1, the Shanghai state.
  const old = advanceDay(createGame(city), city);
  storage.data.set("city-operator:save:v1", JSON.stringify({ version: 1, state: old }));
  const loaded = loadGame(storage, city);
  assert.equal(loaded.problem, null);
  assert.equal(JSON.stringify(loaded.state), JSON.stringify(old));
  assert.deepEqual(loadGame(storage, hz), { state: null, problem: null }, "Hangzhou has no save of its own yet");
});

test("saving in one city never touches the other city's save", () => {
  const storage = memory();
  const sh = advanceDay(createGame(city), city);
  const hang = advanceDay(advanceDay(createGame(hz), hz), hz);
  assert.equal(saveGame(storage, sh), null);
  const shanghaiText = storage.data.get(SAVE_KEY);
  assert.equal(saveGame(storage, hang), null);
  assert.equal(storage.data.get(SAVE_KEY), shanghaiText, "the Shanghai save is byte for byte what it was");
  assert.equal(storage.data.size, 2);
  assert.equal(JSON.stringify(loadGame(storage, city).state), JSON.stringify(sh));
  assert.equal(JSON.stringify(loadGame(storage, hz).state), JSON.stringify(hang));
  assert.equal(loadGame(storage, hz).state?.day, 3);
  assert.equal(loadGame(storage, city).state?.day, 2);
});

test("resetting one city's save leaves the other's", () => {
  const storage = memory();
  saveGame(storage, createGame(city));
  saveGame(storage, createGame(hz));
  assert.equal(clearGame(storage, "hangzhou-hubin-wulin"), null);
  assert.equal(storage.data.has(saveKey("hangzhou-hubin-wulin")), false);
  assert.equal(storage.data.has(SAVE_KEY), true);
  assert.equal(clearGame(storage), null, "no city named: Shanghai's, as before");
  assert.equal(storage.data.has(SAVE_KEY), false);
});

test("a save of one city found under the other's key is refused with a reason, not loaded", () => {
  const storage = memory();
  storage.data.set(saveKey("hangzhou-hubin-wulin"), serializeGame(createGame(city)));
  const loaded = loadGame(storage, hz);
  assert.equal(loaded.state, null);
  assert.match(loaded.problem ?? "", /另一座城市/);
});

test("the city comes from the address, else from the last visit, else it is Shanghai; an unknown city is not guessed", () => {
  const storage = memory();
  assert.equal(chooseCity("", storage).id, "shanghai-core");
  assert.equal(chooseCity("?city=hangzhou-hubin-wulin", storage).id, "hangzhou-hubin-wulin");
  assert.equal(chooseCity("?city=hangzhou-hubin-wulin&x=1", storage).id, "hangzhou-hubin-wulin");
  rememberCity(storage, "hangzhou-hubin-wulin");
  assert.equal(storage.data.get(LAST_CITY_KEY), "hangzhou-hubin-wulin");
  assert.equal(lastCity(storage), "hangzhou-hubin-wulin");
  assert.equal(chooseCity("", storage).id, "hangzhou-hubin-wulin");
  assert.equal(chooseCity("?city=shanghai-core", storage).id, "shanghai-core", "the address beats the memory");
  assert.equal(chooseCity("?city=atlantis", storage).id, "hangzhou-hubin-wulin", "an unknown city falls back to the remembered one");
  storage.data.set(LAST_CITY_KEY, "atlantis");
  assert.equal(chooseCity("?city=atlantis", storage).id, "shanghai-core");
  assert.equal(chooseCity("", null).id, "shanghai-core", "no storage: the default");
  assert.equal(lastCity({ getItem: () => { throw new Error("denied"); }, setItem: () => {}, removeItem: () => {} }), null);
  assert.doesNotThrow(() => rememberCity({ getItem: () => null, setItem: () => { throw new Error("full"); }, removeItem: () => {} }, "shanghai-core"));
  assert.equal(cityAddress("/", "hangzhou-hubin-wulin"), "/?city=hangzhou-hubin-wulin");
});

test("the chooser says how far each city's game has got", () => {
  const storage = memory();
  assert.equal(savedProgress(storage, shanghai), null);
  saveGame(storage, advanceDay(createGame(hz), hz));
  assert.equal(savedProgress(storage, shanghai), null);
  assert.match(savedProgress(storage, hangzhou) ?? "", /^第 2 \/ 30 天 · 资产 ¥/);
});
