import { BOOST_COST, JAM_ANCHOR_M, JAM_COST, MATCH_SECONDS, SIDE_OWNER, WARP_COST } from "../engine/constants.ts";
import { nearestNode } from "../engine/graph.ts";
import { bonusLabel, deliveryPayout, isJammed, orderLabel, orderPreview, ownedOfKind, totalScore, unitById } from "../engine/sim.ts";
import type { GameGraph, GameState, Order, Side, Unit } from "../engine/types.ts";

export const SIDE_LABEL: Record<Side, string> = { player: "我方", ai: "对手" };
export const KIND_LABEL = { hub: "枢纽站", commercial: "商业区", park: "公园绿地" } as const;
export const UNIT_LABEL = { courier: "信使", patrol: "巡逻车" } as const;

/** 4:32 for 272 seconds; the clock never shows less than 0:00. */
export function formatClock(seconds: number): string {
  const whole = Math.max(0, Math.ceil(seconds - 1e-9));
  return `${Math.floor(whole / 60)}:${String(whole % 60).padStart(2, "0")}`;
}

export interface SkillState {
  ready: boolean;
  /** Seconds of cooldown left, 0 when none. */
  cooldown: number;
  /** Why the skill cannot be used now, or null. */
  reason: string | null;
  cost: number;
}

export interface HudOrder {
  id: string;
  label: string;
  bonus: string;
  state: Order["state"];
  carrier: Side | null;
  secondsLeft: number;
  /** What delivering it now would pay the player (with the bonus when it is met). */
  payout: number;
  met: boolean;
  origin: number;
  dest: number;
}

export interface Hud {
  status: GameState["status"];
  time: number;
  clock: string;
  total: Record<Side, number>;
  control: Record<Side, number>;
  delivery: Record<Side, number>;
  rate: Record<Side, number>;
  energy: number;
  owned: Record<Side, number>;
  zone: Record<Side, number>;
  intercepts: Record<Side, number>;
  skills: { jam: SkillState; boost: SkillState; warp: SkillState };
  orders: HudOrder[];
  /** The origin node of the next order, when the player holds a commercial landmark and it is near. */
  preview: { origin: number; name: string; inSeconds: number } | null;
  winner: GameState["winner"];
}

function skillStates(graph: GameGraph, state: GameState, side: Side, selected: Unit | undefined): Hud["skills"] {
  const cooldown = (key: "jam" | "boost" | "warp") => Math.max(0, state.ready[side][key] - state.time);
  const energy = state.energy[side];
  const jam = ((): SkillState => {
    const patrol = state.units.find((unit) => unit.side === side && unit.kind === "patrol");
    let reason: string | null = null;
    if (!patrol) reason = "没有巡逻车";
    else if (cooldown("jam") > 0) reason = "冷却中";
    else if (energy < JAM_COST) reason = "能量不足";
    else if (nearestNode(graph, patrol).distance > JAM_ANCHOR_M) reason = "巡逻车不在路口附近";
    return { ready: reason === null, cooldown: cooldown("jam"), reason, cost: JAM_COST };
  })();
  const boost = ((): SkillState => {
    let reason: string | null = null;
    if (!selected) reason = "先选中一个单位";
    else if (cooldown("boost") > 0) reason = "冷却中";
    else if (energy < BOOST_COST) reason = "能量不足";
    return { ready: reason === null, cooldown: cooldown("boost"), reason, cost: BOOST_COST };
  })();
  const warp = ((): SkillState => {
    const owner = SIDE_OWNER[side];
    const here = selected && selected.leg === null ? graph.poiAtNode.get(selected.node) : undefined;
    const ownedHubs = ownedOfKind(graph, state, side, "hub");
    let reason: string | null = null;
    if (!selected) reason = "先选中一个单位";
    else if (ownedHubs < 2) reason = "需要占领两个枢纽站";
    else if (here === undefined || graph.pois[here].kind !== "hub" || state.pois[here].owner !== owner) reason = "需要停在己方枢纽站";
    else if (isJammed(state, selected)) reason = "被信号干扰";
    else if (cooldown("warp") > 0) reason = "冷却中";
    else if (energy < WARP_COST) reason = "能量不足";
    return { ready: reason === null, cooldown: cooldown("warp"), reason, cost: WARP_COST };
  })();
  return { jam, boost, warp };
}

