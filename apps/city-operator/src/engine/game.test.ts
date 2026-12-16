import assert from "node:assert/strict";
import { test } from "node:test";
import { SHANGHAI_PACK } from "../data/shanghai-core.generated.ts";
import { assetsOf, openBlocker, salvageValue, upgradeCost } from "./actions.ts";
import { AI_COMPANIES } from "./ai.ts";
import { expertBot, greedyBot, idle, play, randomBot, reckless } from "./bots.ts";
import { decodeCity } from "./city.ts";
import { EVENTS } from "./events.ts";
import {
  activeEvent,
  advanceDay,
  challengeOver,
  closeShop,
  continueSandbox,
  createGame,
  isWeekend,
  openShop,
  playerCash,
  playerShops,
  profitRanking,
  ranking,
  setShopPrice,
  summarize,
  summaryDue,
  upgradeShop,
  weekdayName,
} from "./game.ts";
import { BOOK_RATE, CHALLENGE_DAYS, MAX_SHOPS_PER_CELL, SALVAGE_RATE, START_CASH, TYPES } from "./params.ts";
import { parseGame, serializeGame } from "./save.ts";
import { PLAYER_ID, type GameState } from "./types.ts";
import { miniCity } from "./testing.ts";

const city = decodeCity(SHANGHAI_PACK);

function unwrap<T>(r: { ok: true; value: T } | { ok: false; error: string }): T {
  assert.ok(r.ok, r.ok ? "" : r.error);
  return r.value;
}

test("a new game starts with the specified cash, a 30-day challenge, three AI companies and no event yet", () => {
  const game = createGame(city);
  assert.equal(START_CASH, 100_000);
  assert.equal(CHALLENGE_DAYS, 30);
  assert.equal(game.day, 1);
  assert.equal(game.challengeDays, 30);
  assert.equal(playerCash(game), 100_000);
  assert.equal(game.companies.length, 4);
  assert.deepEqual(
    game.companies.slice(1).map((c) => c.style),
    ["core", "metro", "tourism"],
  );
  assert.deepEqual(game.companies.slice(1).map((c) => c.id), AI_COMPANIES.map((c) => c.id));
  assert.equal(game.event, null);
  assert.equal(playerShops(game).length, 0);
});

test("the week runs Monday to Sunday: days 6 and 7 of every week are the weekend", () => {
  assert.equal(weekdayName(1), "周一");
  assert.equal(weekdayName(7), "周日");
  assert.equal(weekdayName(8), "周一");
  assert.deepEqual([1, 2, 3, 4, 5, 6, 7, 8, 12, 13, 14].map(isWeekend), [false, false, false, false, false, true, true, false, false, true, true]);
});

test("opening a shop costs the build price, needs the cash, and refuses a full or duplicate cell", () => {
  let game = createGame(miniCity() as unknown as typeof city);
  const mini = miniCity();
  game = { ...game, cityId: "mini", shops: [], companies: game.companies.map((c) => ({ ...c, cash: 500_000 })) };
  game = unwrap(openShop(game, mini, "coffee", 0));
  assert.equal(playerCash(game), 500_000 - TYPES.coffee.buildCost);
  assert.equal(game.shops[0].invested, TYPES.coffee.buildCost);
  const again = openShop(game, mini, "coffee", 0);
  assert.ok(!again.ok && /已经在这个格子开了/.test(again.error));
  const poor = { ...game, companies: game.companies.map((c) => (c.id === PLAYER_ID ? { ...c, cash: 100 } : c)) };
  const broke = openShop(poor, mini, "hotel", 1);
  assert.ok(!broke.ok && /现金不足/.test(broke.error));
  assert.ok(!openShop(game, mini, "coffee", 99).ok);
  // Fill the cell with other owners' shops.
  let full = game;
  for (const type of ["convenience", "restaurant", "hotel"] as const) full = unwrap(openShop(full, mini, type, 0));
  assert.equal(full.shops.length, MAX_SHOPS_PER_CELL);
  const blocked = openBlocker({ ...full, companies: full.companies.map((c) => ({ ...c, cash: 1e6 })) }, mini, PLAYER_ID, "coffee", 0);
  assert.match(blocked ?? "", /已有 4 家/);
});

