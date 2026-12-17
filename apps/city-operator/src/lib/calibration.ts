import { projectShop } from "../engine/economy.ts";
import { TYPES } from "../engine/params.ts";
import { SHOP_TYPES, type City, type Shop } from "../engine/types.ts";

/** How many of a city's best sites per type the calibration looks at. */
export const TOP_SITES = 10;

/**
 * The calibration measure of a city: the daily return of its best sites, on an empty map and a typical day. For each
 * type, the mean projected daily profit of the `TOP_SITES` best cells divided by the build price; the mean of the
 * four types. It says how much a good choice of site is worth in this city, which is what the 30-day challenge is
 * about. Two cities with the same measure give a player the same reward for the same quality of choice.
 */
export function topSiteReturn(city: City): number {
  let sum = 0;
  for (const type of SHOP_TYPES) {
    const nets = city.cells.map((_, cell) => {
      const shop: Shop = { id: "probe", owner: "player", type, cell, level: 1, price: "standard", openedDay: 1, invested: TYPES[type].buildCost, lossStreak: 0 };
      return projectShop(city, [], shop).net;
    });
    nets.sort((a, b) => b - a);
    const top = nets.slice(0, TOP_SITES);
    sum += top.reduce((a, b) => a + b, 0) / top.length / TYPES[type].buildCost;
  }
  return sum / SHOP_TYPES.length;
}
