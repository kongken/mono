/**
 * Types of the City Operator engine. Everything here is plain, JSON-serialisable data: the engine has no React,
 * MapLibre, DOM or clock in it, so the same code can later run in a settlement worker (Phase 1).
 */

export const SHOP_TYPES = ["coffee", "convenience", "restaurant", "hotel"] as const;
export type ShopType = (typeof SHOP_TYPES)[number];

export const PRICE_TIERS = ["budget", "standard", "premium"] as const;
export type PriceTier = (typeof PRICE_TIERS)[number];

export const DIMENSIONS = ["population", "traffic", "commercial", "office", "tourism"] as const;
export type Dimension = (typeof DIMENSIONS)[number];

export type Scores = Record<Dimension, number>;

/** What the map says about a cell, in plain counts (so a score can be explained to the player). */
export interface CellFeatures {
  subway: number;
  bus: number;
  office: number;
  retail: number;
  food: number;
  attractions: number;
  hotels: number;
  parks: number;
  residential: number;
  /** Share of the cell covered by water, in percent (0..100). Active cells are mostly land. */
  water: number;
}

export interface CityCell {
  /** H3 index, resolution 9. */
  h3: string;
  /** Index into `City.districts`. */
  district: number;
  lat: number;
  lng: number;
  /** Base land rent, yen per day, before the per-type factor and the crowding push. */
  rent: number;
  scores: Scores;
  features: CellFeatures;
  /** Indices of the active cells at grid distance 1 (at most six). Symmetric. */
  neighbors: number[];
}

/** The named places a city's events happen in: district names of the pack, and a short label for the event title. */
export interface EventArea {
  districts: readonly string[];
  label: string;
}

/** Where the three place-bound events (trade fair, business summit, tourist peak) take place in a city. A game-play choice, not map data. */
export interface EventAreas {
  expo: EventArea;
  summit: EventArea;
  tourist: EventArea;
}

export const NO_AREAS: EventAreas = { expo: { districts: [], label: "" }, summit: { districts: [], label: "" }, tourist: { districts: [], label: "" } };

/** A decoded city pack, ready for the engine. */
export interface City {
  id: string;
  name: string;
  resolution: number;
  districts: string[];
  /** Where the place-bound city events happen. */
  areas: EventAreas;
  /**
   * How strong the city's demand is, as a multiplier on every cell's demand (1 for the reference city, Shanghai).
   * A game-play calibration that makes the 30-day challenge comparably winnable in a city whose map data is thinner;
   * it is not a measured quantity. See "校准" in docs/city-operator/spec.md.
   */
  demand: number;
  cells: CityCell[];
  /** Lookup from H3 index to the index in `cells`. */
  indexOf: ReadonlyMap<string, number>;
  /** Per type, per cell: the appeal of the cell for that type, 0..1 (weighted score). Precomputed. */
  appeal: Record<ShopType, Float64Array>;
}

export interface Shop {
  id: string;
  owner: string;
  type: ShopType;
  /** Index of the cell in `City.cells`. */
  cell: number;
  level: 1 | 2 | 3;
  price: PriceTier;
  openedDay: number;
  /** Money put into the shop so far (build plus upgrades); the salvage and the book value come from it. */
  invested: number;
  /** Consecutive days with a negative net, for the AI's stop-loss and the player's warning. */
  lossStreak: number;
}

export type AiStyle = "core" | "metro" | "tourism";

export interface Company {
  id: string;
  name: string;
  /** The player's own company is the only one without a style. */
  style: AiStyle | null;
  cash: number;
}

/** One company's totals for one settled day. */
export interface CompanyDay {
  revenue: number;
  net: number;
  cash: number;
  assets: number;
  shops: number;
}

export interface ShopResult {
  shopId: string;
  /** Customers wanted the shop before the capacity limits. */
  demand: number;
  /** Customers served. */
  served: number;
  capacity: number;
  revenue: number;
  cogs: number;
  labor: number;
  rent: number;
  maintenance: number;
  hq: number;
  net: number;
}

export interface DayReport {
  day: number;
  weekend: boolean;
  /** Name of the event that was active, if any. */
  event: string | null;
  companies: Record<string, CompanyDay>;
  /** Results of every shop that traded that day; only the latest report keeps them (see `GameState.lastShops`). */
  shopCount: number;
}

export interface ActiveEvent {
  id: string;
  startDay: number;
  endDay: number;
}

export interface GameState {
  version: 1;
  cityId: string;
  /** Seed that started the game; the same seed and the same commands give the same game. */
  seed: number;
  /** State of the random generator (uint32). */
  rng: number;
  /** The day that is about to be traded: 1 on a fresh game. */
  day: number;
  /** Length of the challenge in days. */
  challengeDays: number;
  /** Set once the challenge is over and the summary has been shown; the game may go on as a free sandbox. */
  sandbox: boolean;
  companies: Company[];
  shops: Shop[];
  nextShopId: number;
  /** The event in force on `day`, or null. */
  event: ActiveEvent | null;
  /** The day the next event is due to start. */
  nextEventDay: number;
  /** Id of the latest event that started, so the same one does not come twice in a row. */
  lastEvent: string | null;
  /** One report per settled day, oldest first. */
  reports: DayReport[];
  /** Per-shop results of the latest settled day. */
  lastShops: ShopResult[];
  /** Short messages for the log (newest last); capped. */
  log: string[];
}

export const PLAYER_ID = "player";

export type Result<T> = { ok: true; value: T } | { ok: false; error: string };