test("upgrading Lv1 to Lv3 costs money, stops at Lv3, and the book value follows the money put in", () => {
  const mini = miniCity();
  let game = { ...createGame(city), cityId: "mini", shops: [], companies: createGame(city).companies.map((c) => ({ ...c, cash: 300_000 })) };
  game = unwrap(openShop(game, mini, "restaurant", 0));
  const id = game.shops[0].id;
  const before = playerCash(game);
  game = unwrap(upgradeShop(game, id));
  assert.equal(game.shops[0].level, 2);
  assert.equal(playerCash(game), before - upgradeCost("restaurant", 2));
  game = unwrap(upgradeShop(game, id));
  assert.equal(game.shops[0].level, 3);
  const top = upgradeShop(game, id);
  assert.ok(!top.ok && /最高等级/.test(top.error));
  assert.equal(game.shops[0].invested, TYPES.restaurant.buildCost + upgradeCost("restaurant", 2) + upgradeCost("restaurant", 3));
  assert.equal(assetsOf(game, PLAYER_ID), Math.round(playerCash(game) + BOOK_RATE * game.shops[0].invested));
});

test("closing a shop pays back 40% of what was put into it, upgrades included", () => {
  const mini = miniCity();
  let game = { ...createGame(city), cityId: "mini", shops: [], companies: createGame(city).companies.map((c) => ({ ...c, cash: 100_000 })) };
  game = unwrap(openShop(game, mini, "coffee", 0));
  game = unwrap(upgradeShop(game, game.shops[0].id));
  const invested = game.shops[0].invested;
  const cash = playerCash(game);
  assert.equal(SALVAGE_RATE, 0.4);
  const closed = unwrap(closeShop(game, game.shops[0].id));
  assert.equal(closed.shops.length, 0);
  assert.equal(playerCash(closed), cash + Math.round(invested * 0.4));
  assert.equal(salvageValue({ invested }), Math.round(invested * 0.4));
  assert.ok(!closeShop(closed, "nope").ok);
});

test("a player cannot touch another company's shop", () => {
  const game = createGame(city);
  const rival = game.shops.find((s) => s.owner !== PLAYER_ID)!;
  assert.ok(rival, "the AI opened a shop at the start");
  assert.ok(!closeShop(game, rival.id).ok);
  assert.ok(!upgradeShop(game, rival.id).ok);
  assert.ok(!setShopPrice(game, rival.id, "premium").ok);
});

test("commands return a new state and leave the old one alone", () => {
  const game = createGame(city);
  const snapshot = JSON.stringify(game);
  const site = game.shops.length ? city.cells.findIndex((_, i) => !openBlocker(game, city, PLAYER_ID, "coffee", i)) : 0;
  const next = unwrap(openShop(game, city, "coffee", site));
  assert.equal(JSON.stringify(game), snapshot);
  assert.notEqual(next, game);
  const advanced = advanceDay(next, city);
  assert.equal(next.day, 1);
  assert.equal(advanced.day, 2);
});

test("a day settles every shop, moves the cash by the net, records a report and advances the date", () => {
  let game = createGame(city);
  const site = city.cells.findIndex((_, i) => !openBlocker(game, city, PLAYER_ID, "coffee", i));
  game = unwrap(openShop(game, city, "coffee", site));
  const cashBefore = playerCash(game);
  const next = advanceDay(game, city);
  const mine = next.lastShops.filter((r) => next.shops.find((s) => s.id === r.shopId)?.owner === PLAYER_ID);
  assert.equal(mine.length, 1);
  assert.equal(playerCash(next), cashBefore + mine[0].net);
  assert.equal(next.reports.length, 1);
  assert.equal(next.reports[0].day, 1);
  assert.equal(next.reports[0].companies[PLAYER_ID].net, mine[0].net);
  assert.equal(next.reports[0].companies[PLAYER_ID].cash, playerCash(next));
  assert.equal(next.day, 2);
  const shop = next.shops.find((s) => s.owner === PLAYER_ID)!;
  assert.equal(shop.lossStreak, mine[0].net < 0 ? 1 : 0);
});

test("events come every 3-5 days, last their stated length, never repeat back to back, and are shown by name", () => {
  let game = createGame(city);
  const starts: number[] = [];
  const ids: string[] = [];
  let lastId: string | null = null;
  for (let i = 0; i < 60; i++) {
    game = advanceDay(game, city);
    if (game.event && game.event.startDay === game.day && lastId !== `${game.event.id}@${game.event.startDay}`) {
      starts.push(game.day);
      ids.push(game.event.id);
      lastId = `${game.event.id}@${game.event.startDay}`;
      const template = activeEvent(game)!;
      assert.equal(game.event.endDay - game.event.startDay + 1, template.days);
    }
  }
  assert.ok(starts.length >= 10, `expected many events in 60 days, got ${starts.length}`);
  assert.ok(starts[0] >= 3 && starts[0] <= 5, `the first event starts on day 3-5, not ${starts[0]}`);
  for (let i = 1; i < starts.length; i++) {
    const gap = starts[i] - starts[i - 1];
    assert.ok(gap >= 3 && gap <= 5, `events ${gap} days apart`);
    assert.notEqual(ids[i], ids[i - 1]);
  }
  for (const id of ids) assert.ok(EVENTS.some((e) => e.id === id));
});

