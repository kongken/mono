import { CITIES, DEFAULT_CITY_ID, cityEntry, loadCity, type CityEntry } from "../data/cities.ts";
import { assetsOf } from "../engine/actions.ts";
import { PLAYER_ID } from "../engine/types.ts";
import { yen } from "./format.ts";
import { lastCity, loadGame, type StorageLike } from "./storage.ts";

/** The query parameter that names the city: `?city=hangzhou-hubin-wulin`. */
export const CITY_PARAM = "city";

/** An address that names a city this build does not have is not guessed at: the remembered or default city opens instead. */
export function chooseCity(search: string, storage: StorageLike | null): CityEntry {
  const asked = new URLSearchParams(search).get(CITY_PARAM);
  return cityEntry(asked) ?? cityEntry(lastCity(storage)) ?? cityEntry(DEFAULT_CITY_ID) ?? CITIES[0];
}

/** The address of a city: its own `?city=`, no cell chosen. */
export function cityAddress(pathname: string, cityId: string): string {
  return `${pathname}?${CITY_PARAM}=${encodeURIComponent(cityId)}`;
}

/** One line on how far the saved game of a city has got, or null when it has none (or none that can be read). */
export function savedProgress(storage: StorageLike | null, entry: CityEntry): string | null {
  const state = loadGame(storage, loadCity(entry)).state;
  if (!state) return null;
  const assets = yen(assetsOf(state, PLAYER_ID));
  return state.day > state.challengeDays ? `沙盒 · 第 ${state.day} 天 · 资产 ${assets}` : `第 ${state.day} / ${state.challengeDays} 天 · 资产 ${assets}`;
}
