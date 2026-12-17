import { LOAD_TIMEOUT_MS } from "@kongken/map-core/errors";
import { Map as GlMap, Marker, setWorkerUrl, type StyleSpecification } from "maplibre-gl";
// MapLibre looks for its worker next to its own chunk, which a bundler does not produce; emit it as a same-origin asset and say where it is.
import workerUrl from "maplibre-gl/dist/maplibre-gl-worker.mjs?url";
import { SIDE_OWNER } from "../engine/constants.ts";
import type { Game } from "../engine/game.ts";
import { intentVisible, orderPreview } from "../engine/sim.ts";
import type { GameGraph, GameState, Order, Side, Unit } from "../engine/types.ts";
import { KIND_LABEL, UNIT_LABEL } from "../lib/hud.ts";
import { LoadTracker, PROBLEMS, type Problem } from "../lib/loadState.ts";
import { pickNode, unitRouteLine, type ScreenNode } from "../lib/route.ts";
import { buildTacticalStyle } from "../lib/tacticalStyle.ts";
import { ARROW_IMAGE, arrowImage, EMPTY_OVERLAY, gameLayers, gameSources, overlayData, ownedData, SRC, type FeatureCollection, type OverlayInput } from "./layers.ts";

setWorkerUrl(workerUrl);

/** The zoom range of the board and the longest view of it. */
export const MIN_ZOOM = 13.5;
export const MAX_ZOOM = 17.5;
/** How far from a click (in pixels) a junction still counts as hit; a fingertip is wider than a pointer. */
const HIT_MOUSE = 28;
const HIT_TOUCH = 44;
/** Landmark names appear from this zoom on. */
const LABEL_ZOOM = 14.2;

export interface BattlefieldEvents {
  /** The base map is in (or has been given up on) and the match may start. */
  onReady(): void;
  onProblem(problem: Problem): void;
  /** A problem that went away by itself (the tiles came after all). */
  onCleared(kind: Problem["kind"]): void;
  onNode(node: number): void;
  onHover(node: number | null): void;
  onPoi(poi: number): void;
  onUnit(unitId: string): void;
}

/** What the page asks the board to show on top of the match. */
export interface BoardView {
  selected: string | null;
  /** The line of the route that would be taken, and whether it earns a bonus. */
  preview: { line: [number, number][]; bonus: boolean } | null;
  hover: number | null;
}

/** The standard style's JSON, fetched once per address; a failed fetch is forgotten so a retry asks again. */
let baseStyle: { url: string; promise: Promise<StyleSpecification> } | null = null;
function loadBaseStyle(url: string): Promise<StyleSpecification> {
  if (baseStyle?.url !== url) {
    const promise = fetch(url, { credentials: "omit" })
      .then((response) => {
        if (!response.ok) throw new Error(`style request failed (${response.status})`);
        return response.json() as Promise<StyleSpecification>;
      })
      .catch((error) => {
        baseStyle = null;
        throw error;
      });
    baseStyle = { url, promise };
  }
  return baseStyle.promise;
}

function element<K extends keyof HTMLElementTagNameMap>(tag: K, className: string, text?: string): HTMLElementTagNameMap[K] {
  const node = document.createElement(tag);
  node.className = className;
  if (text !== undefined) node.textContent = text;
  return node;
}

const OWNER_NAME = ["neutral", "player", "ai"] as const;
const lerp = (a: number, b: number, t: number) => a + (b - a) * t;

interface PoiMarker {
  marker: Marker;
  button: HTMLButtonElement;
  signature: string;
}

interface UnitMarker {
  marker: Marker;
  button: HTMLButtonElement;
  signature: string;
}

/**
 * The board: the MapLibre map, the road network drawn over it, and the markers of landmarks, units and orders. It
 * only draws; the match lives in `Game`, which the page advances and hands to `render` every frame.
 */
export class Battlefield {
  readonly map: GlMap;
  private readonly tracker = new LoadTracker();
  private token = 0;
  private slowTimer: ReturnType<typeof setTimeout> | undefined;
  private readyFired = false;
  private pois: PoiMarker[] = [];
  private units = new Map<string, UnitMarker>();
  private orders = new Map<string, Marker>();
  private nextOrderMarker: Marker | null = null;
  private zoneKey = "";
  private overlayKey = "";
  private lastState: GameState | null = null;
  private fine = true;

