import { assetsOf, closeOn, companyIndex, openOn, priceOn, pushLog, upgradeOn } from "./actions.ts";
import { AI_COMPANIES, aiTurn, STYLE_LABEL } from "./ai.ts";
import { settleDay, type DayConditions } from "./economy.ts";
import { EVENTS, describeEvent, eventById, eventMultiplier } from "./events.ts";
import { CHALLENGE_DAYS, START_CASH, TYPES } from "./params.ts";
import { nextInt, nextRandom } from "./rng.ts";
import { PLAYER_ID, type City, type CompanyDay, type DayReport, type GameState, type PriceTier, type Result, type Shop, type ShopType } from "./types.ts";

export { assetsOf } from "./actions.ts";

const REPORT_LIMIT = 400;
export const DEFAULT_SEED = 20260101;

/** Whether a game day is a weekend day. Day 1 is a Monday; every seventh and sixth day after it is a weekend. */
export function isWeekend(day: number): boolean {
  return (day - 1) % 7 >= 5;
}

const WEEKDAY_NAMES = ["周一", "周二", "周三", "周四", "周五", "周六", "周日"];
export function weekdayName(day: number): string {
  return WEEKDAY_NAMES[(day - 1) % 7];
}

export function createGame(city: City, seed: number = DEFAULT_SEED): GameState {
  const draft: GameState = {
    version: 1,
    cityId: city.id,
    seed: seed >>> 0,
    rng: seed >>> 0,
    day: 1,
    challengeDays: CHALLENGE_DAYS,
    sandbox: false,
    companies: [{ id: PLAYER_ID, name: "你的公司", style: null, cash: START_CASH }, ...AI_COMPANIES.map((c) => ({ id: c.id, name: c.name, style: c.style, cash: START_CASH }))],
    shops: [],
    nextShopId: 1,
    event: null,
    nextEventDay: 0,
    lastEvent: null,
    reports: [],
    lastShops: [],
    log: [],
  };
  const first = nextInt(draft.rng, 3, 5);
  draft.rng = first.state;
  draft.nextEventDay = first.value;
  for (const company of draft.companies) aiTurn(draft, city, company, true);
  return draft;
}

function conditionsFor(state: GameState, city: City): DayConditions {
  const template = state.event ? eventById(state.event.id) : null;
  const weekend = isWeekend(state.day);
  return {
    dayMultiplier: (type) => (weekend ? TYPES[type].weekend : TYPES[type].weekday),
    eventMultiplier: (type, cell) => eventMultiplier(template, city, type, cell),
  };
}

/** The event in force on the current day, as its template. */
export function activeEvent(state: GameState) {
  return state.event ? (eventById(state.event.id) ?? null) : null;
}

/** Trade the current day for every company, then move to the next day (events, then the AI's moves). */
export function advanceDay(state: GameState, city: City): GameState {
  const draft = structuredClone(state);
  const weekend = isWeekend(draft.day);
  const template = activeEvent(draft);
  const results = settleDay(city, draft.shops, conditionsFor(draft, city));

  const totals: Record<string, CompanyDay> = {};
  for (const company of draft.companies) totals[company.id] = { revenue: 0, net: 0, cash: 0, assets: 0, shops: 0 };
  draft.shops.forEach((shop, i) => {
    const r = results[i];
    shop.lossStreak = r.net < 0 ? shop.lossStreak + 1 : 0;
    const t = totals[shop.owner];
    t.revenue += r.revenue;
    t.net += r.net;
    t.shops++;
  });
  for (const company of draft.companies) {
    company.cash += totals[company.id].net;
    totals[company.id].cash = company.cash;
    totals[company.id].assets = assetsOf(draft, company.id);
  }
  const report: DayReport = { day: draft.day, weekend, event: template ? describeEvent(template, city).name : null, companies: totals, shopCount: draft.shops.length };
  draft.reports.push(report);
  if (draft.reports.length > REPORT_LIMIT) draft.reports.splice(0, draft.reports.length - REPORT_LIMIT);
  draft.lastShops = results;

  draft.day++;
  if (draft.event && draft.day > draft.event.endDay) draft.event = null;
  if (!draft.event && draft.day >= draft.nextEventDay) startEvent(draft, city);
  for (const company of draft.companies) aiTurn(draft, city, company);
  return draft;
}

function startEvent(draft: GameState, city: City) {
  // Never the same event twice in a row.
  const pool = EVENTS.filter((e) => e.id !== draft.lastEvent);
  const pick = nextRandom(draft.rng);
  const template = pool[Math.floor(pick.value * pool.length)];
  const gap = nextInt(pick.state, 3, 5);
  draft.rng = gap.state;
  draft.event = { id: template.id, startDay: draft.day, endDay: draft.day + template.days - 1 };
  draft.lastEvent = template.id;
  draft.nextEventDay = draft.day + gap.value;
  pushLog(draft, `城市事件：${describeEvent(template, city).name}`);
}

/** Whether the challenge period has been played out (the summary is due unless the player chose to go on). */
export function challengeOver(state: GameState): boolean {
  return state.day > state.challengeDays;
}

