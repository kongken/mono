/** Everything the game engine and the renderer share. The engine is plain TypeScript: no React, no MapLibre, no clock. */

export type EdgeType = "bridge" | "arterial" | "park" | "street";
export type PoiKind = "hub" | "commercial" | "park";
export type Side = "player" | "ai";
export type UnitKind = "courier" | "patrol";
export type Dir = 1 | -1;

// ---- the static graph pack (src/data/*.generated.ts, written by scripts/build-graph.mjs) -------------------------

export interface PackNode {
  id: string;
  lng: number;
  lat: number;
}

export interface PackEdge {
  a: string;
  b: string;
  /** Edge type. */
  t: EdgeType;
  /** Length in metres along the road. */
  l: number;
  /** The bridge crosses the map's water (Suzhou Creek, Shaji Yong, the Lychee Bay canal). */
  river?: 1;
  /** A one-way main road: +1 is faster from `a` to `b`, -1 faster from `b` to `a` (both ways stay passable). */
  flow?: 1 | -1;
  name?: string;
  /** Intermediate [lng, lat] points between the two nodes. */
  shape?: [number, number][];
}

export interface PackPoi {
  id: string;
  kind: PoiKind;
  name: string;
  nameEn: string;
  /** The landmark's own WGS 84 position. */
  lat: number;
  lng: number;
  /** The graph node the landmark is bound to. */
  node: string;
}

export interface GraphPackMeta {
  format: string;
  area: { id: string; name: string; nameEn: string; bbox: { west: number; south: number; east: number; north: number } };
  source: {
    kind: string;
    osmBaseTimestamp: string | null;
    retrieved: string;
    query: string;
    inputSha256: string;
    seedFile: string;
    license: string;
    attribution: string;
  };
  params: { mergeM: number; deadEndM: number; shapeToleranceM: number; maxFlowEdges: number };
  stats: {
    nodes: number;
    edges: number;
    byType: Record<EdgeType, number>;
    riverBridges: number;
    flowEdges: number;
    totalKm: number;
    pois: { total: number; hub: number; commercial: number; park: number };
  };
}

export interface GraphPack {
  meta: GraphPackMeta;
  nodes: PackNode[];
  edges: PackEdge[];
  pois: PackPoi[];
}

// ---- the runtime graph -----------------------------------------------------------------------------------------

/** A point in the flat local metric (metres east and north of the area centre). */
export interface Pt {
  x: number;
  y: number;
}

export interface GNode extends Pt {
  index: number;
  id: string;
  lng: number;
  lat: number;
}

export interface GEdge {
  index: number;
  a: number;
  b: number;
  type: EdgeType;
  river: boolean;
  flow: 0 | 1 | -1;
  name: string;
  /** Length in metres, from the shape. */
  length: number;
  /** The shape from node `a` to node `b`, local metres. */
  pts: Pt[];
  /** Distance along the shape of each point. */
  cum: number[];
}

export interface Arc {
  to: number;
  edge: number;
  dir: Dir;
}

export interface GPoi {
  index: number;
  id: string;
  kind: PoiKind;
  name: string;
  nameEn: string;
  node: number;
  lng: number;
  lat: number;
}

/**
 * What differs between maps but is not in the road data: where the two sides start, what a "water bridge" bonus is
 * called, and how orders that want the bridge bonus are picked (see `scheduleOrder`). One entry per area, in `areas.ts`.
 */
export interface AreaRules {
  /** The area id this applies to (`pack.meta.area.id`). */
  id: string;
  /** The landmark each unit starts on. */
  starts: Record<Side, Record<UnitKind, string>>;
  /** The water the map's bridge bonus is about, said in the orders and the route preview, e.g. "苏州河桥梁". */
  waterBridge: string;
  /**
   * How a "water bridge" order is picked. `banks`: the ends are on the two banks left when the water bridges are
   * taken away (needs water that really splits the map). `route`: the fastest route between the ends uses a water
   * bridge (for a map where water only partly separates the districts).
   */
  crossing: "banks" | "route";
}

