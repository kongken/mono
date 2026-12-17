import type { AreaRules, GraphPack } from "./types.ts";

/**
 * The rules that belong to each map. The road data (`src/data/*.generated.ts`) says where things are; this says who
 * starts where and how the water bridge bonus works on that map. Starts are chosen with the balance runs in
 * docs/pulsegrid/spec.md: with the rule AI on both sides the split should give neither side much more than 55 %.
 */
export const AREA_RULES: Record<string, AreaRules> = {
  // Player in the north-west (People's Square, East Nanjing Road), AI in the south (Yuyuan, Dashijie).
  "shanghai-bund": {
    id: "shanghai-bund",
    starts: {
      player: { courier: "hub-peoples-square", patrol: "hub-nanjing-east" },
      ai: { courier: "hub-yuyuan", patrol: "hub-dashijie" },
    },
    waterBridge: "苏州河桥梁",
    crossing: "banks",
  },
  // Player in the west (Huangsha, Changshou Road), AI in the east (Cultural Park, Hualin Temple). Chosen from the
  // start search (all 360 hub assignments, then 100+ match runs) in docs/pulsegrid/spec.md; the river runs between them as far as the routes go.
  "guangzhou-liwan": {
    id: "guangzhou-liwan",
    starts: {
      player: { courier: "hub-huangsha", patrol: "hub-changshou" },
      ai: { courier: "hub-hualin", patrol: "hub-wenhua" },
    },
    waterBridge: "荔湾水系桥梁",
    crossing: "route",
  },
};

export function rulesFor(pack: GraphPack): AreaRules {
  const rules = AREA_RULES[pack.meta.area.id];
  if (!rules) throw new Error(`no game rules for area ${pack.meta.area.id}`);
  return rules;
}
