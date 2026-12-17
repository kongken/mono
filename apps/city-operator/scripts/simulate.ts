// Plays the 30-day challenge with scripted players and prints what happened, to look at the balance of the economy.
//   npm run simulate -w @kongken/city-operator
import { expertBot, greedyBot, idle, play, randomBot, reckless } from "../src/engine/bots.ts";
import { decodeCity } from "../src/engine/city.ts";
import { ranking } from "../src/engine/game.ts";
import { SHANGHAI_PACK } from "../src/data/shanghai-core.generated.ts";

const city = decodeCity(SHANGHAI_PACK);
const yen = (v: number) => Math.round(v).toLocaleString("en-US");

const bots = {
  "idle (does nothing)": idle,
  "greedy, all types": greedyBot(),
  "greedy, coffee only": greedyBot(["coffee"]),
  "greedy, convenience only": greedyBot(["convenience"]),
  "greedy, restaurant only": greedyBot(["restaurant"]),
  "greedy, hotel only": greedyBot(["hotel"]),
  "greedy + upgrades": greedyBot(undefined, 6000, true),
  "expert (tiers, upgrades, horizon value)": expertBot(),
  "random sites": randomBot(),
  "reckless hotels": reckless(),
};

const seeds = [20260101, 42, 7];
for (const [name, bot] of Object.entries(bots)) {
  const lines: string[] = [];
  for (const seed of seeds) {
    const { state, summary } = play(city, bot, seed);
    const rows = ranking(state);
    lines.push(`  seed ${seed}: assets ${yen(summary.assets)} (${summary.multiple.toFixed(2)}x) grade ${summary.grade} rank ${summary.rank}/${summary.companies}, shops ${summary.shops}; field: ${rows.map((r) => `${r.name} ${yen(r.assets)}`).join(" | ")}`);
  }
  console.log(`${name}\n${lines.join("\n")}`);
}
