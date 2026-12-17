import { parseGame, serializeGame } from "../engine/save.ts";
import type { City, GameState } from "../engine/types.ts";

/** The browser's localStorage, behind the few calls the game needs. It may be missing, full or switched off. */

/**
 * One save per city, under a key made from the city's stable id, so a game in one city never reads or overwrites
 * another's. Shanghai was the only city before the chooser and its save lives under the original key, unchanged:
 * every save made by an earlier version is still where it was and still reads.
 */
export const SAVE_KEY = "city-operator:save:v1";
export const SHANGHAI_ID = "shanghai-core";
export const saveKey = (cityId: string): string => (cityId === SHANGHAI_ID ? SAVE_KEY : `${SAVE_KEY}:${cityId}`);
/** The city that was open last, so the next visit comes back to it. */
export const LAST_CITY_KEY = "city-operator:city";

export interface StorageLike {
  getItem(key: string): string | null;
  setItem(key: string, value: string): void;
  removeItem(key: string): void;
}

export type LoadResult = { state: GameState | null; problem: string | null };

/** The local storage of the page, or null when the browser refuses to give it out (private mode, blocked cookies). */
export function browserStorage(): StorageLike | null {
  try {
    return window.localStorage;
  } catch {
    return null;
  }
}

/** The saved game, if there is one that can be read. An unreadable save is reported, never loaded and never silently replaced. */
export function loadGame(storage: StorageLike | null, city: City): LoadResult {
  if (!storage) return { state: null, problem: "浏览器不允许本地存储，进度不会被保存。" };
  let text: string | null;
  try {
    text = storage.getItem(saveKey(city.id));
  } catch {
    return { state: null, problem: "读取本地存档失败，进度不会被保存。" };
  }
  if (text === null) return { state: null, problem: null };
  const parsed = parseGame(text, city);
  if (!parsed.ok) return { state: null, problem: `本地存档无法读取（${parsed.error}），已开始新局；原存档保留，点“重置存档”可清除。` };
  return { state: parsed.value, problem: null };
}

/** Save the game. Returns a message when it could not be saved (storage full or off), else null. */
export function saveGame(storage: StorageLike | null, state: GameState): string | null {
  if (!storage) return "浏览器不允许本地存储，进度不会被保存。";
  try {
    storage.setItem(saveKey(state.cityId), serializeGame(state));
    return null;
  } catch {
    return "本地存储已满或不可用，进度没有保存。";
  }
}

/** Remove one city's save (Shanghai's when no city is named); the other cities' saves stay. */
export function clearGame(storage: StorageLike | null, cityId: string = SHANGHAI_ID): string | null {
  if (!storage) return null;
  try {
    storage.removeItem(saveKey(cityId));
    return null;
  } catch {
    return "清除本地存档失败。";
  }
}

/** The city remembered from the last visit, if the storage will say. */
export function lastCity(storage: StorageLike | null): string | null {
  try {
    return storage?.getItem(LAST_CITY_KEY) ?? null;
  } catch {
    return null;
  }
}

export function rememberCity(storage: StorageLike | null, cityId: string): void {
  try {
    storage?.setItem(LAST_CITY_KEY, cityId);
  } catch {
    // Storage that is full or off only means the next visit opens the default city.
  }
}
