import { overallScore } from "../engine/city.ts";
import { dailyRent } from "../engine/economy.ts";
import { PLAYER_ID, type City, type GameState, type ShopType } from "../engine/types.ts";

/** The seven ways to colour the hexagons. */
export const HEAT_MODES = ["overall", "population", "traffic", "workplace", "tourism", "rent", "mine"] as const;
export type HeatMode = (typeof HEAT_MODES)[number];

export const HEAT_LABEL: Record<HeatMode, string> = {
  overall: "综合潜力",
  population: "人口",
  traffic: "交通",
  workplace: "办公与商业",
  tourism: "旅游",
  rent: "地租与竞争",
  mine: "我的门店",
};

/** What the legend says at the cold and hot ends of the scale. */
export const HEAT_LEGEND: Record<HeatMode, readonly [string, string]> = {
  overall: ["潜力低", "潜力高"],
  population: ["居住少", "居住密"],
  traffic: ["交通弱", "交通强"],
  workplace: ["办公商业少", "办公商业密"],
  tourism: ["游客少", "游客多"],
  rent: ["低租 · 少竞争", "高租 · 竞争激烈"],
  mine: ["未开店", "已开店"],
};

/** Colour stops of the scale, cold to hot (0..100). */
const STOPS: readonly [number, [number, number, number]][] = [
  [0, [36, 59, 108]],
  [25, [47, 124, 160]],
  [50, [74, 178, 150]],
  [75, [236, 196, 74]],
  [100, [226, 92, 62]],
];

export const SCALE_CSS = `linear-gradient(90deg, ${STOPS.map(([at, [r, g, b]]) => `rgb(${r} ${g} ${b}) ${at}%`).join(", ")})`;

export function scaleColor(value: number): string {
  const v = Math.max(0, Math.min(100, value));
  for (let i = 1; i < STOPS.length; i++) {
    const [hi, high] = STOPS[i];
    if (v <= hi) {
      const [lo, low] = STOPS[i - 1];
      const t = (v - lo) / (hi - lo);
      const c = low.map((x, k) => Math.round(x + (high[k] - x) * t));
      return `rgb(${c[0]}, ${c[1]}, ${c[2]})`;
    }
  }
  return "rgb(226, 92, 62)";
}

export const TYPE_COLOR: Record<ShopType, string> = { coffee: "#b9794a", convenience: "#3aa57b", restaurant: "#d8574b", hotel: "#8d6bd0" };
export const OWNER_COLOR: Record<string, string> = { [PLAYER_ID]: "#f2b84b", "ai-core": "#e5534b", "ai-metro": "#3aa6d8", "ai-tourism": "#b57edc" };

const RENT_REFERENCE = 1200;

/** The cell value 0..100 a mode paints, and the opacity of the cell. */
export function cellHeat(city: City, state: GameState | null, mode: HeatMode, cell: number): { value: number; color: string; alpha: number } {
  const c = city.cells[cell];
  const shops = state ? state.shops.filter((s) => s.cell === cell) : [];
  switch (mode) {
    case "overall": {
      const v = overallScore(c);
      return { value: v, color: scaleColor(v), alpha: 0.6 };
    }
    case "population":
      return { value: c.scores.population, color: scaleColor(c.scores.population), alpha: 0.6 };
    case "traffic":
      return { value: c.scores.traffic, color: scaleColor(c.scores.traffic), alpha: 0.6 };
    case "workplace": {
      const v = Math.round((c.scores.office + c.scores.commercial) / 2);
      return { value: v, color: scaleColor(v), alpha: 0.6 };
    }
    case "tourism":
      return { value: c.scores.tourism, color: scaleColor(c.scores.tourism), alpha: 0.6 };
    case "rent": {
      // The rent a standard shop pays today (with the push from the shops already there) and how crowded the trade area is.
      const rent = Math.min(100, (dailyRent(c.rent, "restaurant", Math.max(1, shops.length + 1)) / RENT_REFERENCE) * 100);
      let crowd = shops.length;
      for (const n of c.neighbors) crowd += state ? state.shops.filter((s) => s.cell === n).length * 0.45 : 0;
      const v = Math.round(Math.min(100, 0.65 * rent + 0.35 * Math.min(100, crowd * 22)));
      return { value: v, color: scaleColor(v), alpha: 0.6 };
    }
    case "mine": {
      const mine = shops.filter((s) => s.owner === PLAYER_ID);
      if (mine.length > 0) return { value: 100, color: TYPE_COLOR[mine[0].type], alpha: 0.78 };
      if (shops.length > 0) return { value: 40, color: "#5b6b86", alpha: 0.5 };
      return { value: 0, color: "#1b2a41", alpha: 0.18 };
    }
  }
}