  constructor(
    container: HTMLElement,
    private readonly styleUrl: string,
    private readonly graph: GameGraph,
    private readonly events: BattlefieldEvents,
  ) {
    const bbox = graph.pack.meta.area.bbox;
    this.map = new GlMap({
      container,
      // The style is applied once it has been fetched and derived (load); until then the page's own dark ground shows.
      center: [(bbox.west + bbox.east) / 2, (bbox.south + bbox.north) / 2],
      zoom: 14,
      minZoom: MIN_ZOOM,
      maxZoom: MAX_ZOOM,
      maxPitch: 0,
      maxBounds: [
        [bbox.west - 0.03, bbox.south - 0.025],
        [bbox.east + 0.03, bbox.north + 0.025],
      ],
      attributionControl: false,
      hash: false,
      // Chinese labels are drawn by the browser's own fonts, so no font range is fetched for them.
      localIdeographFontFamily: '"PingFang SC", "Hiragino Sans GB", "Microsoft YaHei", "Noto Sans CJK SC", sans-serif',
    });
    const map = this.map;
    // A flat board: no rotation by drag, touch or keyboard, and a double click is two orders, not a zoom.
    map.dragRotate.disable();
    map.touchZoomRotate.disableRotation();
    map.keyboard.disableRotation();
    map.doubleClickZoom.disable();
    map.boxZoom.disable();
    map.fitBounds([[bbox.west, bbox.south], [bbox.east, bbox.north]], { padding: 16, duration: 0, maxZoom: 15.4 });

    map.on("style.load", () => {
      this.tracker.styleLoaded();
      if (!map.hasImage(ARROW_IMAGE)) map.addImage(ARROW_IMAGE, arrowImage());
      this.zoneKey = "";
      this.overlayKey = "";
    });
    map.on("idle", () => {
      const idle = this.tracker.idle();
      if (idle.problem) this.events.onProblem(idle.problem);
      if (idle.ready) this.markReady();
    });
    map.on("sourcedata", (event) => {
      const data = event as unknown as { tile?: unknown; sourceId?: string };
      if (!data.tile || (map.getSource(data.sourceId ?? "") as { type?: string } | undefined)?.type !== "vector") return;
      this.tracker.tileLoaded();
      this.events.onCleared("tiles");
      this.markReady();
    });
    map.on("error", (event) => {
      const problem = this.tracker.error(event as unknown as Parameters<LoadTracker["error"]>[0]);
      if (!problem) return;
      this.events.onProblem(problem);
      if (!problem.fatal) this.markReady();
    });
    map.on("click", (event) => {
      const node = this.pick(event.point, event.originalEvent);
      if (node !== null) this.events.onNode(node);
    });
    map.on("mousemove", (event) => {
      if (!this.fine) return;
      this.events.onHover(this.pick(event.point, event.originalEvent));
    });
    map.getCanvas().addEventListener("mouseleave", () => this.events.onHover(null));
    // A pointer that is a finger has no hover and a wider hit radius.
    const coarse = window.matchMedia("(pointer: coarse)");
    const updatePointer = () => (this.fine = !coarse.matches);
    updatePointer();
    coarse.addEventListener("change", updatePointer);
    const labels = () => container.classList.toggle("show-names", map.getZoom() >= LABEL_ZOOM);
    map.on("zoom", labels);
    labels();

    this.buildPois();
    void this.load();
  }

  private pick(point: { x: number; y: number }, original: Event | undefined): number | null {
    const touch = typeof PointerEvent !== "undefined" && original instanceof PointerEvent ? original.pointerType !== "mouse" : !this.fine;
    const nodes: ScreenNode[] = this.graph.nodes.map((node) => {
      const screen = this.map.project([node.lng, node.lat]);
      return { index: node.index, x: screen.x, y: screen.y };
    });
    return pickNode(nodes, point, touch ? HIT_TOUCH : HIT_MOUSE);
  }

  /** Where a node is on the screen, in pixels from the top left of the board. */
  nodeScreen(node: number): { x: number; y: number } {
    const target = this.graph.nodes[node];
    const screen = this.map.project([target.lng, target.lat]);
    return { x: screen.x, y: screen.y };
  }

  // ---- loading the base map ------------------------------------------------------------------------------------

  private markReady(): void {
    if (this.readyFired || !this.tracker.styleReady) return;
    this.readyFired = true;
    this.events.onReady();
  }

  /** (Re)load the base map: fetch the standard style, derive the tactical one, and put the game's layers on top. */
  async load(): Promise<void> {
    const token = ++this.token;
    clearTimeout(this.slowTimer);
    this.tracker.reset(performance.now());
    this.readyFired = false;
    this.slowTimer = setTimeout(() => {
      const slow = this.tracker.slow(performance.now());
      if (slow) {
        this.events.onProblem(slow);
        this.markReady();
      }
    }, LOAD_TIMEOUT_MS + 50);
    try {
      const base = await loadBaseStyle(this.styleUrl);
      if (token !== this.token) return;
      const style = buildTacticalStyle(base);
      style.sources = { ...style.sources, ...gameSources(this.graph) };
      style.layers = [...style.layers, ...gameLayers()];
      this.map.setStyle(style, { diff: false });
    } catch {
      if (token !== this.token) return;
      this.events.onProblem(PROBLEMS.style());
    }
  }

