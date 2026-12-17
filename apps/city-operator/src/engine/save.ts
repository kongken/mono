import { PLAYER_ID, type City, type GameState, type Result } from "./types.ts";

/** Reading a saved game back: the file is the player's, so nothing in it is trusted. */

export const SAVE_VERSION = 1;

export function serializeGame(state: GameState): string {
  return JSON.stringify({ version: SAVE_VERSION, state });
}

const isObject = (v: unknown): v is Record<string, unknown> => typeof v === "object" && v !== null && !Array.isArray(v);
const isInt = (v: unknown): v is number => typeof v === "number" && Number.isInteger(v);
const isNum = (v: unknown): v is number => typeof v === "number" && Number.isFinite(v);

export function parseGame(text: string, city: City): Result<GameState> {
  let json: unknown;
  try {
    json = JSON.parse(text);
  } catch {
    return { ok: false, error: "存档不是有效的 JSON。" };
  }
  if (!isObject(json) || json.version !== SAVE_VERSION || !isObject(json.state)) return { ok: false, error: "存档版本不受支持。" };
  const s = json.state;
  if (s.version !== 1 || s.cityId !== city.id) return { ok: false, error: "存档属于另一座城市或版本。" };
  if (!isInt(s.day) || s.day < 1 || !isInt(s.challengeDays) || !isInt(s.rng) || !isInt(s.nextEventDay) || !isInt(s.nextShopId) || typeof s.sandbox !== "boolean") return { ok: false, error: "存档字段不完整。" };
  if (!Array.isArray(s.companies) || !Array.isArray(s.shops) || !Array.isArray(s.reports) || !Array.isArray(s.lastShops) || !Array.isArray(s.log)) return { ok: false, error: "存档字段不完整。" };
  const companies = s.companies as unknown[];
  if (!companies.every((c) => isObject(c) && typeof c.id === "string" && typeof c.name === "string" && isNum(c.cash)) || !companies.some((c) => isObject(c) && c.id === PLAYER_ID)) {
    return { ok: false, error: "存档里的公司数据不完整。" };
  }
  const ids = new Set<string>();
  for (const shop of s.shops as unknown[]) {
    if (!isObject(shop) || typeof shop.id !== "string" || ids.has(shop.id)) return { ok: false, error: "存档里的门店数据不完整。" };
    ids.add(shop.id);
    const okType = shop.type === "coffee" || shop.type === "convenience" || shop.type === "restaurant" || shop.type === "hotel";
    const okPrice = shop.price === "budget" || shop.price === "standard" || shop.price === "premium";
    const okOwner = companies.some((c) => isObject(c) && c.id === shop.owner);
    if (!okType || !okPrice || !okOwner || !isInt(shop.cell) || shop.cell < 0 || shop.cell >= city.cells.length || (shop.level !== 1 && shop.level !== 2 && shop.level !== 3) || !isNum(shop.invested) || !isInt(shop.openedDay) || !isInt(shop.lossStreak)) {
      return { ok: false, error: "存档里的门店数据不完整。" };
    }
  }
  if (s.event !== null && !(isObject(s.event) && typeof s.event.id === "string" && isInt(s.event.startDay) && isInt(s.event.endDay))) return { ok: false, error: "存档里的城市事件不完整。" };
  return { ok: true, value: { ...(s as unknown as GameState), lastEvent: typeof s.lastEvent === "string" ? s.lastEvent : null } };
}
