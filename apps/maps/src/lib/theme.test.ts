import assert from "node:assert/strict";
import test from "node:test";
import { DEFAULT_THEME, parseTheme, readTheme, saveTheme, THEME_KEY } from "./theme.ts";

test("a visitor with nothing saved gets the standard map", () => {
  assert.equal(DEFAULT_THEME, "standard");
  assert.equal(parseTheme(null), "standard");
  assert.equal(readTheme({ getItem: () => null }), "standard");
});

test("a saved standard or game choice is kept", () => {
  assert.equal(parseTheme("standard"), "standard");
  assert.equal(parseTheme("game"), "game");
  assert.equal(readTheme({ getItem: (key) => (key === THEME_KEY ? "game" : null) }), "game");
});

test("an invalid saved value falls back to the standard map", () => {
  for (const bad of ["", "Game", "dark", " game", "undefined", "null"]) assert.equal(parseTheme(bad), "standard", bad);
});

test("storage that cannot be read or written falls back and never throws", () => {
  const broken = {
    getItem: () => {
      throw new Error("denied");
    },
    setItem: () => {
      throw new Error("denied");
    },
  };
  assert.equal(readTheme(broken), "standard");
  assert.doesNotThrow(() => saveTheme("game", broken));
});

test("a saved choice round-trips", () => {
  const data = new Map<string, string>();
  const storage = { getItem: (key: string) => data.get(key) ?? null, setItem: (key: string, value: string) => void data.set(key, value) };
  saveTheme("game", storage);
  assert.equal(readTheme(storage), "game");
  saveTheme("standard", storage);
  assert.equal(readTheme(storage), "standard");
});
