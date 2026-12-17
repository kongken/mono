import { openBlocker, upgradeCost } from "./actions.ts";
import { projectShop } from "./economy.ts";
import { advanceDay, closeShop, createGame, openShop, playerShops, setShopPrice, summarize, upgradeShop, type Summary } from "./game.ts";
import { nextRandom } from "./rng.ts";
import { CHALLENGE_DAYS, MAX_LEVEL, TYPES } from "./params.ts";
import { PLAYER_ID, SHOP_TYPES, type City, type GameState, type PriceTier, type Shop, type ShopType } from "./types.ts";

/**
 * Scripted players for the balance tests and the `simulate` command: each plays the 30 days through the same
 * commands a person uses. They are not smart, only different enough to show that the economy rewards a good
 * choice of site and does not reward piling shops anywhere.
 */

export type Bot = (state: GameState, city: City) => GameState;

function candidate(state: GameState, type: ShopType, cell: number): Shop {
  return { id: "bot", owner: PLAYER_ID, type, cell, level: 1, price: "standard", openedDay: state.day, invested: TYPES[type].buildCost, lossStreak: 0 };
}

/** The (type, cell) with the best projected payback among the given types, or null when nothing earns money. */
export function bestSite(state: GameState, city: City, types: readonly ShopType[], minNet = 1): { type: ShopType; cell: number; net: number } | null {
  let best: { type: ShopType; cell: number; net: number; score: number } | null = null;
  for (const type of types) {
    for (let cell = 0; cell < city.cells.length; cell++) {
      if (openBlocker(state, city, PLAYER_ID, type, cell)) continue;
      const net = projectShop(city, state.shops, candidate(state, type, cell)).net;
      if (net < minNet) continue;
      const score = net / TYPES[type].buildCost;
      if (!best || score > best.score) best = { type, cell, net, score };
    }
  }
  return best;
}

/** Opens the best-paying shop whenever cash allows, keeps a small reserve, and closes shops that lose for a week. */
export function greedyBot(types: readonly ShopType[] = SHOP_TYPES, reserve = 6000, upgrade = false): Bot {
  return (state, city) => {
    let s = state;
    for (const shop of playerShops(s)) {
      if (shop.lossStreak >= 5) {
        const closed = closeShop(s, shop.id);
        if (closed.ok) s = closed.value;
      }
    }
    if (upgrade) {
      for (const shop of playerShops(s)) {
        const r = s.lastShops.find((x) => x.shopId === shop.id);
        if (r && shop.level < MAX_LEVEL && r.served >= 0.92 * r.capacity && r.net > 0) {
          const up = upgradeShop(s, shop.id);
          if (up.ok && up.value.companies[0].cash >= reserve) s = up.value;
        }
      }
    }
    const cash = s.companies.find((c) => c.id === PLAYER_ID)!.cash;
    const affordable = types.filter((t) => cash - TYPES[t].buildCost >= reserve);
    const site = affordable.length ? bestSite(s, city, affordable) : null;
    if (site) {
      const opened = openShop(s, city, site.type, site.cell);
      if (opened.ok) s = opened.value;
    }
    return s;
  };
}

const TIER_LIST: readonly PriceTier[] = ["budget", "standard", "premium"];

/**
 * A player who thinks about the whole month: for every shop it picks the price tier with the best projected profit,
 * upgrades when the extra profit pays the upgrade back before day 30, and opens the (type, cell, tier) that earns the
 * most over the days left (not the best return per yen, so a hotel in the best cell comes before a handful of cafes).
 */
