/**
 * Points of interest from the `poi` layer of the OpenMapTiles vector tiles the map already loads. Nothing here
 * asks a server for anything: the page only reads the features of tiles that are already on the map, so what it
 * can show is what the visible tiles carry (OpenStreetMap data, with whatever gaps it has) and never a complete
 * list of places.
 *
 * This file is pure: it decides which `class`/`subclass` belongs to which category, which name a feature has,
 * which features are the same place, and how many are drawn. The map side is `poiLayer.ts`.
 */

export type PoiCategoryId = "restaurant" | "cafe" | "hotel" | "convenience" | "metro" | "toilets";

export type PoiCategory = {
  id: PoiCategoryId;
  /** The short name on the filter button. */
  label: string;
  /** What one of them is called in a sentence ("12 个咖啡馆"); the button says the shorter 咖啡. */
  noun: string;
  /** The marker colour, from a palette that stays readable on both the standard and the game map. */
  color: string;
  /** The `poi` layer `class` values this category takes. */
  classes: readonly string[];
};

export const POI_CATEGORIES: readonly PoiCategory[] = [
  { id: "restaurant", label: "餐厅", noun: "餐厅", color: "#d9480f", classes: ["restaurant", "fast_food"] },
  { id: "cafe", label: "咖啡", noun: "咖啡馆", color: "#7c4a1e", classes: ["cafe"] },
  { id: "hotel", label: "酒店", noun: "酒店", color: "#6741d9", classes: ["lodging"] },
  { id: "convenience", label: "便利店", noun: "便利店", color: "#0b7285", classes: ["shop"] },
  { id: "metro", label: "地铁站", noun: "地铁站", color: "#c2255c", classes: ["railway"] },
  { id: "toilets", label: "卫生间", noun: "卫生间", color: "#2b8a3e", classes: ["toilets"] },
];

export const POI_SOURCE_LAYER = "poi";

/**
 * The lowest zoom at which the whole `poi` layer is in the tiles. OpenFreeMap's tiles stop at zoom 14, and below
 * it a tile only keeps the highest-ranked points (at zoom 12 and 13 only some of the metro stations, none of the
 * restaurants, cafes, hotels, convenience stores or toilets), so a count taken there would look complete and not
 * be. The map is not asked to show anything coarser.
 */
export const POI_MIN_ZOOM = 14;

/** More markers than this in one view are not drawn: the nearest to the centre of the view are kept. */
export const POI_MAX_MARKERS = 300;

/** Two named features of one category this close together (metres) are one place: station nodes and platforms. */
const SAME_PLACE_METRES = 40;

/** The properties of a `poi` feature that the page reads. */
export type PoiProperties = Record<string, unknown>;

export type Poi = {
  /** Stable for a feature across tiles: the tile feature id when there is one, else category and position. */
  key: string;
  category: PoiCategoryId;
  /** What the feature is, in words: 餐厅、快餐、民宿 … (never empty). */
  kind: string;
  /** The name for a Chinese reader, or null when the data has none (many toilets and shops are unnamed). */
  name: string | null;
  /** The name as OpenStreetMap writes it where it is local (a different script or wording), else null. */
  localName: string | null;
  lat: number;
  lng: number;
};

export function categoryById(id: PoiCategoryId): PoiCategory {
  const found = POI_CATEGORIES.find((category) => category.id === id);
  if (!found) throw new Error(`unknown POI category ${id}`);
  return found;
}

const text = (value: unknown): string | null => (typeof value === "string" && value.trim() !== "" ? value.trim() : null);

/**
 * Which category a `poi` feature belongs to, or null. Only what the tiles say counts: a metro station is the
 * `railway` class with subclass `subway` (a station OpenStreetMap marks as a subway station); the subway
 * *entrances* (class `entrance`), mainline, tram and light-rail stops are not metro stations here, and only
 * convenience stores are taken from the `shop` class.
 */
export function categoryOf(properties: PoiProperties): PoiCategoryId | null {
  const cls = text(properties.class);
  const subclass = text(properties.subclass);
  switch (cls) {
    case "restaurant":
    case "fast_food":
      return "restaurant";
    case "cafe":
      return "cafe";
    case "lodging":
      return "hotel";
    case "shop":
      return subclass === "convenience" ? "convenience" : null;
    case "railway":
      return subclass === "subway" ? "metro" : null;
    case "toilets":
      return "toilets";
    default:
      return null;
  }
}

const LODGING_KIND: Record<string, string> = {
  hotel: "酒店",
  motel: "汽车旅馆",
  hostel: "青年旅舍",
  guest_house: "民宿 / 旅馆",
  apartment: "公寓酒店",
  chalet: "度假木屋",
  alpine_hut: "山间小屋",
  camp_site: "营地",
  caravan_site: "房车营地",
};

/** The type of place in words: the category, made more exact where the subclass says so. */
export function kindOf(category: PoiCategoryId, properties: PoiProperties): string {
  const subclass = text(properties.subclass) ?? "";
  switch (category) {
    case "restaurant":
      return text(properties.class) === "fast_food" ? "快餐" : "餐厅";
    case "cafe":
      return "咖啡馆";
    case "hotel":
      return LODGING_KIND[subclass] ?? "住宿";
    case "convenience":
      return "便利店";
    case "metro":
      return "地铁站";
    case "toilets":
      return "公共卫生间";
  }
}