  // ---- markers --------------------------------------------------------------------------------------------------

  private marker(root: HTMLElement, node: { lng: number; lat: number }): Marker {
    return new Marker({ element: root, anchor: "center" }).setLngLat([node.lng, node.lat]).addTo(this.map);
  }

  private buildPois(): void {
    this.pois = this.graph.pois.map((poi) => {
      const root = element("div", "pg-marker pg-marker-poi");
      const button = element("button", "poi");
      button.type = "button";
      button.dataset.testid = `poi-${poi.id}`;
      button.dataset.kind = poi.kind;
      button.dataset.owner = "neutral";
      button.setAttribute("aria-label", `${KIND_LABEL[poi.kind]}：${poi.name}`);
      const glyph = poi.kind === "hub" ? "枢" : poi.kind === "commercial" ? "商" : "园";
      button.append(element("span", "poi-glyph", glyph));
      root.append(button, element("span", "poi-name", poi.name));
      // A click on a marker is not a click on the map under it.
      root.addEventListener("click", (event) => {
        event.stopPropagation();
        this.events.onPoi(poi.index);
      });
      // Hovering a landmark previews the route to it just as hovering a junction does.
      root.addEventListener("mouseenter", () => this.fine && this.events.onHover(poi.node));
      root.addEventListener("mouseleave", () => this.fine && this.events.onHover(null));
      const node = this.graph.nodes[poi.node];
      // Markers sit at the landmark's bound junction, where units capture it.
      return { marker: this.marker(root, node), button, signature: "" };
    });
  }

  private syncPois(state: GameState): void {
    state.pois.forEach((poi, index) => {
      const entry = this.pois[index];
      const signature = `${poi.owner}|${poi.claimant}|${Math.round(poi.progress * 50)}`;
      if (signature === entry.signature) return;
      entry.signature = signature;
      entry.button.dataset.owner = OWNER_NAME[poi.owner];
      entry.button.dataset.claimant = poi.claimant === 0 ? "none" : OWNER_NAME[poi.claimant];
      entry.button.style.setProperty("--progress", `${Math.round(poi.progress * 360)}deg`);
    });
  }

  private unitMarker(unit: Unit): UnitMarker {
    let entry = this.units.get(unit.id);
    if (entry) return entry;
    const root = element("div", "pg-marker pg-marker-unit");
    const button = element("button", "unit", unit.kind === "courier" ? "信" : "巡");
    button.type = "button";
    button.dataset.testid = `unit-${unit.id}`;
    button.dataset.side = unit.side;
    button.dataset.kind = unit.kind;
    button.setAttribute("aria-label", `${unit.side === "player" ? "我方" : "对手"}${UNIT_LABEL[unit.kind]}`);
    if (unit.side === "ai") button.tabIndex = -1;
    root.append(button);
    root.addEventListener("click", (event) => {
      event.stopPropagation();
      if (unit.side === "player") this.events.onUnit(unit.id);
    });
    entry = { marker: this.marker(root, this.graph.nodes[Math.max(0, unit.node)]), button, signature: "" };
    this.units.set(unit.id, entry);
    return entry;
  }

  private syncUnits(state: GameState, alpha: number, selected: string | null): void {
    for (const unit of state.units) {
      const entry = this.unitMarker(unit);
      const x = lerp(unit.px, unit.x, alpha);
      const y = lerp(unit.py, unit.y, alpha);
      const [lng, lat] = this.graph.toLngLat({ x, y });
      entry.marker.setLngLat([lng, lat]);
      const moving = unit.leg !== null || unit.route.length > 0;
      const signature = [unit.id === selected, moving, unit.carrying !== null, state.time < unit.boostUntil, state.time < unit.slowUntil].join("|");
      if (signature === entry.signature) continue;
      entry.signature = signature;
      entry.button.dataset.selected = String(unit.id === selected);
      entry.button.dataset.moving = String(moving);
      entry.button.dataset.carrying = String(unit.carrying !== null);
      entry.button.dataset.boost = String(state.time < unit.boostUntil);
      entry.button.dataset.slow = String(state.time < unit.slowUntil);
    }
  }

  private orderMarker(kind: "pickup" | "drop" | "next", node: number, order?: Order): Marker {
    const root = element("div", "pg-marker pg-marker-order");
    const badge = element("span", "order-badge", kind === "pickup" ? "取" : kind === "drop" ? "送" : "?");
    badge.dataset.testid = `order-${kind}`;
    badge.dataset.kind = kind;
    if (order) badge.dataset.bonus = order.bonus;
    root.append(badge);
    return this.marker(root, this.graph.nodes[node]);
  }

