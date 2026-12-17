import assert from "node:assert/strict";
import { test } from "node:test";
import { cellAppeal } from "./city.ts";
import {
  TYPICAL_DAY,
  dailyMaintenance,
  dailyRent,
  hqRate,
  ownerCounts,
  paybackDays,
  projectShop,
  settleDay,
  settleType,
  shopCapacity,
  tierAttraction,
  cellShopCounts,
  type DayConditions,
} from "./economy.ts";
import { eventById, eventMultiplier } from "./events.ts";
import { HQ_FREE_SHOPS, HQ_RATE_CAP, HQ_RATE_PER_SHOP, LEVELS, NEIGHBOR_WEIGHT, RENT_PUSH_PER_SHOP, TIERS, TYPES, typicalDayMultiplier } from "./params.ts";
import { DIMENSIONS, SHOP_TYPES } from "./types.ts";
import { miniCity, shop } from "./testing.ts";

const WEEKDAY: DayConditions = { dayMultiplier: (t) => TYPES[t].weekday, eventMultiplier: () => 1 };
const WEEKEND: DayConditions = { dayMultiplier: (t) => TYPES[t].weekend, eventMultiplier: () => 1 };

test("the four types have the specified build costs and weights", () => {
  assert.deepEqual(
    SHOP_TYPES.map((t) => TYPES[t].buildCost),
    [18_000, 25_000, 45_000, 85_000],
  );
  assert.deepEqual(TYPES.coffee.weights, { office: 0.45, traffic: 0.3, commercial: 0.25 });
  assert.deepEqual(TYPES.convenience.weights, { traffic: 0.45, population: 0.4, office: 0.15 });
  assert.deepEqual(TYPES.restaurant.weights, { population: 0.35, commercial: 0.35, office: 0.2, tourism: 0.1 });
  assert.deepEqual(TYPES.hotel.weights, { tourism: 0.5, traffic: 0.3, commercial: 0.2 });
  for (const t of SHOP_TYPES) assert.equal(Math.round(Object.values(TYPES[t].weights).reduce((a, b) => a + b, 0) * 1000) / 1000, 1, `${t} weights sum to 1`);
});

test("a cell's appeal for a type is the weighted score, and picks out the dimension that type cares about", () => {
  const city = miniCity({ 0: { office: 100, traffic: 100, commercial: 100, population: 0, tourism: 0 } });
  assert.equal(cellAppeal(city.cells[0], "coffee"), 1); // 0.45 + 0.30 + 0.25
  assert.equal(cellAppeal(city.cells[0], "convenience"), 0.45 + 0.15); // traffic + office, no population
  assert.equal(cellAppeal(city.cells[0], "hotel"), 0.3 + 0.2); // traffic + commercial, no tourism
  assert.equal(city.appeal.coffee[0], 1);
  const tourist = miniCity({ 0: { tourism: 100, traffic: 0, commercial: 0, office: 0, population: 0 } });
  assert.ok(cellAppeal(tourist.cells[0], "hotel") > cellAppeal(tourist.cells[0], "coffee"));
  assert.equal(cellAppeal(tourist.cells[0], "coffee"), 0);
});

test("a shop whose cell is empty of demand earns nothing from it, and a better cell earns more", () => {
  const city = miniCity({ 7: { office: 90, traffic: 90, commercial: 90 } }, { population: 0, traffic: 0, commercial: 0, office: 0, tourism: 0 });
  const poor = projectShop(city, [], shop({ id: "a", cell: 0, type: "coffee" }));
  const rich = projectShop(city, [], shop({ id: "b", cell: 7, type: "coffee" }));
  assert.equal(poor.served, 0);
  assert.ok(rich.served > 0 && rich.revenue > poor.revenue);
});

test("same-type shops in one trade area share the demand: two equal shops split it evenly and each gets less than a lone shop", () => {
  const city = miniCity();
  const alone = settleDay(city, [shop({ id: "a", cell: 0, type: "coffee" })], WEEKDAY)[0];
  const [a, b] = settleDay(city, [shop({ id: "a", cell: 0, type: "coffee" }), shop({ id: "b", cell: 0, type: "coffee", owner: "rival" })], WEEKDAY);
  assert.equal(a.demand, b.demand);
  assert.ok(a.demand < alone.demand, "sharing lowers each shop's demand");
  assert.ok(a.demand + b.demand > alone.demand, "two shops together still draw more than one");
});

