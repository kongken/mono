import assert from "node:assert/strict";
import { test } from "node:test";
import { CITIES, cityEntry, loadCity } from "../data/cities.ts";
import { expertBot, greedyBot, idle, play, randomBot, reckless } from "./bots.ts";
import { advanceDay, continueSandbox, createGame, ranking, summarize, summaryDue } from "./game.ts";
import { parseGame, serializeGame } from "./save.ts";
import { PLAYER_ID } from "./types.ts";

/** Playing each city through: a site chosen, 30 days traded to the summary, the game saved and taken up again. */

for (const entry of CITIES) {
  const city = loadCity(entry);

  test(`${entry.id}: a game starts with 100,000, three companies and none of the player's shops, and is the city's own`, () => {
    const game = createGame(city);
    assert.equal(game.cityId, entry.id);
    assert.equal(game.companies.length, 4);
    assert.equal(game.companies.find((c) => c.id === PLAYER_ID)!.cash, 100_000);
    assert.ok(game.shops.every((s) => s.owner !== PLAYER_ID));
    assert.ok(game.shops.every((s) => s.cell >= 0 && s.cell < city.cells.length));
  });

  test(`${entry.id}: 30 days from choosing a site to the summary, then the sandbox goes on`, () => {
    const { state, summary } = play(city, greedyBot(undefined, 6000, true), 3);
    assert.equal(state.day, 31);
    assert.equal(state.reports.length, 30);
    assert.ok(summaryDue(state));
    assert.ok(state.shops.some((s) => s.owner === PLAYER_ID), "the player opened a shop");
    assert.equal(summary.companies, 4);
    assert.ok(summary.rank >= 1 && summary.rank <= 4);
    assert.equal(summary.assets, ranking(state).find((r) => r.id === PLAYER_ID)!.assets);
    const sandbox = continueSandbox(state);
    assert.ok(!summaryDue(sandbox));
    assert.equal(advanceDay(sandbox, city).day, 32);
    assert.equal(summarize(state).assets, summary.assets);
  });

  test(`${entry.id}: leaving in the middle and coming back gives the same game: a saved game read back plays on identically`, () => {
    const { state: half } = play(city, greedyBot(), 5, 12);
    const text = serializeGame(half);
    const back = parseGame(text, city);
    assert.ok(back.ok, back.ok ? "" : back.error);
    const restored = back.ok ? back.value : half;
    assert.equal(JSON.stringify(restored), JSON.stringify(half));
    let a = half;
    let b = restored;
    for (let i = 0; i < 18; i++) {
      a = advanceDay(a, city);
      b = advanceDay(b, city);
    }
    assert.equal(JSON.stringify(a), JSON.stringify(b));
    assert.equal(a.day, 31);
    for (const other of CITIES.filter((c) => c.id !== entry.id)) assert.ok(!parseGame(text, loadCity(other)).ok, `${other.id} refuses the save of ${entry.id}`);
  });

  test(`${entry.id}: the same seed and commands give the same 30 days, byte for byte`, () => {
    const a = play(city, greedyBot(), 11);
    const b = play(city, greedyBot(), 11);
    assert.equal(JSON.stringify(a.state), JSON.stringify(b.state));
  });
}

test("Hangzhou balance: good sites pay, careless play loses, and doing nothing keeps the money", () => {
  const city = loadCity(cityEntry("hangzhou-hubin-wulin")!);
  for (const seed of [1, 2, 3]) {
    const smart = play(city, greedyBot(undefined, 6000, true), seed).summary.multiple;
    const random = play(city, randomBot(seed), seed).summary.multiple;
    const bad = play(city, reckless(), seed).summary.multiple;
    assert.equal(play(city, idle, seed).summary.multiple, 1);
    assert.ok(smart > 1.1, `seed ${seed}: choosing sites well should pay (${smart.toFixed(2)}x)`);
    assert.ok(smart > random, `seed ${seed}: well-chosen sites beat random ones (${smart.toFixed(2)} vs ${random.toFixed(2)})`);
    assert.ok(bad < 1, `seed ${seed}: premium hotels in dead cells must lose (${bad.toFixed(2)}x)`);
  }
});

test("Hangzhou balance: weighing tiers, upgrades and the days left beats the simple bot and tops the field; the companies earn money too", () => {
  const city = loadCity(cityEntry("hangzhou-hubin-wulin")!);
  for (const seed of [1, 2, 3]) {
    const expert = play(city, expertBot(), seed);
    const simple = play(city, greedyBot(), seed);
    assert.ok(expert.summary.multiple > simple.summary.multiple, `seed ${seed}: thinking beats the simple bot (${expert.summary.multiple.toFixed(2)} vs ${simple.summary.multiple.toFixed(2)})`);
    assert.ok(expert.summary.multiple > 1.3, `seed ${seed}: good play is worth a third more (${expert.summary.multiple.toFixed(2)}x)`);
    assert.equal(expert.summary.rank, 1, `seed ${seed}: good play ends first`);
    const idleGame = play(city, idle, seed);
    for (const company of ranking(idleGame.state).filter((r) => r.id !== PLAYER_ID)) assert.ok(company.assets > 100_000, `seed ${seed}: ${company.name} should make money (${company.assets})`);
  }
});
