import type { Dimension, PriceTier, ShopType } from "./types.ts";

/** Every number of the Phase 0 economy lives here, so a balance change is one file and the spec table follows it. */

export const START_CASH = 100_000;
export const CHALLENGE_DAYS = 30;
/** Salvage paid back when a shop is closed, as a share of the money put into it. */
export const SALVAGE_RATE = 0.4;
/** The share of the invested money that counts as an asset of a running shop (the book value used by the ranking). */
export const BOOK_RATE = 0.6;
/** At most this many shops of all owners and types in one cell. */
export const MAX_SHOPS_PER_CELL = 4;

/** Weight of a neighbouring cell (grid distance 1) in a trade area; the cell itself weighs 1. */
export const NEIGHBOR_WEIGHT = 0.45;
export const SELF_WEIGHT = 1;
/** The share of demand that goes to shops outside the model (a constant pull, in the units of shop attractiveness). */
export const OUTSIDE_PULL = 1.2;
/** The curve that turns a cell's weighted score (0..1) into demand: a low score is punished harder than it is rewarded. */
export const APPEAL_EXPONENT = 1.5;

/** Rent of a cell grows by this share for every other shop already trading in it (all owners, all types). */
export const RENT_PUSH_PER_SHOP = 0.2;
/** Head-office fee: from the 4th shop of one owner on, every extra shop adds this share of revenue to the fee rate of all shops. */
export const HQ_FREE_SHOPS = 3;
export const HQ_RATE_PER_SHOP = 0.012;
export const HQ_RATE_CAP = 0.2;

export interface TypeParams {
  label: string;
  /** Short word used on the map markers. */
  short: string;
  buildCost: number;
  /** Customers (room nights for a hotel) a cell at full appeal sends to the type in one day. */
  potential: number;
  /** Customers one shop can serve in a day at level 1. */
  capacity: number;
  /** A cell as a whole serves at most this many customers of the type per day, however many shops it holds. */
  cellCapacity: number;
  ticket: number;
  /** Share of revenue spent on goods. */
  cogsRate: number;
  laborFixed: number;
  laborPerCustomer: number;
  maintenance: number;
  /** Multiplier on the cell's base rent. */
  rentFactor: number;
  weights: Partial<Record<Dimension, number>>;
  /** Demand multiplier on a weekday and on a weekend day. */
  weekday: number;
  weekend: number;
}

export const TYPES: Record<ShopType, TypeParams> = {
  coffee: {
    label: "咖啡店",
    short: "咖",
    buildCost: 18_000,
    potential: 52,
    capacity: 150,
    cellCapacity: 330,
    ticket: 38,
    cogsRate: 0.26,
    laborFixed: 320,
    laborPerCustomer: 0,
    maintenance: 70,
    rentFactor: 0.7,
    weights: { office: 0.45, traffic: 0.3, commercial: 0.25 },
    weekday: 1.15,
    weekend: 0.72,
  },
  convenience: {
    label: "便利店",
    short: "便",
    buildCost: 25_000,
    potential: 180,
    capacity: 300,
    cellCapacity: 650,
    ticket: 26,
    cogsRate: 0.67,
    laborFixed: 320,
    laborPerCustomer: 0,
    maintenance: 70,
    rentFactor: 0.8,
    weights: { traffic: 0.45, population: 0.4, office: 0.15 },
    weekday: 1,
    weekend: 1.04,
  },
  restaurant: {
    label: "餐厅",
    short: "餐",
    buildCost: 45_000,
    potential: 38,
    capacity: 110,
    cellCapacity: 240,
    ticket: 130,
    cogsRate: 0.32,
    laborFixed: 600,
    laborPerCustomer: 10,
    maintenance: 140,
    rentFactor: 1.1,
    weights: { population: 0.35, commercial: 0.35, office: 0.2, tourism: 0.1 },
    weekday: 0.88,
    weekend: 1.38,
  },
  hotel: {
    label: "精品酒店",
    short: "酒",
    buildCost: 85_000,
    potential: 10,
    capacity: 40,
    cellCapacity: 80,
    ticket: 560,
    cogsRate: 0.1,
    laborFixed: 1500,
    laborPerCustomer: 30,
    maintenance: 450,
    rentFactor: 2.4,
    weights: { tourism: 0.5, traffic: 0.3, commercial: 0.2 },
    weekday: 0.82,
    weekend: 1.45,
  },
};

export interface TierParams {
  label: string;
  ticket: number;
  attraction: number;
}

export const TIERS: Record<PriceTier, TierParams> = {
  budget: { label: "平价", ticket: 0.85, attraction: 1.3 },
  standard: { label: "标准", ticket: 1, attraction: 1 },
  premium: { label: "精品", ticket: 1.25, attraction: 0.78 },
};

/** In a cell where (commercial + office) / 2 reaches this score, the premium attraction penalty is halved. */
export const PREMIUM_FRIENDLY_SCORE = 60;

export interface LevelParams {
  /** Cost of reaching this level from the one before (0 for level 1: the build cost). */
  upgradeCostRate: number;
  capacity: number;
  attraction: number;
  maintenance: number;
}

/** Levels 1..3; index 0 is level 1. */
export const LEVELS: readonly LevelParams[] = [
  { upgradeCostRate: 0, capacity: 1, attraction: 1, maintenance: 1 },
  { upgradeCostRate: 0.5, capacity: 1.45, attraction: 1.18, maintenance: 1.5 },
  { upgradeCostRate: 0.8, capacity: 2, attraction: 1.38, maintenance: 2.2 },
];
export const MAX_LEVEL = 3;
/** Labor grows with the level too (a bigger shop needs more staff). */
export const LABOR_PER_LEVEL = 0.3;

/** Share of customers, day after day: used by the one-number "typical day" estimate in the drawer. */
export function typicalDayMultiplier(type: ShopType): number {
  const t = TYPES[type];
  return (5 * t.weekday + 2 * t.weekend) / 7;
}