test("a competitor in a neighbouring cell takes part of the demand with weight 0.45, less than one in the same cell", () => {
  const city = miniCity();
  const me = shop({ id: "me", cell: 0, type: "coffee" });
  const same = settleDay(city, [me, shop({ id: "r", cell: 0, type: "coffee", owner: "rival" })], WEEKDAY)[0];
  const next = settleDay(city, [me, shop({ id: "r", cell: 1, type: "coffee", owner: "rival" })], WEEKDAY)[0];
  const alone = settleDay(city, [me], WEEKDAY)[0];
  assert.equal(NEIGHBOR_WEIGHT, 0.45);
  assert.ok(next.demand < alone.demand, "a neighbour competes");
  assert.ok(next.demand > same.demand, "but less than a rival in the same cell");
});

test("the road does not split the market: a competitor two cells away does not matter", () => {
  const city = miniCity();
  // Cell 1 and cell 4 are on opposite sides of cell 0 and not neighbours of each other.
  assert.ok(!city.cells[1].neighbors.includes(4));
  const a = shop({ id: "a", cell: 1, type: "coffee" });
  const alone = settleDay(city, [a], WEEKDAY)[0];
  const far = settleDay(city, [a, shop({ id: "r", cell: 4, type: "coffee", owner: "rival" })], WEEKDAY)[0];
  // The two trade areas overlap only through cell 0 (a shared neighbour), so the loss is small but present.
  assert.ok(far.demand < alone.demand);
  const isolated = settleDay(city, [a, shop({ id: "r", cell: 7, type: "coffee", owner: "rival" })], WEEKDAY)[0];
  assert.equal(isolated.demand, alone.demand);
});

test("different types never compete with each other", () => {
  const city = miniCity();
  const alone = settleDay(city, [shop({ id: "a", cell: 0, type: "coffee" })], WEEKDAY)[0];
  const mixed = settleDay(city, [shop({ id: "a", cell: 0, type: "coffee" }), shop({ id: "b", cell: 0, type: "restaurant", owner: "rival" })], WEEKDAY)[0];
  assert.equal(alone.demand, mixed.demand);
});

test("a shop never serves more than its capacity, and an upgrade raises it", () => {
  const city = miniCity({ 0: { office: 100, traffic: 100, commercial: 100, population: 100, tourism: 100 } });
  const crowd = { ...city, appeal: city.appeal };
  // Make the demand huge by using a very busy day multiplier.
  const busy: DayConditions = { dayMultiplier: () => 50, eventMultiplier: () => 1 };
  const l1 = settleDay(crowd, [shop({ id: "a", cell: 0, type: "coffee", level: 1 })], busy)[0];
  const l3 = settleDay(crowd, [shop({ id: "a", cell: 0, type: "coffee", level: 3 })], busy)[0];
  assert.equal(l1.served, shopCapacity("coffee", 1));
  assert.equal(l3.served, Math.min(shopCapacity("coffee", 3), TYPES.coffee.cellCapacity));
  assert.ok(l3.served > l1.served);
});

test("the shops of one cell together serve at most the cell capacity", () => {
  const city = miniCity({ 0: { office: 100, traffic: 100, commercial: 100, population: 100, tourism: 100 } });
  const busy: DayConditions = { dayMultiplier: () => 80, eventMultiplier: () => 1 };
  const shops = [1, 2, 3, 4].map((i) => shop({ id: `s${i}`, cell: 0, type: "coffee", level: 3, owner: i % 2 ? "player" : "rival" }));
  const results = settleDay(city, shops, busy);
  const total = results.reduce((sum, r) => sum + r.served, 0);
  assert.ok(total <= TYPES.coffee.cellCapacity + shops.length / 2, `${total} within cell capacity`);
  assert.ok(total >= TYPES.coffee.cellCapacity - shops.length);
});