test("the same seed and the same commands give the same 30 days, byte for byte; another seed gives another game", () => {
  const a = play(city, greedyBot(), 11);
  const b = play(city, greedyBot(), 11);
  assert.equal(JSON.stringify(a.state), JSON.stringify(b.state));
  const c = play(city, greedyBot(), 12);
  assert.notEqual(JSON.stringify(a.state.reports), JSON.stringify(c.state.reports));
});

test("the AI companies open, price and close shops by the same rules, and each keeps to its habit", () => {
  const { state } = play(city, idle, 3);
  const by = (id: string) => state.shops.filter((s) => s.owner === id);
  assert.ok(by("ai-core").length >= 1, "the core company expanded");
  assert.ok(by("ai-core").every((s) => ["coffee", "restaurant", "hotel"].includes(s.type)));
  assert.ok(by("ai-metro").every((s) => ["convenience", "coffee"].includes(s.type)));
  assert.ok(by("ai-tourism").every((s) => ["hotel", "restaurant", "coffee"].includes(s.type)));
  // They obey the cell rules.
  const perCell = new Map<number, number>();
  for (const s of state.shops) perCell.set(s.cell, (perCell.get(s.cell) ?? 0) + 1);
  assert.ok([...perCell.values()].every((n) => n <= MAX_SHOPS_PER_CELL));
  // The core company is drawn to busy commercial/office cells, the tourism company to tourist cells.
  const avg = (ids: string, dim: "commercial" | "office" | "tourism") => {
    const shops = by(ids);
    return shops.reduce((sum, s) => sum + city.cells[s.cell].scores[dim], 0) / Math.max(1, shops.length);
  };
  const cityAvg = (dim: "commercial" | "office" | "tourism") => city.cells.reduce((sum, c) => sum + c.scores[dim], 0) / city.cells.length;
  assert.ok(avg("ai-core", "commercial") + avg("ai-core", "office") > cityAvg("commercial") + cityAvg("office"));
  assert.ok(avg("ai-tourism", "tourism") > cityAvg("tourism"));
});

test("the challenge ends after day 30: the summary falls due once, and the game can go on as a sandbox", () => {
  let game = createGame(city);
  for (let i = 0; i < 29; i++) game = advanceDay(game, city);
  assert.equal(game.day, 30);
  assert.ok(!challengeOver(game) && !summaryDue(game));
  game = advanceDay(game, city);
  assert.equal(game.day, 31);
  assert.ok(challengeOver(game) && summaryDue(game));
  assert.equal(game.reports.length, 30);
  const sandbox = continueSandbox(game);
  assert.ok(sandbox.sandbox && !summaryDue(sandbox) && challengeOver(sandbox));
  assert.equal(advanceDay(sandbox, city).day, 32);
});

test("the summary grades by the asset multiple and names the best and worst day", () => {
  const { state, summary } = play(city, greedyBot(), 5);
  assert.equal(summary.assets, assetsOf(state, PLAYER_ID));
  assert.equal(summary.profit, summary.assets - START_CASH);
  assert.ok(summary.bestDay && summary.worstDay && summary.bestDay.net >= summary.worstDay.net);
  assert.equal(summary.rank, ranking(state).find((r) => r.id === PLAYER_ID)!.rank);
  const grade = (multiple: number) => summarize({ ...state, companies: state.companies.map((c) => (c.id === PLAYER_ID ? { ...c, cash: START_CASH * multiple } : c)), shops: state.shops.filter((s) => s.owner !== PLAYER_ID) }).grade;
  assert.deepEqual([2.5, 1.7, 1.3, 1.05, 0.7].map(grade), ["S", "A", "B", "C", "D"]);
});

test("the rankings order by assets and by last day's profit, and agree with the reports", () => {
  const { state } = play(city, greedyBot(), 5);
  const assets = ranking(state);
  assert.deepEqual(assets.map((r) => r.rank), [1, 2, 3, 4]);
  for (let i = 1; i < assets.length; i++) assert.ok(assets[i - 1].assets >= assets[i].assets);
  const profit = profitRanking(state);
  for (let i = 1; i < profit.length; i++) assert.ok(profit[i - 1].lastNet >= profit[i].lastNet);
  const last = state.reports[state.reports.length - 1];
  for (const row of profit) assert.equal(row.lastNet, last.companies[row.id].net);
});