export function expertBot(reserve = 5000): Bot {
  return (state, city) => {
    let s = state;
    const daysLeft = Math.max(1, CHALLENGE_DAYS - s.day + 1);
    for (const shop of playerShops(s)) {
      if (shop.lossStreak >= 4) {
        const closed = closeShop(s, shop.id);
        if (closed.ok) s = closed.value;
        continue;
      }
      let bestTier = shop.price;
      let bestNet = projectShop(city, s.shops, shop).net;
      for (const tier of TIER_LIST) {
        const net = projectShop(city, s.shops, { ...shop, price: tier }).net;
        if (net > bestNet) [bestTier, bestNet] = [tier, net];
      }
      if (bestTier !== shop.price) {
        const priced = setShopPrice(s, shop.id, bestTier);
        if (priced.ok) s = priced.value;
      }
    }
    for (const shop of playerShops(s)) {
      if (shop.level >= MAX_LEVEL) continue;
      const now = s.shops.find((x) => x.id === shop.id)!;
      const cost = upgradeCost(now.type, now.level + 1);
      const gain = projectShop(city, s.shops, { ...now, level: (now.level + 1) as Shop["level"] }).net - projectShop(city, s.shops, now).net;
      const cash = s.companies.find((c) => c.id === PLAYER_ID)!.cash;
      if (gain * (daysLeft - 1) > 1.3 * cost && cash - cost >= reserve) {
        const up = upgradeShop(s, now.id);
        if (up.ok) s = up.value;
      }
    }
    const cash = s.companies.find((c) => c.id === PLAYER_ID)!.cash;
    let best: { type: ShopType; cell: number; tier: PriceTier; value: number } | null = null;
    for (const type of SHOP_TYPES) {
      const cost = TYPES[type].buildCost;
      if (cash - cost < reserve) continue;
      for (let cell = 0; cell < city.cells.length; cell++) {
        if (openBlocker(s, city, PLAYER_ID, type, cell)) continue;
        for (const tier of TIER_LIST) {
          const net = projectShop(city, s.shops, { ...candidate(s, type, cell), price: tier }).net;
          const value = net * (daysLeft - 1) * 0.9 - cost;
          if (value > 0.3 * cost && (!best || value > best.value)) best = { type, cell, tier, value };
        }
      }
    }
    if (best) {
      const opened = openShop(s, city, best.type, best.cell, best.tier);
      if (opened.ok) s = opened.value;
    }
    return s;
  };
}

/** Opens shops on random cells and never adjusts anything. */
export function randomBot(seed = 7): Bot {
  let rng = seed;
  return (state, city) => {
    let s = state;
    const cash = s.companies.find((c) => c.id === PLAYER_ID)!.cash;
    const r1 = nextRandom(rng);
    const r2 = nextRandom(r1.state);
    rng = r2.state;
    const type = SHOP_TYPES[Math.floor(r1.value * SHOP_TYPES.length)];
    const cell = Math.floor(r2.value * city.cells.length);
    if (cash - TYPES[type].buildCost >= 6000) {
      const opened = openShop(s, city, type, cell);
      if (opened.ok) s = opened.value;
    }
    return s;
  };
}

/** Piles the most expensive shop type into the worst-scoring cells, on premium prices. */
export function reckless(): Bot {
  return (state, city) => {
    const cash = state.companies.find((c) => c.id === PLAYER_ID)!.cash;
    if (cash - TYPES.hotel.buildCost < 4000) return state;
    const order = [...city.cells.keys()].sort((a, b) => city.appeal.hotel[a] - city.appeal.hotel[b]);
    for (const cell of order) {
      const opened = openShop(state, city, "hotel", cell, "premium");
      if (opened.ok) return opened.value;
    }
    return state;
  };
}

/** Does nothing but advance the days. */
export const idle: Bot = (state) => state;

export interface PlayResult {
  state: GameState;
  summary: Summary;
}

/** Play one game: the bot acts before each day, then the day is traded. */
export function play(city: City, bot: Bot, seed?: number, days = 30): PlayResult {
  let state = createGame(city, seed);
  for (let i = 0; i < days; i++) {
    state = bot(state, city);
    state = advanceDay(state, city);
  }
  return { state, summary: summarize(state) };
}

/** Re-export so a caller can tell a bot's tier choice without importing the engine twice. */
export { setShopPrice };