test("rent rises with every other shop trading in the cell, and the push is on all of them", () => {
  assert.equal(dailyRent(1000, "coffee", 1), Math.round(1000 * TYPES.coffee.rentFactor));
  assert.equal(dailyRent(1000, "coffee", 3), Math.round(1000 * TYPES.coffee.rentFactor * (1 + 2 * RENT_PUSH_PER_SHOP)));
  const city = miniCity();
  const me = shop({ id: "me", cell: 0, type: "coffee" });
  const one = settleDay(city, [me], WEEKDAY)[0];
  const two = settleDay(city, [me, shop({ id: "x", cell: 0, type: "convenience", owner: "rival" })], WEEKDAY)[0];
  assert.ok(two.rent > one.rent, "an unrelated shop in the same cell still pushes the rent up");
  // The push is why a second-best cell can beat a crowded core: the same shop pays less where it is alone.
  const crowded = settleDay(city, [me, shop({ id: "y", cell: 0, type: "restaurant", owner: "rival" }), shop({ id: "z", cell: 0, type: "hotel", owner: "rival" })], WEEKDAY)[0];
  assert.ok(crowded.rent > two.rent);
});

test("head-office fee: free up to three shops, then a rising rate on revenue, capped", () => {
  assert.equal(HQ_FREE_SHOPS, 3);
  assert.equal(hqRate(1), 0);
  assert.equal(hqRate(3), 0);
  assert.equal(hqRate(4), HQ_RATE_PER_SHOP);
  assert.ok(hqRate(8) > hqRate(5));
  assert.equal(hqRate(500), HQ_RATE_CAP);
  const city = miniCity({ 7: { office: 90, traffic: 90, commercial: 90 } });
  const mk = (n: number) => Array.from({ length: n }, (_, i) => shop({ id: `p${i}`, cell: i === 0 ? 7 : 1 + ((i - 1) % 6), type: i === 0 ? "coffee" : "convenience" }));
  const few = settleDay(city, mk(3), WEEKDAY)[0];
  const many = settleDay(city, mk(6), WEEKDAY)[0];
  assert.equal(few.hq, 0);
  assert.equal(many.hq, Math.round(many.revenue * hqRate(6)));
  assert.ok(many.hq > 0);
});

test("price tiers: budget lowers the ticket and draws more, premium raises the ticket and draws less", () => {
  assert.deepEqual(TIERS.budget, { label: "平价", ticket: 0.85, attraction: 1.3 });
  assert.deepEqual(TIERS.premium, { label: "精品", ticket: 1.25, attraction: 0.78 });
  assert.equal(TIERS.standard.ticket, 1);
  const city = miniCity({ 0: { commercial: 10, office: 10 } });
  const run = (price: "budget" | "standard" | "premium") => projectShop(city, [shop({ id: "rival", cell: 1, type: "coffee", owner: "rival" })], shop({ id: "me", cell: 0, type: "coffee", price }));
  const budget = run("budget");
  const standard = run("standard");
  const premium = run("premium");
  assert.ok(budget.demand > standard.demand && standard.demand > premium.demand);
  assert.ok(Math.round(budget.revenue / budget.served) < Math.round(standard.revenue / standard.served));
  assert.ok(Math.round(premium.revenue / premium.served) > Math.round(standard.revenue / standard.served));
});

test("in a commercial or office area the premium penalty is halved", () => {
  const plain = tierAttraction("premium", { commercial: 20, office: 20 });
  const busy = tierAttraction("premium", { commercial: 80, office: 70 });
  assert.equal(plain, 0.78);
  assert.equal(busy, 1 - (1 - 0.78) / 2);
  assert.equal(tierAttraction("budget", { commercial: 80, office: 80 }), 1.3);
});

test("levels raise capacity, attraction and the daily upkeep", () => {
  assert.ok(LEVELS[1].capacity > LEVELS[0].capacity && LEVELS[2].capacity > LEVELS[1].capacity);
  assert.ok(LEVELS[2].attraction > LEVELS[0].attraction);
  assert.ok(dailyMaintenance("coffee", 3) > dailyMaintenance("coffee", 2) && dailyMaintenance("coffee", 2) > dailyMaintenance("coffee", 1));
  const city = miniCity();
  const l1 = projectShop(city, [], shop({ id: "a", cell: 0, type: "restaurant", level: 1 }));
  const l3 = projectShop(city, [], shop({ id: "a", cell: 0, type: "restaurant", level: 3 }));
  assert.ok(l3.labor > l1.labor && l3.maintenance > l1.maintenance);
});

