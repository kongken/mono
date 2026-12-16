import { cellShopCounts } from "./economy.ts";
import { BOOK_RATE, LEVELS, MAX_LEVEL, MAX_SHOPS_PER_CELL, SALVAGE_RATE, TYPES } from "./params.ts";
import type { City, GameState, PriceTier, Result, Shop, ShopType } from "./types.ts";

/**
 * The few things a company can do with a shop. They change the state they are given (a "draft"), so the AI can
 * chain them inside one turn; the public functions in `game.ts` clone first and hand the player a fresh state.
 */

const LOG_LIMIT = 80;

export function pushLog(draft: GameState, text: string) {
  draft.log.push(`第 ${draft.day} 天 · ${text}`);
  if (draft.log.length > LOG_LIMIT) draft.log.splice(0, draft.log.length - LOG_LIMIT);
}

export function companyIndex(state: GameState, id: string): number {
  return state.companies.findIndex((c) => c.id === id);
}

/** Money plus the book value of the shops: what the ranking and the final grade count. */
export function assetsOf(state: GameState, owner: string): number {
  const company = state.companies.find((c) => c.id === owner);
  if (!company) return 0;
  return Math.round(company.cash + BOOK_RATE * state.shops.filter((s) => s.owner === owner).reduce((sum, s) => sum + s.invested, 0));
}

export function upgradeCost(type: ShopType, toLevel: number): number {
  return Math.round(TYPES[type].buildCost * LEVELS[toLevel - 1].upgradeCostRate);
}

export function salvageValue(shop: Pick<Shop, "invested">): number {
  return Math.round(shop.invested * SALVAGE_RATE);
}

export function shopsInCell(state: GameState, cell: number): Shop[] {
  return state.shops.filter((s) => s.cell === cell);
}

/** Why a company cannot open a shop of the type in the cell, or null when it can. */
export function openBlocker(state: GameState, city: City, owner: string, type: ShopType, cell: number): string | null {
  if (!Number.isInteger(cell) || cell < 0 || cell >= city.cells.length) return "这个格子不在可开发范围内。";
  const company = state.companies.find((c) => c.id === owner);
  if (!company) return "找不到这家公司。";
  if (cellShopCounts(city, state.shops)[cell] >= MAX_SHOPS_PER_CELL) return `这个格子已有 ${MAX_SHOPS_PER_CELL} 家门店，不能再开了。`;
  if (state.shops.some((s) => s.cell === cell && s.owner === owner && s.type === type)) return `你已经在这个格子开了${TYPES[type].label}。`;
  if (company.cash < TYPES[type].buildCost) return `现金不足：开${TYPES[type].label}需要 ¥${TYPES[type].buildCost.toLocaleString("en-US")}。`;
  return null;
}

export function openOn(draft: GameState, city: City, owner: string, type: ShopType, cell: number, price: PriceTier = "standard"): Result<Shop> {
  const blocker = openBlocker(draft, city, owner, type, cell);
  if (blocker) return { ok: false, error: blocker };
  const company = draft.companies[companyIndex(draft, owner)];
  const cost = TYPES[type].buildCost;
  company.cash -= cost;
  const shop: Shop = { id: `s${draft.nextShopId++}`, owner, type, cell, level: 1, price, openedDay: draft.day, invested: cost, lossStreak: 0 };
  draft.shops.push(shop);
  return { ok: true, value: shop };
}

function ownShop(draft: GameState, owner: string, shopId: string): Result<Shop> {
  const shop = draft.shops.find((s) => s.id === shopId);
  if (!shop || shop.owner !== owner) return { ok: false, error: "找不到这家门店。" };
  return { ok: true, value: shop };
}

export function upgradeOn(draft: GameState, owner: string, shopId: string): Result<Shop> {
  const found = ownShop(draft, owner, shopId);
  if (!found.ok) return found;
  const shop = found.value;
  if (shop.level >= MAX_LEVEL) return { ok: false, error: "已经是最高等级。" };
  const cost = upgradeCost(shop.type, shop.level + 1);
  const company = draft.companies[companyIndex(draft, owner)];
  if (company.cash < cost) return { ok: false, error: `现金不足：升级需要 ¥${cost.toLocaleString("en-US")}。` };
  company.cash -= cost;
  shop.invested += cost;
  shop.level = (shop.level + 1) as Shop["level"];
  return { ok: true, value: shop };
}

export function priceOn(draft: GameState, owner: string, shopId: string, tier: PriceTier): Result<Shop> {
  const found = ownShop(draft, owner, shopId);
  if (!found.ok) return found;
  found.value.price = tier;
  return found;
}

/** Close a shop and pay back the salvage; returns the money paid. */
export function closeOn(draft: GameState, owner: string, shopId: string): Result<number> {
  const found = ownShop(draft, owner, shopId);
  if (!found.ok) return found;
  const refund = salvageValue(found.value);
  draft.companies[companyIndex(draft, owner)].cash += refund;
  draft.shops = draft.shops.filter((s) => s.id !== shopId);
  draft.lastShops = draft.lastShops.filter((r) => r.shopId !== shopId);
  return { ok: true, value: refund };
}
