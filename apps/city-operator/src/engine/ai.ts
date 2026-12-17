import { closeOn, openBlocker, openOn, priceOn, pushLog, upgradeCost, upgradeOn } from "./actions.ts";
import { projectShop, tierAttraction } from "./economy.ts";
import { TYPES, MAX_LEVEL } from "./params.ts";
import { nextRandom } from "./rng.ts";
import type { AiStyle, City, GameState, PriceTier, Shop, ShopType } from "./types.ts";

/**
 * The three computer companies. Each follows one habit (where it likes to open, what it opens, how it prices),
 * but all of them use the same economy the player does: they project the profit of a candidate shop with
 * `projectShop`, open when it pays back fast enough, and close shops that keep losing. Their choices depend only
 * on the game state and its random generator, so a game is reproducible.
 */

interface Persona {
  style: AiStyle;
  types: readonly ShopType[];
  /** Cash that is never spent on a new shop. */
  reserve: number;
  /** Looks for a new site every this many days. */
  every: number;
  /** The shop has to pay its money back within this many days (typical day). */
  maxPayback: number;
  /** A multiplier on a candidate's value: the habit of the company (1 = no preference). */
  taste: (city: City, cell: number, type: ShopType) => number;
  tier: (city: City, cell: number, type: ShopType) => PriceTier;
}

const lean = (score: number) => 1 + (0.5 * (score - 50)) / 50;

export const PERSONAS: Record<AiStyle, Persona> = {
  // Core business district, aggressive: wants the busiest commercial and office cells and prices at the top.
  core: {
    style: "core",
    types: ["coffee", "restaurant", "hotel"],
    reserve: 14_000,
    every: 2,
    maxPayback: 24,
    taste: (city, cell) => lean((city.cells[cell].scores.commercial + city.cells[cell].scores.office) / 2),
    tier: (city, cell) => (tierAttraction("premium", city.cells[cell].scores) > 0.85 ? "premium" : "standard"),
  },
  // Metro and neighbourhood, steady: convenience and coffee near stations and homes, priced for volume.
  metro: {
    style: "metro",
    types: ["convenience", "coffee"],
    reserve: 18_000,
    every: 2,
    maxPayback: 34,
    taste: (city, cell) => lean((city.cells[cell].scores.traffic + city.cells[cell].scores.population) / 2),
    tier: (city, cell) => (city.cells[cell].scores.population >= 60 ? "budget" : "standard"),
  },
  // Culture and tourism, upmarket: hotels and restaurants in sightseeing areas at premium prices.
  tourism: {
    style: "tourism",
    types: ["hotel", "restaurant", "coffee"],
    reserve: 12_000,
    every: 3,
    maxPayback: 32,
    taste: (city, cell) => lean(city.cells[cell].scores.tourism),
    tier: () => "premium",
  },
};

export const AI_COMPANIES: readonly { id: string; name: string; style: AiStyle }[] = [
  { id: "ai-core", name: "陆远集团", style: "core" },
  { id: "ai-metro", name: "邻里连锁", style: "metro" },
  { id: "ai-tourism", name: "沪韵文旅", style: "tourism" },
];

export const STYLE_LABEL: Record<AiStyle, string> = { core: "核心商圈激进派", metro: "地铁社区稳健派", tourism: "文旅高端派" };

const CANDIDATES_PER_TYPE = 24;

/** Manage the shops a company already has: stop losses, follow demand with the price, reinvest in busy shops. */
function manageShops(draft: GameState, city: City, owner: string, persona: Persona) {
  const company = draft.companies.find((c) => c.id === owner)!;
  for (const shop of draft.shops.filter((s) => s.owner === owner)) {
    const result = draft.lastShops.find((r) => r.shopId === shop.id);
    if (!result) continue; // opened today: nothing to judge yet
    const label = `${TYPES[shop.type].label}（${city.districts[city.cells[shop.cell].district]}）`;
    if (shop.lossStreak >= 4) {
      closeOn(draft, owner, shop.id);
      pushLog(draft, `${company.name}关闭了连续亏损的${label}`);
      continue;
    }
    const use = result.capacity > 0 ? result.served / result.capacity : 0;
    const friendly = tierAttraction("premium", city.cells[shop.cell].scores) > 0.85;
    if (use < 0.35 && shop.price !== "budget") priceOn(draft, owner, shop.id, shop.price === "premium" ? "standard" : "budget");
    else if (use > 0.97 && shop.price !== "premium" && (friendly || persona.style !== "metro")) priceOn(draft, owner, shop.id, shop.price === "budget" ? "standard" : "premium");
    const cost = shop.level < MAX_LEVEL ? upgradeCost(shop.type, shop.level + 1) : Infinity;
    if (use > 0.92 && result.net > 0 && company.cash - cost >= persona.reserve) {
      const up = upgradeOn(draft, owner, shop.id);
      if (up.ok) pushLog(draft, `${company.name}把${label}升到了 Lv${shop.level}`);
    }
  }
}

interface Pick {
  type: ShopType;
  cell: number;
  value: number;
}

/** The best site for a new shop by projected daily profit per yen built, scaled by the company's taste. */
function bestSite(draft: GameState, city: City, owner: string, persona: Persona, randomState: number): { pick: Pick | null; rng: number } {
  const company = draft.companies.find((c) => c.id === owner)!;
  let best: Pick | null = null;
  let rng = randomState;
  let nextId = draft.nextShopId;
  for (const type of persona.types) {
    const cost = TYPES[type].buildCost;
    if (company.cash - cost < persona.reserve) continue;
    const order = [...city.cells.keys()]
      .sort((a, b) => city.appeal[type][b] * persona.taste(city, b, type) - city.appeal[type][a] * persona.taste(city, a, type) || a - b)
      .slice(0, CANDIDATES_PER_TYPE);
    for (const cell of order) {
      if (openBlocker(draft, city, owner, type, cell)) continue;
      const candidate: Shop = { id: `c${nextId++}`, owner, type, cell, level: 1, price: persona.tier(city, cell, type), openedDay: draft.day, invested: cost, lossStreak: 0 };
      const projected = projectShop(city, draft.shops, candidate);
      if (projected.net <= 0 || cost / projected.net > persona.maxPayback) continue;
      const jitter = nextRandom(rng);
      rng = jitter.state;
      const value = (projected.net / cost) * persona.taste(city, cell, type) * (0.94 + 0.12 * jitter.value);
      if (!best || value > best.value) best = { type, cell, value };
    }
  }
  return { pick: best, rng };
}

/** One company's turn at the start of a day. `force` skips the "every n days" rhythm (the first turn of a game). */
export function aiTurn(draft: GameState, city: City, company: { id: string; style: AiStyle | null }, force = false) {
  if (!company.style) return;
  const persona = PERSONAS[company.style];
  const index = draft.companies.findIndex((c) => c.id === company.id);
  manageShops(draft, city, company.id, persona);
  if (!force && (draft.day + index) % persona.every !== 0) return;
  const { pick, rng } = bestSite(draft, city, company.id, persona, draft.rng);
  draft.rng = rng;
  if (!pick) return;
  const opened = openOn(draft, city, company.id, pick.type, pick.cell, persona.tier(city, pick.cell, pick.type));
  if (opened.ok) {
    const name = draft.companies[index].name;
    pushLog(draft, `${name}在${city.districts[city.cells[pick.cell].district]}开了一家${TYPES[pick.type].label}`);
  }
}
