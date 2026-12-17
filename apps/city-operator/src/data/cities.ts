import { decodeCity, type CityPack } from "../engine/city.ts";
import type { City, EventAreas } from "../engine/types.ts";
import { HANGZHOU_INFO, HANGZHOU_PACK } from "./hangzhou-hubin-wulin.generated.ts";
import { SHANGHAI_INFO, SHANGHAI_PACK } from "./shanghai-core.generated.ts";

/** What a generated pack says about itself (`<NAME>_INFO` in the generated modules). */
export interface PackInfo {
  bounds: { south: number; north: number; west: number; east: number };
  cells: number;
  osm: { licence: string; dataAsOf: string | null };
  kontur: { name: string; licence: string } | null;
}

/**
 * A playable city: its generated pack, what the pack says about itself, and the game-play choices that are not map
 * data (where the place-bound events happen). `id` is the stable identity everything else is keyed by: the saved
 * game, the address (`?city=`), the remembered choice.
 */
export interface CityEntry {
  id: string;
  /** The name on the buttons. */
  short: string;
  /** One line for the chooser: where it is and what it is like. */
  blurb: string;
  pack: CityPack;
  info: PackInfo;
  areas: EventAreas;
  /** The calibrated demand multiplier (`City.demand`); 1 for the reference city. */
  demand: number;
}

export const CITIES: readonly CityEntry[] = [
  {
    id: "shanghai-core",
    short: "上海",
    blurb: "内环中心城区，外滩、陆家嘴、人民广场与静安寺一带；商圈密、地租高。",
    pack: SHANGHAI_PACK,
    info: SHANGHAI_INFO,
    demand: 1,
    areas: {
      expo: { districts: ["外滩", "陆家嘴", "北外滩"], label: "外滩 / 陆家嘴" },
      summit: { districts: ["陆家嘴", "外滩", "人民广场"], label: "陆家嘴 / 外滩 / 人民广场" },
      tourist: { districts: ["外滩", "豫园"], label: "外滩 / 豫园" },
    },
  },
  {
    id: "hangzhou-hubin-wulin",
    short: "杭州",
    blurb: "西湖东岸的湖滨到武林广场，一座城市走廊：湖滨旅游、武林办公与商业，西湖水面不可开发。",
    pack: HANGZHOU_PACK,
    info: HANGZHOU_INFO,
    demand: 1.09,
    areas: {
      expo: { districts: ["武林广场", "西湖文化广场"], label: "武林广场 / 西湖文化广场" },
      summit: { districts: ["武林广场", "西湖文化广场", "湖滨"], label: "武林广场 / 西湖文化广场 / 湖滨" },
      tourist: { districts: ["湖滨", "河坊街"], label: "湖滨 / 河坊街" },
    },
  },
];

/** The city that opens when nothing else is asked for: the one saves existed for before the chooser. */
export const DEFAULT_CITY_ID = "shanghai-core";

export function cityEntry(id: string | null | undefined): CityEntry | null {
  return CITIES.find((c) => c.id === id) ?? null;
}

const decoded = new Map<string, City>();
/** The decoded city of an entry; decoded once, then shared. */
export function loadCity(entry: CityEntry): City {
  let city = decoded.get(entry.id);
  if (!city) {
    city = decodeCity(entry.pack, { areas: entry.areas, demand: entry.demand });
    decoded.set(entry.id, city);
  }
  return city;
}