export function makeHud(graph: GameGraph, state: GameState, selected?: Unit): Hud {
  const preview = orderPreview(graph, state, "player");
  const orders: HudOrder[] = state.orders
    .filter((order) => order.state === "open" || order.state === "carried")
    .map((order) => ({
      id: order.id,
      label: orderLabel(graph, order),
      bonus: bonusLabel(graph, order.bonus),
      state: order.state,
      carrier: order.carrier ? (unitById(state, order.carrier)?.side ?? null) : null,
      secondsLeft: Math.max(0, order.expiresAt - state.time),
      payout: deliveryPayout(graph, state, "player", { ...order, met: true }),
      met: order.met,
      origin: order.origin,
      dest: order.dest,
    }));
  return {
    status: state.status,
    time: state.time,
    clock: formatClock(MATCH_SECONDS - state.time),
    total: { player: totalScore(state, "player"), ai: totalScore(state, "ai") },
    control: { player: Math.round(state.stats.player.control), ai: Math.round(state.stats.ai.control) },
    delivery: { player: Math.round(state.stats.player.delivery), ai: Math.round(state.stats.ai.delivery) },
    rate: { player: state.rate.player, ai: state.rate.ai },
    energy: state.energy.player,
    owned: {
      player: state.pois.filter((poi) => poi.owner === 1).length,
      ai: state.pois.filter((poi) => poi.owner === 2).length,
    },
    zone: { player: state.zoneSize.player, ai: state.zoneSize.ai },
    intercepts: { player: state.stats.player.intercepts, ai: state.stats.ai.intercepts },
    skills: skillStates(graph, state, "player", selected),
    orders,
    preview: preview ? { origin: preview.origin, name: graph.poiAtNode.has(preview.origin) ? graph.pois[graph.poiAtNode.get(preview.origin)!].name : "路口", inSeconds: preview.inSeconds } : null,
    winner: state.winner,
  };
}


/** A short description of what a unit is doing, for the unit switcher. */
export function unitStatus(graph: GameGraph, state: GameState, unit: Unit): string {
  if (unit.carrying) return "带单送货";
  if (unit.leg === null && unit.route.length === 0) {
    const poi = graph.poiAtNode.get(unit.node);
    if (poi !== undefined) {
      const meter = state.pois[poi];
      if (meter.owner !== SIDE_OWNER[unit.side]) return `占领 ${graph.pois[poi].name}`;
      return `驻守 ${graph.pois[poi].name}`;
    }
    return "待命";
  }
  return "移动中";
}

export interface SideSummary {
  total: number;
  control: number;
  delivery: number;
  intercepts: number;
  deliveries: number;
  /** The landmarks the side holds at the end. */
  pois: string[];
}

export interface MatchSummary {
  winner: GameState["winner"];
  player: SideSummary;
  ai: SideSummary;
}

/** What the end panel shows. */
export function makeSummary(graph: GameGraph, state: GameState): MatchSummary {
  const side = (who: Side): SideSummary => ({
    total: totalScore(state, who),
    control: Math.round(state.stats[who].control),
    delivery: Math.round(state.stats[who].delivery),
    intercepts: state.stats[who].intercepts,
    deliveries: state.stats[who].deliveries,
    pois: graph.pois.filter((poi) => state.pois[poi.index].owner === SIDE_OWNER[who]).map((poi) => poi.name),
  });
  return { winner: state.winner, player: side("player"), ai: side("ai") };
}
