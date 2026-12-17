import { buildGameGraph } from "../engine/graph.ts";
import type { GameGraph, GraphPack } from "../engine/types.ts";
import { GUANGZHOU_LIWAN_PACK } from "./guangzhou-liwan.generated.ts";
import { SHANGHAI_BUND_PACK } from "./shanghai-bund.generated.ts";

/** One playable map: its road-graph pack and the words the page uses for it. The game rules per map are in `engine/areas.ts`. */
export interface AreaDef {
  id: string;
  /** The short name on the map picker. */
  label: string;
  /** The place, said in the start panel. */
  place: string;
  /** The first line of the start panel. */
  lead: string;
  pack: GraphPack;
}

/** Shanghai, the first map, stays the default. */
export const DEFAULT_AREA_ID = "shanghai-bund";

export const AREAS: readonly AreaDef[] = [
  {
    id: "shanghai-bund",
    label: "上海外滩",
    place: "外滩—苏州河—人民广场",
    lead: "外滩—苏州河—人民广场，5 分钟对决规则 AI：抢占地标赚脉搏分，用信使抢单送货。",
    pack: SHANGHAI_BUND_PACK,
  },
  {
    id: "guangzhou-liwan",
    label: "广州荔湾",
    place: "沙面—上下九—永庆坊",
    lead: "荔湾沙面—上下九—永庆坊，5 分钟对决规则 AI：抢占地标赚脉搏分，用信使抢单送货。",
    pack: GUANGZHOU_LIWAN_PACK,
  },
];

/** The map with this id, or undefined for an id that is not one of them. */
export function findArea(id: string | null | undefined): AreaDef | undefined {
  return AREAS.find((area) => area.id === id);
}

const graphs = new Map<string, GameGraph>();
/** The game graph of a map, built once. It is read-only: a match never changes it. */
export function graphOf(area: AreaDef): GameGraph {
  let graph = graphs.get(area.id);
  if (!graph) {
    graph = buildGameGraph(area.pack);
    graphs.set(area.id, graph);
  }
  return graph;
}
