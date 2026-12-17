import { parseGame, serializeGame } from "../engine/save.ts";
import type { City, GameState } from "../engine/types.ts";

/** The browser's localStorage, behind the few calls the game needs. It may be missing, full or switched off. */

export const SAVE_KEY = "city-operator:save:v1";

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
    text = storage.getItem(SAVE_KEY);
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
    storage.setItem(SAVE_KEY, serializeGame(state));
    return null;
  } catch {
    return "本地存储已满或不可用，进度没有保存。";
  }
}

export function clearGame(storage: StorageLike | null): string | null {
  if (!storage) return null;
  try {
    storage.removeItem(SAVE_KEY);
    return null;
  } catch {
    return "清除本地存档失败。";
  }
}