export interface GameGraph {
  pack: GraphPack;
  rules: AreaRules;
  nodes: GNode[];
  nodeIndex: Map<string, number>;
  edges: GEdge[];
  adj: Arc[][];
  pois: GPoi[];
  poiAtNode: Map<number, number>;
  /** Network distance in metres between the nodes of every pair of landmarks. */
  poiDistance: number[][];
  /** 0 for the larger bank of the map's water, 1 for the other, per node (on a map where the water does not split it every node is 0). */
  bank: Int8Array;
  toLngLat(p: Pt): [number, number];
}

// ---- the game state --------------------------------------------------------------------------------------------

export interface Leg {
  edge: number;
  dir: Dir;
}

export interface Unit {
  id: string;
  side: Side;
  kind: UnitKind;
  /** The node the unit stands on, or -1 while it is on a road. */
  node: number;
  /** The road leg the unit is on, if any. */
  leg: (Leg & { along: number }) | null;
  /** Legs still to take after the current one. */
  route: Leg[];
  dest: number | null;
  /** The order the unit carries, if any. */
  carrying: string | null;
  boostUntil: number;
  slowUntil: number;
  interceptReadyAt: number;
  /** Position now and one tick ago, for smooth drawing. */
  x: number;
  y: number;
  px: number;
  py: number;
}

export type OwnerId = 0 | 1 | 2;

export interface PoiState {
  /** 0 neutral, 1 player, 2 AI. */
  owner: OwnerId;
  /** The side the capture meter is filling for, 0 when none. */
  claimant: OwnerId;
  /** 0..1 */
  progress: number;
  /** Who is standing on it this tick (bit 1 player, bit 2 AI). */
  present: number;
}

export type OrderState = "open" | "carried" | "done" | "expired";
export type OrderBonus = "bridge" | "park";

export interface Order {
  id: string;
  origin: number;
  dest: number;
  bonus: OrderBonus;
  value: number;
  spawnedAt: number;
  expiresAt: number;
  state: OrderState;
  carrier: string | null;
  /** The bonus condition has been met on the way. */
  met: boolean;
}

export interface Jam {
  id: number;
  side: Side;
  node: number;
  x: number;
  y: number;
  until: number;
  radius: number;
}

export interface SideStats {
  control: number;
  delivery: number;
  intercepts: number;
  deliveries: number;
  captures: number;
}

export type GameEventType = "capture" | "lost" | "order" | "pickup" | "delivery" | "intercept" | "jam" | "boost" | "warp" | "expire" | "start" | "end";

export interface GameEvent {
  t: number;
  type: GameEventType;
  side: Side | null;
  text: string;
}

export type GameStatus = "ready" | "running" | "paused" | "over";

export interface NextOrder {
  at: number;
  origin: number;
  dest: number;
  bonus: OrderBonus;
}

export interface GameState {
  seed: number;
  rng: number;
  tick: number;
  time: number;
  status: GameStatus;
  units: Unit[];
  pois: PoiState[];
  orders: Order[];
  orderCount: number;
  nextOrder: NextOrder;
  energy: Record<Side, number>;
  stats: Record<Side, SideStats>;
  jams: Jam[];
  jamCount: number;
  /** Earliest game time each side may use a skill again. */
  ready: Record<Side, { jam: number; boost: number; warp: number }>;
  /** 0 none, 1 player, 2 AI, 3 contested, per edge. */
  edgeOwner: Uint8Array;
  /** Pulse score per second each side earns now. */
  rate: Record<Side, number>;
  /** Connected owned landmarks (the biggest group's size) per side. */
  zoneSize: Record<Side, number>;
  events: GameEvent[];
  /** Set when a side's capture or loss changed who owns what, so the renderer redraws the zones. */
  zoneVersion: number;
  winner: Side | "draw" | null;
}

export type Command =
  | { type: "move"; unitId: string; node: number }
  | { type: "jam"; side: Side; unitId?: string }
  | { type: "boost"; side: Side; unitId: string }
  | { type: "warp"; side: Side; unitId: string; poi: number };

export type CommandResult = { ok: true } | { ok: false; reason: string };
