import type { ExpressionSpecification, GeoJSONSourceSpecification, LayerSpecification } from "maplibre-gl";
import type { GameGraph, GameState, Side } from "../engine/types.ts";
import { PALETTE } from "../lib/palette.ts";

export const SRC = { edges: "pg-edges", flow: "pg-flow", nodes: "pg-nodes", owned: "pg-owned", overlay: "pg-overlay" } as const;
export const ARROW_IMAGE = "pg-arrow";

type Coordinates = [number, number][];
export type Feature = {
  type: "Feature";
  properties: Record<string, string | number | boolean>;
  geometry: { type: "LineString"; coordinates: Coordinates } | { type: "Point"; coordinates: [number, number] };
};
export type FeatureCollection = { type: "FeatureCollection"; features: Feature[] };

const collection = (features: Feature[]): FeatureCollection => ({ type: "FeatureCollection", features });
const line = (coordinates: Coordinates, properties: Feature["properties"]): Feature => ({ type: "Feature", properties, geometry: { type: "LineString", coordinates } });
const point = (coordinates: [number, number], properties: Feature["properties"]): Feature => ({ type: "Feature", properties, geometry: { type: "Point", coordinates } });

function edgeCoordinates(graph: GameGraph, index: number): Coordinates {
  return graph.edges[index].pts.map((p) => graph.toLngLat(p));
}

/** The road network as the pack gives it: one line per edge with its type. */
export function edgesData(graph: GameGraph): FeatureCollection {
  return collection(graph.edges.map((edge) => line(edgeCoordinates(graph, edge.index), { type: edge.type, river: edge.river ? 1 : 0, name: edge.name })));
}

/** The one-way main roads, each drawn in the direction it is faster in (arrows sit on these lines). */
export function flowData(graph: GameGraph): FeatureCollection {
  return collection(
    graph.edges
      .filter((edge) => edge.flow !== 0)
      .map((edge) => {
        const coordinates = edgeCoordinates(graph, edge.index);
        return line(edge.flow === 1 ? coordinates : [...coordinates].reverse(), { name: edge.name });
      }),
  );
}

export function nodesData(graph: GameGraph): FeatureCollection {
  return collection(graph.nodes.map((node) => point([node.lng, node.lat], { poi: graph.poiAtNode.has(node.index) ? 1 : 0 })));
}

/** The roads each side's zone colours (owner 1 player, 2 AI, 3 both). */
export function ownedData(graph: GameGraph, state: GameState): FeatureCollection {
  const features: Feature[] = [];
  for (const edge of graph.edges) {
    const owner = state.edgeOwner[edge.index];
    if (owner > 0) features.push(line(edgeCoordinates(graph, edge.index), { owner, type: edge.type }));
  }
  return collection(features);
}

export interface OverlayInput {
  routes: { side: Side; coordinates: Coordinates }[];
  preview: Coordinates | null;
  previewBonus: boolean;
  hover: [number, number] | null;
  selected: [number, number] | null;
  links: { coordinates: Coordinates; bonus: "bridge" | "park" }[];
  jams: { side: Side; at: [number, number]; radius: number }[];
}

export const EMPTY_OVERLAY: OverlayInput = { routes: [], preview: null, previewBonus: false, hover: null, selected: null, links: [], jams: [] };

export function overlayData(input: OverlayInput): FeatureCollection {
  const features: Feature[] = [];
  for (const route of input.routes) if (route.coordinates.length >= 2) features.push(line(route.coordinates, { kind: "route", side: route.side }));
  if (input.preview && input.preview.length >= 2) features.push(line(input.preview, { kind: "preview", bonus: input.previewBonus ? 1 : 0 }));
  for (const link of input.links) features.push(line(link.coordinates, { kind: "link", bonus: link.bonus }));
  for (const jam of input.jams) features.push(point(jam.at, { kind: "jam", side: jam.side, r: jam.radius }));
  if (input.hover) features.push(point(input.hover, { kind: "hover" }));
  if (input.selected) features.push(point(input.selected, { kind: "selected" }));
  return collection(features);
}

const sideColor = ["match", ["get", "owner"], 1, PALETTE.player, 2, PALETTE.ai, PALETTE.contested] as unknown as ExpressionSpecification;
const bySide = ["match", ["get", "side"], "player", PALETTE.player, PALETTE.ai] as unknown as ExpressionSpecification;
const zoomWidth = (low: number, high: number) => ["interpolate", ["linear"], ["zoom"], 13.5, low, 17.5, high] as unknown as ExpressionSpecification;
const byType = (bridge: unknown, arterial: unknown, park: unknown, street: unknown) => ["match", ["get", "type"], "bridge", bridge, "arterial", arterial, "park", park, street] as unknown as ExpressionSpecification;

/** Metres to pixels at a zoom for the latitude of the playing area, so a jam circle covers its real radius. */
const metresPerPixel = (zoom: number) => (156543.03392 * Math.cos((31.237 * Math.PI) / 180)) / 2 ** zoom;
const jamRadius = ["interpolate", ["exponential", 2], ["zoom"], 10, ["/", ["get", "r"], metresPerPixel(10)], 20, ["/", ["get", "r"], metresPerPixel(20)]] as unknown as ExpressionSpecification;

export function gameSources(graph: GameGraph): Record<string, GeoJSONSourceSpecification> {
  const empty = collection([]);
  return {
    [SRC.edges]: { type: "geojson", data: edgesData(graph) },
    [SRC.flow]: { type: "geojson", data: flowData(graph) },
    [SRC.nodes]: { type: "geojson", data: nodesData(graph) },
    [SRC.owned]: { type: "geojson", data: empty },
    [SRC.overlay]: { type: "geojson", data: empty },
  };
}

