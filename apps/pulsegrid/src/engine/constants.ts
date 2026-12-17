import type { EdgeType, PoiKind, Side, UnitKind } from "./types.ts";

/** The engine steps at a fixed rate; rendering interpolates between steps. */
export const TICK_HZ = 10;
export const DT = 1 / TICK_HZ;
export const MATCH_SECONDS = 300;

/** Base speed in metres per second. A courier crosses half the battlefield (about 1.4 km) in roughly 27 s. */
export const UNIT_SPEED: Record<UnitKind, number> = { courier: 50, patrol: 40 };
/** Speed factor by road type; a park greenway is the fast one. */
export const EDGE_SPEED: Record<EdgeType, number> = { bridge: 1, arterial: 1.12, park: 1.25, street: 1 };
/** Extra factor on a main road with a flow mark, in its flow direction. */
export const FLOW_SPEED = 1.2;
/** The largest speed factor any road can give, so a straight-line estimate never overestimates the trip time. */
export const MAX_EDGE_SPEED = EDGE_SPEED.park * FLOW_SPEED;

export const BOOST_SPEED = 1.7;
export const BOOST_SECONDS = 5;
export const JAM_SLOW = 0.35;
export const JAM_SECONDS = 8;
export const JAM_RADIUS_M = 170;
/** A patrol must be this close to a junction for it to be "its" junction (metres). */
export const JAM_ANCHOR_M = 150;
export const HIT_SLOW = 0.5;
export const HIT_SLOW_SECONDS = 4;
/** A courier that grabs an order and a patrol that seized one carry it a little slower than the empty unit. */
export const CARRY_SPEED: Record<UnitKind, number> = { courier: 0.95, patrol: 0.8 };

export const ENERGY_MAX = 100;
export const ENERGY_START = 40;
export const ENERGY_BASE_RATE = 1.2;
export const ENERGY_HUB_RATE = 0.9;
export const JAM_COST = 30;
export const BOOST_COST = 20;
export const WARP_COST = 25;
export const JAM_COOLDOWN = 14;
export const BOOST_COOLDOWN = 9;
export const WARP_COOLDOWN = 20;

/** Capture meter fill per second, by unit kind. A patrol takes a landmark in about 3.5 s, a courier in about 8 s. */
export const CAPTURE_RATE: Record<UnitKind, number> = { patrol: 0.28, courier: 0.12 };
/** Taking a landmark from the other side first drains the meter, so it takes this much longer. */
export const FLIP_FACTOR = 0.75;

/** Landmark pulse income per second, before the connected-zone multiplier. */
export const POI_INCOME: Record<PoiKind, number> = { hub: 1.1, commercial: 1.0, park: 0.8 };
/** Each extra connected owned landmark adds this much to the multiplier. */
export const ZONE_STEP = 0.3;
/** Two owned landmarks of one side are connected when the network distance between them is at most this (m). */
export const ZONE_LINK_M = 700;
/** A landmark colours the roads within this network distance (m). */
export const ZONE_RADIUS_M = 300;

export const ORDER_FIRST_AT = 12;
export const ORDER_INTERVAL = 35;
export const ORDER_JITTER = 3;
export const ORDER_VALUE = 500;
export const ORDER_BONUS_FACTOR = 1.5;
/** Each owned commercial landmark adds this to the delivery payout, up to `COMMERCIAL_BONUS_MAX` landmarks. */
export const COMMERCIAL_BONUS = 0.15;
export const COMMERCIAL_BONUS_MAX = 3;
/** A commercial landmark shows the next order's origin this long before it appears. */
export const ORDER_PREVIEW_SECONDS = 10;
export const ORDER_OPEN_SECONDS = 75;
export const ORDER_CARRY_SECONDS = 100;
export const PICKUP_M = 30;
export const DELIVER_M = 28;
export const INTERCEPT_M = 55;
export const INTERCEPT_COOLDOWN = 12;
export const MIN_ORDER_M = 900;

export const SIDES: Side[] = ["player", "ai"];
export const OTHER: Record<Side, Side> = { player: "ai", ai: "player" };
export const SIDE_OWNER: Record<Side, 1 | 2> = { player: 1, ai: 2 };