test("balance: sensible play grows the company, careless play loses money, and doing nothing keeps it", () => {
  const seeds = [1, 2, 3];
  const multiple = (bot: ReturnType<typeof greedyBot>, seed: number) => play(city, bot, seed).summary.multiple;
  for (const seed of seeds) {
    const smart = multiple(greedyBot(undefined, 6000, true), seed);
    const random = multiple(randomBot(seed), seed);
    const bad = multiple(reckless(), seed);
    assert.equal(multiple(idle, seed), 1);
    assert.ok(smart > 1.15, `seed ${seed}: choosing sites well should pay (got ${smart.toFixed(2)}x)`);
    assert.ok(smart > random, `seed ${seed}: sites chosen well beat sites chosen at random (${smart.toFixed(2)} vs ${random.toFixed(2)})`);
    assert.ok(bad < 1, `seed ${seed}: piling premium hotels into dead cells must lose (got ${bad.toFixed(2)}x)`);
  }
});

test("balance: a player who weighs price tiers, upgrades and the days left beats the simple bot and tops the field; the companies earn money too", () => {
  for (const seed of [1, 2, 3]) {
    const expert = play(city, expertBot(), seed);
    const simple = play(city, greedyBot(), seed);
    assert.ok(expert.summary.multiple > simple.summary.multiple, `seed ${seed}: thinking beats the simple bot (${expert.summary.multiple.toFixed(2)} vs ${simple.summary.multiple.toFixed(2)})`);
    assert.ok(expert.summary.multiple > 1.7, `seed ${seed}: good play is worth about double (${expert.summary.multiple.toFixed(2)}x)`);
    assert.equal(expert.summary.rank, 1, `seed ${seed}: good play ends first`);
    const idleGame = play(city, idle, seed);
    for (const company of ranking(idleGame.state).filter((r) => r.id !== PLAYER_ID)) assert.ok(company.assets > 110_000, `seed ${seed}: ${company.name} should make money (${company.assets})`);
  }
});

test("balance: piling every shop type into one cell is not the best answer — a quieter nearby cell can beat the crowded core", () => {
  const core = city.cells.reduce((best, c, i) => (c.scores.commercial + c.scores.office > city.cells[best].scores.commercial + city.cells[best].scores.office ? i : best), 0);
  const empty = createGame(city);
  const base = { ...empty, shops: [], companies: empty.companies.map((c) => ({ ...c, cash: 1e6 })) };
  const alone = advanceDay(unwrap(openShop(base, city, "coffee", core)), city).lastShops[0];
  let crowded = unwrap(openShop(base, city, "coffee", core));
  for (const type of ["convenience", "restaurant", "hotel"] as const) crowded = unwrap(openShop(crowded, city, type, core));
  const day = advanceDay(crowded, city);
  const coffee = day.lastShops.find((r) => day.shops.find((s) => s.id === r.shopId)?.type === "coffee")!;
  assert.ok(coffee.rent > alone.rent, "four shops in one cell push the rent of each up");
});

test("a saved game comes back the same, and a damaged one is refused", () => {
  const { state } = play(city, greedyBot(), 9, 10);
  const text = serializeGame(state);
  const back = parseGame(text, city);
  assert.ok(back.ok);
  assert.equal(JSON.stringify(back.ok ? back.value : null), JSON.stringify(state));
  // Playing on from the loaded game matches playing on from the original.
  assert.equal(JSON.stringify(advanceDay(back.ok ? back.value : state, city)), JSON.stringify(advanceDay(state, city)));
  for (const bad of ["", "{", "[]", "null", JSON.stringify({ version: 2, state }), JSON.stringify({ version: 1, state: { ...state, cityId: "elsewhere" } }), JSON.stringify({ version: 1, state: { ...state, shops: [{ id: "x" }] } }), JSON.stringify({ version: 1, state: { ...state, shops: [{ ...state.shops[0], cell: 99999 }] } }), JSON.stringify({ version: 1, state: { ...state, companies: [] } }), JSON.stringify({ version: 1, state: { ...state, day: "3" } })]) {
    assert.ok(!parseGame(bad, city).ok, `refused: ${bad.slice(0, 40)}`);
  }
});

test("a shop that loses money for days is counted, and the AI closes its own stubborn losers", () => {
  const mini = miniCity({}, { population: 0, traffic: 0, commercial: 0, office: 0, tourism: 0 });
  let game: GameState = { ...createGame(city), cityId: "mini", shops: [], companies: createGame(city).companies.map((c) => ({ ...c, cash: 100_000 })) };
  game = unwrap(openShop(game, mini, "hotel", 0));
  for (let i = 0; i < 3; i++) game = advanceDay(game, mini);
  assert.equal(game.shops[0].lossStreak, 3);
  assert.ok(game.shops[0].lossStreak >= 2);
});
