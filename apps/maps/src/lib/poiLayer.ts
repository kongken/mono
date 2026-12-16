import type { GeoJSONSource, Map as GlMap } from "maplibre-gl";
import {
  categoryById,
  dedupePois,
  nearestPois,
  POI_CATEGORIES,
  POI_MIN_ZOOM,
  POI_SOURCE_LAYER,
  toPoi,
  type Poi,
  type PoiCategoryId,
  type PoiStatus,
} from "./poi.ts";

/** The names of what this adds to the map's style; nothing else of the style is touched. */
export const POI_SOURCE_ID = "oz-poi";
const HALO_LAYER = "oz-poi-halo";
const DOT_LAYER = "oz-poi-dot";

export type PoiState = { category: PoiCategoryId | null; status: PoiStatus };

type MarkerCollection = {
  type: "FeatureCollection";
  features: { type: "Feature"; geometry: { type: "Point"; coordinates: [number, number] }; properties: { key: string; color: string } }[];
};
/** What querySourceFeatures hands back, as far as this file reads it. */
type TileFeature = { id?: unknown; properties?: Record<string, unknown> | null; geometry?: unknown };

type Bounds = { west: number; east: number; south: number; north: number };

/** A longitude may be seen on any world copy: 170°E is also at -190°. */
function inBounds(poi: { lat: number; lng: number }, b: Bounds): boolean {
  if (poi.lat < b.south || poi.lat > b.north) return false;
  return [0, 360, -360].some((shift) => poi.lng + shift >= b.west && poi.lng + shift <= b.east);
}

const sameStatus = (a: PoiState, b: PoiState) => JSON.stringify(a) === JSON.stringify(b);

/**
 * Draws the places of one category from the `poi` layer of the map's own vector source as markers, for the
 * current view only. It reads the features of tiles the map has already loaded (`querySourceFeatures`), so it adds
 * no request of its own, and it re-reads them when the view settles. Its source and layers are added over
 * whatever style is showing and put back when the theme (and with it the style) changes; with no category chosen
 * it has nothing in the style at all.
 */
export class PoiLayer {
  private category: PoiCategoryId | null = null;
  private shown = new Map<string, Poi>();
  /** What the source holds now, so a refresh that finds the same places does not redraw (and cannot loop). */
  private signature = "";
  private data: MarkerCollection = { type: "FeatureCollection", features: [] };
  private state: PoiState = { category: null, status: { kind: "idle" } };
  private disposed = false;

  private readonly onIdle = () => this.refresh();
  private readonly onMoveEnd = () => this.refresh();
  private readonly onStyleLoad = () => {
    // A new style has none of our source or layers. Say that the tiles are on their way, and put the markers back.
    this.install();
    this.refresh();
  };

  constructor(
    private readonly map: GlMap,
    private readonly onChange: (state: PoiState) => void,
  ) {
    map.on("idle", this.onIdle);
    map.on("moveend", this.onMoveEnd);
    map.on("style.load", this.onStyleLoad);
  }

  /** Choose the category to show, or null to show none and leave nothing behind in the style. */
  setCategory(category: PoiCategoryId | null) {
    if (this.disposed || category === this.category) return;
    this.category = category;
    this.shown = new Map();
    this.signature = "";
    this.data = { type: "FeatureCollection", features: [] };
    if (category === null) this.uninstall();
    else this.install();
    this.refresh();
  }

  /** The nearest marker within `radius` pixels of a screen point, or null. */
  hit(point: { x: number; y: number }, radius: number): Poi | null {
    if (this.disposed || !this.map.getLayer(DOT_LAYER)) return null;
    const features = this.map.queryRenderedFeatures(
      [
        [point.x - radius, point.y - radius],
        [point.x + radius, point.y + radius],
      ],
      { layers: [DOT_LAYER] },
    );
    let best: { poi: Poi; distance: number } | null = null;
    for (const feature of features) {
      const poi = this.shown.get(String(feature.properties?.key));
      if (!poi) continue;
      const at = this.map.project([poi.lng, poi.lat]);
      const distance = Math.hypot(at.x - point.x, at.y - point.y);
      if (!best || distance < best.distance) best = { poi, distance };
    }
    return best?.poi ?? null;
  }

  dispose() {
    if (this.disposed) return;
    this.disposed = true;
    this.map.off("idle", this.onIdle);
    this.map.off("moveend", this.onMoveEnd);
    this.map.off("style.load", this.onStyleLoad);
    this.uninstall();
    this.shown = new Map();
  }