test("weekends lift restaurants and hotels and lower coffee; the typical day is the five-to-two blend", () => {
  const city = miniCity();
  const day = (cond: DayConditions, type: "coffee" | "restaurant") => settleDay(city, [shop({ id: "a", cell: 0, type })], cond)[0].demand;
  assert.ok(day(WEEKEND, "restaurant") > day(WEEKDAY, "restaurant"));
  assert.ok(day(WEEKDAY, "coffee") > day(WEEKEND, "coffee"));
  assert.equal(typicalDayMultiplier("coffee"), (5 * TYPES.coffee.weekday + 2 * TYPES.coffee.weekend) / 7);
  const typical = settleDay(city, [shop({ id: "a", cell: 0, type: "coffee" })], TYPICAL_DAY)[0].demand;
  assert.ok(typical < day(WEEKDAY, "coffee") && typical > day(WEEKEND, "coffee"));
});

test("an event multiplies the demand of the types and places it names, and only those", () => {
  const city = miniCity();
  const rain = eventById("rain")!;
  assert.equal(eventMultiplier(rain, city, "convenience", 0), 1.25);
  assert.equal(eventMultiplier(rain, city, "coffee", 0), 0.85);
  assert.equal(eventMultiplier(null, city, "coffee", 0), 1);
  const metro = eventById("metro-limit")!;
  const quiet = miniCity({ 0: { traffic: 40 } });
  assert.equal(eventMultiplier(metro, quiet, "coffee", 0), 1);
  assert.equal(eventMultiplier(metro, miniCity({ 0: { traffic: 90 } }), "coffee", 0), 0.7);
  // The expo only touches the Bund and Lujiazui districts: the test district is untouched.
  assert.equal(eventMultiplier(eventById("expo")!, city, "hotel", 0), 1);
  const cond: DayConditions = { dayMultiplier: () => 1, eventMultiplier: (t, c) => eventMultiplier(rain, city, t, c) };
  const wet = settleDay(city, [shop({ id: "a", cell: 0, type: "convenience" })], cond)[0];
  const dry = settleDay(city, [shop({ id: "a", cell: 0, type: "convenience" })], { dayMultiplier: () => 1, eventMultiplier: () => 1 })[0];
  assert.ok(wet.demand > dry.demand);
});

test("the books balance: net is revenue less every cost, and nothing is negative but the net", () => {
  const city = miniCity();
  const r = projectShop(city, [], shop({ id: "a", cell: 0, type: "restaurant" }));
  assert.equal(r.net, r.revenue - r.cogs - r.labor - r.rent - r.maintenance - r.hq);
  for (const key of ["demand", "served", "revenue", "cogs", "labor", "rent", "maintenance", "hq"] as const) assert.ok(r[key] >= 0, key);
  assert.equal(r.cogs, Math.round(r.revenue * TYPES.restaurant.cogsRate));
});

test("the settlement is deterministic and does not depend on the order of the shop list", () => {
  const city = miniCity();
  const shops = [shop({ id: "a", cell: 0, type: "coffee" }), shop({ id: "b", cell: 1, type: "coffee", owner: "rival" }), shop({ id: "c", cell: 2, type: "coffee" })];
  const first = settleDay(city, shops, WEEKDAY);
  const again = settleDay(city, shops, WEEKDAY);
  assert.deepEqual(first, again);
  const reversed = settleDay(city, [...shops].reverse(), WEEKDAY);
  for (const r of first) assert.deepEqual(reversed.find((x) => x.shopId === r.shopId), r);
});

test("settleType matches settleDay for one type, and paybackDays says when a loss never pays back", () => {
  const city = miniCity();
  const shops = [shop({ id: "a", cell: 0, type: "coffee" })];
  const direct = settleType(city, "coffee", shops, WEEKDAY, { cells: cellShopCounts(city, shops), owners: ownerCounts(shops) });
  assert.deepEqual(direct, settleDay(city, shops, WEEKDAY));
  assert.equal(paybackDays(18_000, 1_000), 18);
  assert.equal(paybackDays(18_000, 1_001), 18);
  assert.equal(paybackDays(18_000, -5), null);
  assert.equal(paybackDays(18_000, 0), null);
});

test("every dimension is used by some type, so no score is idle", () => {
  for (const dim of DIMENSIONS) assert.ok(SHOP_TYPES.some((t) => (TYPES[t].weights[dim] ?? 0) > 0), dim);
});
