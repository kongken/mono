import {
  APPEAL_EXPONENT,
  HQ_FREE_SHOPS,
  HQ_RATE_CAP,
  HQ_RATE_PER_SHOP,
  LABOR_PER_LEVEL,
  LEVELS,
  NEIGHBOR_WEIGHT,
  OUTSIDE_PULL,
  PREMIUM_FRIENDLY_SCORE,
  RENT_PUSH_PER_SHOP,
  SELF_WEIGHT,
  TIERS,
  TYPES,
  typicalDayMultiplier,
} from "./params.ts";
import type { City, PriceTier, Shop, ShopResult, ShopType } from "./types.ts";

/**
 * The daily economy: who the customers of a day go to, and what each shop earns and pays for it.
 *
 * Demand is born in cells. A cell's demand for a type is `potential * city demand * appeal^1.5 * day multiplier * event multiplier`,
 * where the appeal is the cell's weighted score for the type. It goes to the shops of that type in the cell's trade
 * area (the cell itself with weight 1 and the up to six cells at grid distance 1 with weight 0.45): shop j gets
 * `weight * attraction_j / (sum of those + OUTSIDE_PULL)` of it, the rest leaves for shops outside the model. A shop
 * then serves at most its own capacity, and the shops of one cell together at most the cell capacity.
 */

export interface DayConditions {
  /** Demand multiplier of the type on this day (weekday or weekend). */
  dayMultiplier: (type: ShopType) => number;
  /** Event multiplier for the type in the cell; 1 when nothing applies. */
  eventMultiplier: (type: ShopType, cell: number) => number;
}

export const TYPICAL_DAY: DayConditions = {
  dayMultiplier: typicalDayMultiplier,
  eventMultiplier: () => 1,
};

/** How many shops each owner runs. */
export function ownerCounts(shops: readonly Shop[]): Map<string, number> {
  const counts = new Map<string, number>();
  for (const s of shops) counts.set(s.owner, (counts.get(s.owner) ?? 0) + 1);
  return counts;
}

/** How many shops each cell holds, over all owners and types. */
export function cellShopCounts(city: City, shops: readonly Shop[]): Int32Array {
  const counts = new Int32Array(city.cells.length);
  for (const s of shops) counts[s.cell]++;
  return counts;
}

/** The head-office fee rate every shop of an owner with `shopCount` shops pays on its revenue. */
export function hqRate(shopCount: number): number {
  return Math.min(HQ_RATE_CAP, Math.max(0, shopCount - HQ_FREE_SHOPS) * HQ_RATE_PER_SHOP);
}

/** Daily rent of a shop: the cell's base rent times the type's factor, pushed up by every other shop trading in the cell. */
export function dailyRent(baseRent: number, type: ShopType, shopsInCell: number): number {
  return Math.round(baseRent * TYPES[type].rentFactor * (1 + RENT_PUSH_PER_SHOP * Math.max(0, shopsInCell - 1)));
}

export function dailyMaintenance(type: ShopType, level: number): number {
  return Math.round(TYPES[type].maintenance * LEVELS[level - 1].maintenance);
}

export function shopCapacity(type: ShopType, level: number): number {
  return Math.round(TYPES[type].capacity * LEVELS[level - 1].capacity);
}

/** The attraction multiplier of a price tier in a cell: a premium price costs half as much in a commercial/office area. */
export function tierAttraction(tier: PriceTier, scores: { commercial: number; office: number }): number {
  const base = TIERS[tier].attraction;
  if (tier === "premium" && (scores.commercial + scores.office) / 2 >= PREMIUM_FRIENDLY_SCORE) return 1 - (1 - base) / 2;
  return base;
}

export function shopAttraction(city: City, shop: Pick<Shop, "cell" | "level" | "price">): number {
  return LEVELS[shop.level - 1].attraction * tierAttraction(shop.price, city.cells[shop.cell].scores);
}

/** Customers a cell sends to a type on a day, before they choose a shop. */
export function cellDemand(city: City, type: ShopType, cell: number, dayMultiplier: number, eventMultiplier: number): number {
  return TYPES[type].potential * city.demand * Math.pow(city.appeal[type][cell], APPEAL_EXPONENT) * dayMultiplier * eventMultiplier;
}

/**
 * Trade one day for the shops of one type. `all` is every shop in the city (for the rent push and the head-office
 * fee); `ofType` the shops of `type` among them. Results come back in the order of `ofType`.
 */