/** The name for a Chinese reader, in the order the labels use: Simplified Chinese, Chinese, local, English. */
export function nameOf(properties: PoiProperties): string | null {
  return text(properties["name:zh-Hans"]) ?? text(properties["name:zh"]) ?? text(properties.name) ?? text(properties.name_en) ?? null;
}

/** Longitude and latitude of a GeoJSON point geometry, or null for anything else or non-finite numbers. */
function pointOf(geometry: unknown): { lng: number; lat: number } | null {
  const g = geometry as { type?: unknown; coordinates?: unknown } | null | undefined;
  if (!g || g.type !== "Point" || !Array.isArray(g.coordinates)) return null;
  const [lng, lat] = g.coordinates as unknown[];
  if (typeof lng !== "number" || typeof lat !== "number" || !Number.isFinite(lng) || !Number.isFinite(lat)) return null;
  if (Math.abs(lat) > 90 || Math.abs(lng) > 180) return null;
  return { lng, lat };
}

/** A feature from the tiles (GeoJSON-like) as a Poi, or null when it is not a point of one of the categories. */
export function toPoi(feature: { id?: unknown; properties?: PoiProperties | null; geometry?: unknown }): Poi | null {
  const properties = feature.properties ?? {};
  const category = categoryOf(properties);
  const point = pointOf(feature.geometry);
  if (!category || !point) return null;
  const name = nameOf(properties);
  const local = text(properties.name);
  const id = typeof feature.id === "number" || typeof feature.id === "string" ? String(feature.id) : null;
  return {
    key: id !== null ? `id:${id}` : `at:${category}:${point.lat.toFixed(6)}:${point.lng.toFixed(6)}`,
    category,
    kind: kindOf(category, properties),
    name,
    localName: local !== null && local !== name ? local : null,
    lat: point.lat,
    lng: point.lng,
  };
}

/** Distance in metres between two points (haversine; far more exact than the few dozen metres it is used at). */
export function metresBetween(a: { lat: number; lng: number }, b: { lat: number; lng: number }): number {
  const rad = Math.PI / 180;
  const dLat = (b.lat - a.lat) * rad;
  const dLng = (b.lng - a.lng) * rad;
  const h = Math.sin(dLat / 2) ** 2 + Math.cos(a.lat * rad) * Math.cos(b.lat * rad) * Math.sin(dLng / 2) ** 2;
  return 2 * 6371008.8 * Math.asin(Math.min(1, Math.sqrt(h)));
}

/**
 * One entry per place. The same feature turns up once in every tile it touches (and again from a tile kept for
 * a different zoom), so equal keys are one place. Features of one category that carry the same name within
 * `SAME_PLACE_METRES` are also one place (a station mapped as several nodes). Unnamed features are only ever
 * merged by key: two toilet blocks side by side are two. The first one seen is kept, so the result follows the
 * input order.
 */
export function dedupePois(pois: readonly Poi[]): Poi[] {
  const seen = new Set<string>();
  const kept: Poi[] = [];
  const named = new Map<string, Poi[]>();
  for (const poi of pois) {
    if (seen.has(poi.key)) continue;
    seen.add(poi.key);
    if (poi.name !== null) {
      const slot = `${poi.category}:${poi.name}`;
      const same = named.get(slot) ?? [];
      if (same.some((other) => metresBetween(other, poi) <= SAME_PLACE_METRES)) continue;
      same.push(poi);
      named.set(slot, same);
    }
    kept.push(poi);
  }
  return kept;
}

/** At most `max` places, the nearest to `center` first; `total` is how many there were before the cut. */
export function nearestPois(pois: readonly Poi[], center: { lat: number; lng: number }, max = POI_MAX_MARKERS): { shown: Poi[]; total: number } {
  const keyed = pois.map((poi) => ({ poi, metres: metresBetween(center, poi) }));
  // Equal distances keep their input order (Array.prototype.sort is stable), so a refresh does not reshuffle.
  keyed.sort((a, b) => a.metres - b.metres);
  return { shown: keyed.slice(0, max).map((entry) => entry.poi), total: pois.length };
}

export type PoiStatus =
  /** No category chosen. */
  | { kind: "idle" }
  /** The map is zoomed out past `POI_MIN_ZOOM`. */
  | { kind: "far"; zoom: number }
  /** Nothing to say yet: the tiles of this view are still arriving. */
  | { kind: "loading" }
  /** The visible tiles have none of this category. */
  | { kind: "empty" }
  | { kind: "found"; shown: number; total: number };

/** One sentence for a screen and a screen reader; the page adds the standing caveat separately. */
export function describeStatus(status: PoiStatus, category: PoiCategory | null): string {
  switch (status.kind) {
    case "idle":
      return "选择一个类别，在地图上显示当前视野内的地点。";
    case "far":
      return `放大到 ${POI_MIN_ZOOM} 级或更近才显示${category?.noun ?? "地点"}（当前约 ${status.zoom.toFixed(1)} 级）。`;
    case "loading":
      return `正在读取当前视野的${category?.noun ?? "地点"}…`;
    case "empty":
      return `当前视野内没有找到${category?.noun ?? "地点"}。移动或放大地图再试；这不表示附近真的没有。`;
    case "found":
      return status.total > status.shown
        ? `当前视野内共 ${status.total} 个${category?.noun ?? "地点"}，只显示离视野中心最近的 ${status.shown} 个，放大可看到其余的。`
        : `当前视野内有 ${status.total} 个${category?.noun ?? "地点"}。`;
  }
}
