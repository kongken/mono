import { decodeCity, type PackRow } from "./city.ts";
import type { City, GameState, Scores, Shop, ShopType } from "./types.ts";

/**
 * A tiny made-up city for tests of the rules, small enough to compute by hand: cell 0 in the middle, cells 1..6
 * around it (each next to cell 0 and to its two ring neighbours), and cell 7 far away with no neighbours.
 * Engine code never looks at the H3 index, so the names here are plain labels.
 */
export function miniCity(scores: Partial<Record<number, Partial<Scores>>> = {}, base: Scores = { population: 60, traffic: 60, commercial: 60, office: 60, tourism: 60 }): City {
  const ring = (i: number) => [0, ((i - 1 + 5) % 6) + 1, (i % 6) + 1];
  const neighbors: number[][] = [[1, 2, 3, 4, 5, 6], ...[1, 2, 3, 4, 5, 6].map(ring), []];
  const rows: PackRow[] = neighbors.map((n, i) => {
    const s = { ...base, ...scores[i] };
    return [`cell-${i}`, 0, 31.2 + i * 0.001, 121.47, 500, s.population, s.traffic, s.commercial, s.office, s.tourism, 0, 0, 0, 0, 0, 0, 0, 0, 0, 0, n.slice().sort((a, b) => a - b)];
  });
  return decodeCity({ id: "mini", name: "mini", resolution: 9, districts: ["测试区"], rows });
}

let counter = 0;
export function shop(over: Partial<Shop> & { cell: number; type: ShopType }): Shop {
  return { id: over.id ?? `t${++counter}`, owner: "player", level: 1, price: "standard", openedDay: 1, invested: 0, lossStreak: 0, ...over };
}

/** A game state around a hand-made list of shops (no AI, no events). */
export function stateWith(city: City, shops: Shop[], cash = 100_000): GameState {
  return {
    version: 1,
    cityId: city.id,
    seed: 1,
    rng: 1,
    day: 1,
    challengeDays: 30,
    sandbox: false,
    companies: [
      { id: "player", name: "你的公司", style: null, cash },
      { id: "rival", name: "对手", style: null, cash },
    ],
    shops,
    nextShopId: 100,
    event: null,
    nextEventDay: 99,
    lastEvent: null,
    reports: [],
    lastShops: [],
    log: [],
  };
}