export function settleType(city: City, type: ShopType, ofType: readonly Shop[], cond: DayConditions, all: { cells: Int32Array; owners: Map<string, number> }): ShopResult[] {
  const params = TYPES[type];
  const byCell = new Map<number, Shop[]>();
  for (const s of ofType) {
    const list = byCell.get(s.cell);
    if (list) list.push(s);
    else byCell.set(s.cell, [s]);
  }
  const attraction = new Map<string, number>(ofType.map((s) => [s.id, shopAttraction(city, s)]));
  const raw = new Map<string, number>();
  const range = new Set<number>();
  for (const cell of byCell.keys()) {
    range.add(cell);
    for (const n of city.cells[cell].neighbors) range.add(n);
  }
  const dayMult = cond.dayMultiplier(type);
  for (const origin of [...range].sort((a, b) => a - b)) {
    const demand = cellDemand(city, type, origin, dayMult, cond.eventMultiplier(type, origin));
    if (demand <= 0) continue;
    const pulls: [Shop, number][] = [];
    for (const s of byCell.get(origin) ?? []) pulls.push([s, SELF_WEIGHT * attraction.get(s.id)!]);
    for (const n of city.cells[origin].neighbors) for (const s of byCell.get(n) ?? []) pulls.push([s, NEIGHBOR_WEIGHT * attraction.get(s.id)!]);
    if (pulls.length === 0) continue;
    const total = pulls.reduce((sum, [, w]) => sum + w, 0);
    const captured = demand * (total / (total + OUTSIDE_PULL));
    for (const [s, w] of pulls) raw.set(s.id, (raw.get(s.id) ?? 0) + (captured * w) / total);
  }

  // Capacity: a shop serves at most its own capacity; the shops of one cell together at most the cell's.
  const served = new Map<string, number>();
  for (const s of ofType) served.set(s.id, Math.min(raw.get(s.id) ?? 0, shopCapacity(type, s.level)));
  for (const [, list] of byCell) {
    const sum = list.reduce((a, s) => a + served.get(s.id)!, 0);
    if (sum > params.cellCapacity) for (const s of list) served.set(s.id, (served.get(s.id)! * params.cellCapacity) / sum);
  }

  return ofType.map((s) => {
    const customers = Math.round(served.get(s.id)!);
    const revenue = Math.round(customers * params.ticket * TIERS[s.price].ticket);
    const cogs = Math.round(revenue * params.cogsRate);
    const labor = Math.round(params.laborFixed * (1 + LABOR_PER_LEVEL * (s.level - 1)) + params.laborPerCustomer * customers);
    const rent = dailyRent(city.cells[s.cell].rent, type, all.cells[s.cell]);
    const maintenance = dailyMaintenance(type, s.level);
    const hq = Math.round(revenue * hqRate(all.owners.get(s.owner) ?? 1));
    return {
      shopId: s.id,
      demand: Math.round(raw.get(s.id) ?? 0),
      served: customers,
      capacity: shopCapacity(type, s.level),
      revenue,
      cogs,
      labor,
      rent,
      maintenance,
      hq,
      net: revenue - cogs - labor - rent - maintenance - hq,
    };
  });
}

/** Trade one day for every shop; results are in the order of `shops`. */
export function settleDay(city: City, shops: readonly Shop[], cond: DayConditions): ShopResult[] {
  const all = { cells: cellShopCounts(city, shops), owners: ownerCounts(shops) };
  const byId = new Map<string, ShopResult>();
  for (const type of Object.keys(TYPES) as ShopType[]) {
    const ofType = shops.filter((s) => s.type === type);
    if (ofType.length === 0) continue;
    for (const r of settleType(city, type, ofType, cond, all)) byId.set(r.shopId, r);
  }
  return shops.map((s) => byId.get(s.id)!);
}

/**
 * What a shop would earn on a typical day (five weekdays and two weekend days blended, no event) if it opened
 * now next to the shops that are there. The shop may be one that already exists (then it is replaced by the
 * candidate) or a new one (the candidate id must not clash).
 */
export function projectShop(city: City, shops: readonly Shop[], candidate: Shop, cond: DayConditions = TYPICAL_DAY): ShopResult {
  const others = shops.filter((s) => s.id !== candidate.id);
  const all = { cells: cellShopCounts(city, [...others, candidate]), owners: ownerCounts([...others, candidate]) };
  const ofType = [...others.filter((s) => s.type === candidate.type), candidate];
  const results = settleType(city, candidate.type, ofType, cond, all);
  return results[results.length - 1];
}

/** Days until the money put in comes back at the projected daily net, or null when it never does. */
export function paybackDays(invested: number, dailyNet: number): number | null {
  return dailyNet > 0 ? Math.ceil(invested / dailyNet) : null;
}