/** The game's layers, drawn over the base map from bottom to top. They need no sprite and no font. */
export function gameLayers(): LayerSpecification[] {
  const layers = [
    { id: "pg-edge-river", type: "line", source: SRC.edges, filter: ["==", ["get", "river"], 1], layout: { "line-cap": "round" }, paint: { "line-color": PALETTE.bridge, "line-opacity": 0.28, "line-width": zoomWidth(7, 15), "line-blur": 3 } },
    { id: "pg-edge", type: "line", source: SRC.edges, layout: { "line-cap": "round", "line-join": "round" }, paint: { "line-color": byType(PALETTE.bridge, PALETTE.arterial, PALETTE.park, PALETTE.street), "line-opacity": byType(1, 0.95, 0.95, 0.85), "line-width": ["interpolate", ["linear"], ["zoom"], 13.5, byType(2.6, 2, 1.5, 1.2), 17.5, byType(7, 5, 3.4, 3)] } },
    { id: "pg-owned-glow", type: "line", source: SRC.owned, layout: { "line-cap": "round", "line-join": "round" }, paint: { "line-color": sideColor, "line-opacity": 0.35, "line-width": zoomWidth(8, 20), "line-blur": 6 } },
    { id: "pg-owned", type: "line", source: SRC.owned, layout: { "line-cap": "round", "line-join": "round" }, paint: { "line-color": sideColor, "line-opacity": 0.95, "line-width": zoomWidth(1.8, 4.6) } },
    { id: "pg-flow", type: "symbol", source: SRC.flow, minzoom: 14.5, layout: { "symbol-placement": "line", "symbol-spacing": 70, "icon-image": ARROW_IMAGE, "icon-size": 0.55, "icon-allow-overlap": true, "icon-ignore-placement": true, "icon-rotation-alignment": "map" }, paint: { "icon-opacity": 0.85 } },
    { id: "pg-node", type: "circle", source: SRC.nodes, minzoom: 13.9, paint: { "circle-radius": ["interpolate", ["linear"], ["zoom"], 13.9, 1.3, 17.5, 3.4], "circle-color": PALETTE.node, "circle-opacity": 0.85 } },
    { id: "pg-jam-fill", type: "circle", source: SRC.overlay, filter: ["==", ["get", "kind"], "jam"], paint: { "circle-radius": jamRadius, "circle-color": bySide, "circle-opacity": 0.1, "circle-stroke-color": bySide, "circle-stroke-width": 1.6, "circle-stroke-opacity": 0.8 } },
    { id: "pg-link", type: "line", source: SRC.overlay, filter: ["==", ["get", "kind"], "link"], layout: { "line-cap": "round" }, paint: { "line-color": PALETTE.gold, "line-opacity": 0.55, "line-width": 1.6, "line-dasharray": [1, 3] } },
    { id: "pg-route-glow", type: "line", source: SRC.overlay, filter: ["==", ["get", "kind"], "route"], layout: { "line-cap": "round", "line-join": "round" }, paint: { "line-color": bySide, "line-opacity": 0.3, "line-width": zoomWidth(7, 14), "line-blur": 4 } },
    { id: "pg-route", type: "line", source: SRC.overlay, filter: ["==", ["get", "kind"], "route"], layout: { "line-cap": "round", "line-join": "round" }, paint: { "line-color": bySide, "line-width": zoomWidth(2, 4), "line-dasharray": [2, 1.4] } },
    { id: "pg-preview-glow", type: "line", source: SRC.overlay, filter: ["==", ["get", "kind"], "preview"], layout: { "line-cap": "round", "line-join": "round" }, paint: { "line-color": ["case", ["==", ["get", "bonus"], 1], PALETTE.gold, "#ffffff"], "line-opacity": 0.28, "line-width": zoomWidth(7, 14), "line-blur": 4 } },
    { id: "pg-preview", type: "line", source: SRC.overlay, filter: ["==", ["get", "kind"], "preview"], layout: { "line-cap": "round", "line-join": "round" }, paint: { "line-color": ["case", ["==", ["get", "bonus"], 1], PALETTE.gold, "#ffffff"], "line-width": zoomWidth(2, 4.4), "line-dasharray": [1, 1.6] } },
    { id: "pg-hover", type: "circle", source: SRC.overlay, filter: ["==", ["get", "kind"], "hover"], paint: { "circle-radius": 9, "circle-color": "#ffffff", "circle-opacity": 0.18, "circle-stroke-color": "#ffffff", "circle-stroke-width": 2 } },
    { id: "pg-selected", type: "circle", source: SRC.overlay, filter: ["==", ["get", "kind"], "selected"], paint: { "circle-radius": 20, "circle-color": PALETTE.player, "circle-opacity": 0.06, "circle-stroke-color": PALETTE.player, "circle-stroke-width": 1.5, "circle-stroke-opacity": 0.8 } },
  ];
  return layers as unknown as LayerSpecification[];
}

/** The little arrow on one-way main roads, drawn here so the page needs no sprite sheet. */
export function arrowImage(): { width: number; height: number; data: Uint8ClampedArray } {
  const size = 24;
  const canvas = document.createElement("canvas");
  canvas.width = size;
  canvas.height = size;
  const context = canvas.getContext("2d");
  if (!context) throw new Error("no 2d canvas for the road arrows");
  context.fillStyle = PALETTE.gold;
  context.beginPath();
  context.moveTo(5, 4);
  context.lineTo(20, 12);
  context.lineTo(5, 20);
  context.lineTo(9, 12);
  context.closePath();
  context.fill();
  const image = context.getImageData(0, 0, size, size);
  return { width: size, height: size, data: image.data };
}
