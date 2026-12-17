import { openBlocker } from "../engine/actions.ts";
import { paybackDays, projectShop } from "../engine/economy.ts";
import { SHOP_TYPES, PLAYER_ID, type City, type GameState, type Shop, type ShopResult, type ShopType } from "../engine/types.ts";
import { TYPES } from "../engine/params.ts";

/** What the drawer shows about one cell: its trade area and what each type would earn there. */

export interface TradeArea {
  /** Shops in the cell itself. */
  here: Shop[];
  /** Shops in the cells at grid distance 1. */
  around: Shop[];
}

export function tradeArea(city: City, state: GameState, cell: number): TradeArea {
  const near = new Set(city.cells[cell].neighbors);
  return { here: state.shops.filter((s) => s.cell === cell), around: state.shops.filter((s) => near.has(s.cell)) };
}

export const countMine = (shops: readonly Shop[]) => shops.filter((s) => s.owner === PLAYER_ID).length;
export const countRivals = (shops: readonly Shop[]) => shops.filter((s) => s.owner !== PLAYER_ID).length;

export interface Estimate {
  type: ShopType;
  buildCost: number;
  /** The projected typical day of a new standard-price shop of the player. */
  day: ShopResult;
  payback: number | null;
  /** Why the shop cannot be opened now, or null. */
  blocker: string | null;
}

export function estimateAll(city: City, state: GameState, cell: number): Estimate[] {
  return SHOP_TYPES.map((type) => {
    const candidate: Shop = { id: "estimate", owner: PLAYER_ID, type, cell, level: 1, price: "standard", openedDay: state.day, invested: TYPES[type].buildCost, lossStreak: 0 };
    const day = projectShop(city, state.shops, candidate);
    return { type, buildCost: TYPES[type].buildCost, day, payback: paybackDays(TYPES[type].buildCost, day.net), blocker: openBlocker(state, city, PLAYER_ID, type, cell) };
  });
}

/** The latest settled result of a shop, if it has traded yet. */
export function lastResult(state: GameState, shopId: string): ShopResult | undefined {
  return state.lastShops.find((r) => r.shopId === shopId);
}