  private syncOrders(state: GameState): void {
    const wanted = new Map<string, { kind: "pickup" | "drop"; node: number; order: Order }>();
    for (const order of state.orders) {
      if (order.state === "open") wanted.set(`${order.id}:pickup`, { kind: "pickup", node: order.origin, order });
      if (order.state === "open" || order.state === "carried") wanted.set(`${order.id}:drop`, { kind: "drop", node: order.dest, order });
    }
    for (const [key, marker] of this.orders) {
      if (!wanted.has(key)) {
        marker.remove();
        this.orders.delete(key);
      }
    }
    for (const [key, item] of wanted) if (!this.orders.has(key)) this.orders.set(key, this.orderMarker(item.kind, item.node, item.order));
    // The next order's pickup, shown early to a side that holds a commercial landmark.
    const preview = orderPreview(this.graph, state, "player");
    if (preview && !this.nextOrderMarker) this.nextOrderMarker = this.orderMarker("next", preview.origin);
    if (!preview && this.nextOrderMarker) {
      this.nextOrderMarker.remove();
      this.nextOrderMarker = null;
    }
  }

  // ---- drawing --------------------------------------------------------------------------------------------------

  private setData(source: string, data: FeatureCollection): void {
    (this.map.getSource(source) as { setData?: (data: FeatureCollection) => void } | undefined)?.setData?.(data);
  }

  /** Draw one frame: marker positions (interpolated by `alpha` between the last two ticks) and, when the match moved on, the layers. */
  render(game: Game, alpha: number, view: BoardView): void {
    const state = game.state;
    if (state !== this.lastState) {
      // A new match: forget the markers of the old one.
      for (const marker of this.orders.values()) marker.remove();
      this.orders.clear();
      this.nextOrderMarker?.remove();
      this.nextOrderMarker = null;
      this.pois.forEach((poi) => (poi.signature = ""));
      this.lastState = state;
      this.zoneKey = "";
      this.overlayKey = "";
    }
    this.syncUnits(state, alpha, view.selected);
    this.syncPois(state);
    this.syncOrders(state);
    if (!this.tracker.styleReady) return;
    const zone = `${state.zoneVersion}|${state.tick === 0 ? 0 : 1}`;
    if (zone !== this.zoneKey) {
      this.zoneKey = zone;
      this.setData(SRC.owned, ownedData(this.graph, state));
    }
    const previewKey = view.preview ? `${view.preview.line.length}:${view.preview.line[view.preview.line.length - 1]?.join(",")}:${view.preview.bonus}` : "-";
    const key = `${state.tick}|${state.status}|${view.selected}|${view.hover}|${previewKey}`;
    if (key === this.overlayKey) return;
    this.overlayKey = key;
    this.setData(SRC.overlay, overlayData(this.overlay(state, view)));
  }

  private overlay(state: GameState, view: BoardView): OverlayInput {
    const graph = this.graph;
    const input: OverlayInput = { ...EMPTY_OVERLAY, routes: [], links: [], jams: [] };
    for (const unit of state.units) {
      if (!intentVisible(graph, state, "player", unit)) continue;
      if (unit.leg === null && unit.route.length === 0) continue;
      input.routes.push({ side: unit.side, coordinates: unitRouteLine(graph, unit) });
    }
    input.preview = view.preview?.line ?? null;
    input.previewBonus = view.preview?.bonus ?? false;
    if (view.hover !== null) input.hover = [graph.nodes[view.hover].lng, graph.nodes[view.hover].lat];
    const selected = view.selected ? state.units.find((unit) => unit.id === view.selected) : undefined;
    if (selected) input.selected = graph.toLngLat({ x: selected.x, y: selected.y });
    for (const order of state.orders) {
      if (order.state !== "open" && order.state !== "carried") continue;
      const from = order.state === "open" ? graph.nodes[order.origin] : null;
      const to = graph.nodes[order.dest];
      if (from) input.links.push({ coordinates: [[from.lng, from.lat], [to.lng, to.lat]], bonus: order.bonus });
    }
    for (const jam of state.jams) {
      if (jam.until > state.time) input.jams.push({ side: jam.side, at: graph.toLngLat(jam), radius: jam.radius });
    }
    return input;
  }

  /** Fly the camera to a node. */
  panTo(node: number): void {
    const target = this.graph.nodes[node];
    this.map.easeTo({ center: [target.lng, target.lat], duration: 300 });
  }

  destroy(): void {
    this.token++;
    clearTimeout(this.slowTimer);
    this.map.remove();
  }
}

export { SIDE_OWNER };
export type { Side };