export function summaryDue(state: GameState): boolean {
  return challengeOver(state) && !state.sandbox;
}

export function continueSandbox(state: GameState): GameState {
  return { ...structuredClone(state), sandbox: true };
}

/* ---------- the player's commands ---------- */

function act(state: GameState, run: (draft: GameState) => Result<unknown>): Result<GameState> {
  const draft = structuredClone(state);
  const result = run(draft);
  return result.ok ? { ok: true, value: draft } : result;
}

export function openShop(state: GameState, city: City, type: ShopType, cell: number, price: PriceTier = "standard"): Result<GameState> {
  return act(state, (d) => {
    const opened = openOn(d, city, PLAYER_ID, type, cell, price);
    if (opened.ok) pushLog(d, `你在${city.districts[city.cells[cell].district]}开了一家${TYPES[type].label}`);
    return opened;
  });
}

export function setShopPrice(state: GameState, shopId: string, tier: PriceTier): Result<GameState> {
  return act(state, (d) => priceOn(d, PLAYER_ID, shopId, tier));
}

export function upgradeShop(state: GameState, shopId: string): Result<GameState> {
  return act(state, (d) => {
    const up = upgradeOn(d, PLAYER_ID, shopId);
    if (up.ok) pushLog(d, `你把${TYPES[up.value.type].label}升到了 Lv${up.value.level}`);
    return up;
  });
}

export function closeShop(state: GameState, shopId: string): Result<GameState> {
  return act(state, (d) => {
    const shop = d.shops.find((s) => s.id === shopId);
    const closed = closeOn(d, PLAYER_ID, shopId);
    if (closed.ok && shop) pushLog(d, `你关闭了${TYPES[shop.type].label}，回收 ¥${closed.value.toLocaleString("en-US")}`);
    return closed;
  });
}

/* ---------- reading the state ---------- */

export function playerShops(state: GameState): Shop[] {
  return state.shops.filter((s) => s.owner === PLAYER_ID);
}

export interface RankRow {
  id: string;
  name: string;
  style: string | null;
  assets: number;
  cash: number;
  lastNet: number;
  shops: number;
  rank: number;
}

/** All companies, best first, ranked by assets (cash plus book value). `lastNet` is the latest settled day's profit. */
export function ranking(state: GameState): RankRow[] {
  const last = state.reports[state.reports.length - 1];
  const rows = state.companies.map((c) => ({
    id: c.id,
    name: c.name,
    style: c.style ? STYLE_LABEL[c.style] : null,
    assets: assetsOf(state, c.id),
    cash: c.cash,
    lastNet: last?.companies[c.id]?.net ?? 0,
    shops: state.shops.filter((s) => s.owner === c.id).length,
    rank: 0,
  }));
  rows.sort((a, b) => b.assets - a.assets || a.id.localeCompare(b.id));
  rows.forEach((r, i) => (r.rank = i + 1));
  return rows;
}

export function profitRanking(state: GameState): RankRow[] {
  return [...ranking(state)].sort((a, b) => b.lastNet - a.lastNet || a.id.localeCompare(b.id)).map((r, i) => ({ ...r, rank: i + 1 }));
}

export type Grade = "S" | "A" | "B" | "C" | "D";

export interface Summary {
  grade: Grade;
  gradeText: string;
  assets: number;
  profit: number;
  multiple: number;
  rank: number;
  companies: number;
  shops: number;
  bestDay: { day: number; net: number } | null;
  worstDay: { day: number; net: number } | null;
}

const GRADES: readonly { min: number; grade: Grade; text: string }[] = [
  { min: 2.2, grade: "S", text: "城市传奇：资产翻了一倍还多" },
  { min: 1.6, grade: "A", text: "商业新贵：稳稳盈利，扩张得当" },
  { min: 1.25, grade: "B", text: "稳健经营：有赚头，还有优化空间" },
  { min: 1, grade: "C", text: "保本经营：没有亏损，也谈不上胜出" },
  { min: -Infinity, grade: "D", text: "经营亏损：回头看看选址与定价" },
];

export function summarize(state: GameState): Summary {
  const assets = assetsOf(state, PLAYER_ID);
  const multiple = assets / START_CASH;
  const grade = GRADES.find((g) => multiple >= g.min)!;
  const days = state.reports.map((r) => ({ day: r.day, net: r.companies[PLAYER_ID]?.net ?? 0 }));
  const sorted = [...days].sort((a, b) => b.net - a.net);
  const rank = ranking(state).find((r) => r.id === PLAYER_ID)!.rank;
  return {
    grade: grade.grade,
    gradeText: grade.text,
    assets,
    profit: assets - START_CASH,
    multiple,
    rank,
    companies: state.companies.length,
    shops: playerShops(state).length,
    bestDay: sorted[0] ?? null,
    worstDay: sorted[sorted.length - 1] ?? null,
  };
}

export function playerCash(state: GameState): number {
  return state.companies[companyIndex(state, PLAYER_ID)].cash;
}
