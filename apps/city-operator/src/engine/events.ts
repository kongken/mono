import type { City, EventAreas, ShopType } from "./types.ts";

/**
 * Light city events: one every 3-5 days, lasting one or two days, each nudging some types in some places.
 * An event is stored in the game only as `{ id, startDay, endDay }`; what it does is this table.
 */

export type EventScope = { kind: "all" } | { kind: "area"; area: keyof EventAreas } | { kind: "traffic"; min: number };

export interface EventEffect {
  types: readonly ShopType[];
  multiplier: number;
  scope: EventScope;
}

/** A string, or a function of the city's event areas for the events that name a place. */
type Say = string | ((areas: EventAreas) => string);
const list = (a: { districts: readonly string[] }, sep = "、") => a.districts.join(sep);

export interface EventTemplate {
  id: string;
  name: Say;
  /** One line for the HUD: what happens and who it touches. */
  text: Say;
  days: number;
  effects: readonly EventEffect[];
}

const ALL: readonly ShopType[] = ["coffee", "convenience", "restaurant", "hotel"];

export const EVENTS: readonly EventTemplate[] = [
  {
    id: "rain",
    name: "暴雨通勤日",
    text: "全城暴雨：便利店客流上升，咖啡、餐厅与酒店客流下降。",
    days: 1,
    effects: [
      { types: ["convenience"], multiplier: 1.25, scope: { kind: "all" } },
      { types: ["coffee", "restaurant"], multiplier: 0.85, scope: { kind: "all" } },
      { types: ["hotel"], multiplier: 0.92, scope: { kind: "all" } },
    ],
  },
  {
    id: "expo",
    name: (a) => `${a.expo.label}会展`,
    text: (a) => `${list(a.expo)}举办会展：酒店、餐厅、咖啡客流大增。`,
    days: 2,
    effects: [
      { types: ["hotel"], multiplier: 1.6, scope: { kind: "area", area: "expo" } },
      { types: ["restaurant"], multiplier: 1.3, scope: { kind: "area", area: "expo" } },
      { types: ["coffee"], multiplier: 1.2, scope: { kind: "area", area: "expo" } },
    ],
  },
  {
    id: "metro-limit",
    name: "地铁临时限流",
    text: "高客流地铁枢纽周边（交通评分 70 以上）限流：各业态客流下降三成。",
    days: 1,
    effects: [{ types: ALL, multiplier: 0.7, scope: { kind: "traffic", min: 70 } }],
  },
  {
    id: "festival",
    name: "周末消费节",
    text: "全城消费节：餐厅、咖啡与便利店客流上升。",
    days: 2,
    effects: [
      { types: ["restaurant"], multiplier: 1.25, scope: { kind: "all" } },
      { types: ["coffee"], multiplier: 1.2, scope: { kind: "all" } },
      { types: ["convenience"], multiplier: 1.1, scope: { kind: "all" } },
    ],
  },
  {
    id: "heat",
    name: "高温预警",
    text: "高温天：咖啡与便利店客流上升，餐厅客流下降。",
    days: 1,
    effects: [
      { types: ["coffee"], multiplier: 1.18, scope: { kind: "all" } },
      { types: ["convenience"], multiplier: 1.1, scope: { kind: "all" } },
      { types: ["restaurant"], multiplier: 0.9, scope: { kind: "all" } },
    ],
  },
  {
    id: "summit",
    name: "国际商务峰会",
    text: (a) => `${list(a.summit)}举办商务峰会：酒店、咖啡、餐厅客流上升。`,
    days: 2,
    effects: [
      { types: ["hotel"], multiplier: 1.35, scope: { kind: "area", area: "summit" } },
      { types: ["coffee"], multiplier: 1.25, scope: { kind: "area", area: "summit" } },
      { types: ["restaurant"], multiplier: 1.15, scope: { kind: "area", area: "summit" } },
    ],
  },
  {
    id: "tourist-peak",
    name: "景区客流高峰",
    text: (a) => `${list(a.tourist, "与")}游客高峰：酒店、餐厅客流上升。`,
    days: 1,
    effects: [
      { types: ["hotel"], multiplier: 1.5, scope: { kind: "area", area: "tourist" } },
      { types: ["restaurant"], multiplier: 1.3, scope: { kind: "area", area: "tourist" } },
    ],
  },
];

/** What the HUD and the log say about an event in this city: its title and its one-line description. */
export function describeEvent(template: EventTemplate, city: Pick<City, "areas">): { name: string; text: string } {
  const say = (v: Say) => (typeof v === "string" ? v : v(city.areas));
  return { name: say(template.name), text: say(template.text) };
}

export function eventById(id: string): EventTemplate | undefined {
  return EVENTS.find((e) => e.id === id);
}

function inScope(scope: EventScope, city: City, cell: number): boolean {
  const c = city.cells[cell];
  switch (scope.kind) {
    case "all":
      return true;
    case "area":
      return city.areas[scope.area].districts.includes(city.districts[c.district]);
    case "traffic":
      return c.scores.traffic >= scope.min;
  }
}

/** The multiplier an event puts on a type's demand in a cell (1 when it does not touch it). */
export function eventMultiplier(template: EventTemplate | null | undefined, city: City, type: ShopType, cell: number): number {
  if (!template) return 1;
  let m = 1;
  for (const effect of template.effects) if (effect.types.includes(type) && inScope(effect.scope, city, cell)) m *= effect.multiplier;
  return m;
}

/** Which types an event touches and where, for the HUD ("受影响业态 / 片区"). */
export function eventAffects(template: EventTemplate, city: Pick<City, "areas">): { types: ShopType[]; where: string } {
  const types = [...new Set(template.effects.flatMap((e) => e.types))] as ShopType[];
  const scopes = template.effects.map((e) => e.scope);
  const first = scopes[0];
  let where = "全城";
  if (scopes.every((s) => s.kind === "all")) where = "全城";
  else if (first.kind === "area") where = city.areas[first.area].districts.join("、");
  else if (first.kind === "traffic") where = `交通评分 ≥ ${first.min} 的片区`;
  return { types, where };
}