  /** The id of the vector source of whatever style is showing (the standard style's and the game theme's agree). */
  private vectorSourceId(): string | null {
    try {
      const sources = this.map.getStyle().sources;
      const ids = Object.entries(sources)
        .filter(([, source]) => source.type === "vector")
        .map(([id]) => id);
      return ids.find((id) => id === "openmaptiles") ?? ids[0] ?? null;
    } catch {
      return null;
    }
  }

  /** Add the source and layers if the style does not have them. A style still loading says no; style.load tries again. */
  private install() {
    if (this.disposed || this.category === null) return;
    try {
      if (!this.map.getSource(POI_SOURCE_ID)) this.map.addSource(POI_SOURCE_ID, { type: "geojson", data: this.data as never });
      if (!this.map.getLayer(HALO_LAYER)) {
        this.map.addLayer({
          id: HALO_LAYER,
          type: "circle",
          source: POI_SOURCE_ID,
          paint: { "circle-color": "#ffffff", "circle-opacity": 0.95, "circle-radius": ["interpolate", ["linear"], ["zoom"], 14, 8, 18, 13] },
        });
      }
      if (!this.map.getLayer(DOT_LAYER)) {
        this.map.addLayer({
          id: DOT_LAYER,
          type: "circle",
          source: POI_SOURCE_ID,
          paint: { "circle-color": ["get", "color"], "circle-radius": ["interpolate", ["linear"], ["zoom"], 14, 5.5, 18, 10] },
        });
      }
    } catch {
      // The style is not ready to take layers yet.
    }
  }

  private uninstall() {
    try {
      for (const id of [DOT_LAYER, HALO_LAYER]) if (this.map.getLayer(id)) this.map.removeLayer(id);
      if (this.map.getSource(POI_SOURCE_ID)) this.map.removeSource(POI_SOURCE_ID);
    } catch {
      // The style is already gone.
    }
  }

  private publish(next: PoiState) {
    if (sameStatus(this.state, next)) return;
    this.state = next;
    this.onChange(next);
  }

  /** Read the visible tiles again and bring markers and status in line with them. */
  refresh() {
    if (this.disposed) return;
    const category = this.category;
    if (category === null) {
      this.publish({ category, status: { kind: "idle" } });
      return;
    }
    const zoom = this.map.getZoom();
    if (zoom < POI_MIN_ZOOM) {
      this.setMarkers([]);
      this.publish({ category, status: { kind: "far", zoom } });
      return;
    }
    this.install();
    const sourceId = this.vectorSourceId();
    let features: TileFeature[] = [];
    if (sourceId) {
      try {
        const classes = categoryById(category).classes;
        features = this.map.querySourceFeatures(sourceId, { sourceLayer: POI_SOURCE_LAYER, filter: ["in", "class", ...classes] as never }) as unknown as TileFeature[];
      } catch {
        features = [];
      }
    }
    const bounds = this.map.getBounds();
    const edges: Bounds = { west: bounds.getWest(), east: bounds.getEast(), south: bounds.getSouth(), north: bounds.getNorth() };
    const places: Poi[] = [];
    for (const feature of features) {
      const poi = toPoi(feature);
      if (poi && poi.category === category && inBounds(poi, edges)) places.push(poi);
    }
    const center = this.map.getCenter();
    const { shown, total } = nearestPois(dedupePois(places), { lat: center.lat, lng: center.lng });
    this.setMarkers(shown);
    // While tiles are still arriving the count is not final; say so rather than announce a number or an empty view.
    const status: PoiStatus = !this.map.loaded() ? { kind: "loading" } : total === 0 ? { kind: "empty" } : { kind: "found", shown: shown.length, total };
    this.publish({ category, status });
  }

  private setMarkers(pois: Poi[]) {
    const signature = pois
      .map((poi) => poi.key)
      .sort()
      .join("|");
    if (signature === this.signature) return;
    this.signature = signature;
    this.shown = new Map(pois.map((poi) => [poi.key, poi]));
    this.data = {
      type: "FeatureCollection",
      features: pois.map((poi) => ({
        type: "Feature",
        geometry: { type: "Point", coordinates: [poi.lng, poi.lat] },
        properties: { key: poi.key, color: POI_CATEGORIES.find((category) => category.id === poi.category)?.color ?? "#444444" },
      })),
    };
    this.install();
    (this.map.getSource(POI_SOURCE_ID) as GeoJSONSource | undefined)?.setData(this.data as never);
  }
}
