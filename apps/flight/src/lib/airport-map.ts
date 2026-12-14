// The pure part of the optional airport map (docs/flight/web.md): what is drawn, how far it may be zoomed, what is
// said about it, and how the map's requests are made. No MapLibre here, so the page's own bundle and the unit
// tests never load it; the component that does is components/map/AirportMap.tsx, loaded only when the build has a
// style address.

import { formatLatitude, formatLongitude } from "./format.ts";
import type { Airport } from "./airport.ts";

/** The farthest the map zooms in. The catalogue position is one point per airport, so a closer view would imply a terminal, runway or gate the data does not have. */
export const MAP_MAX_ZOOM = 13;
/** The farthest out: far enough to see the region around the airport, no further. */
export const MAP_MIN_ZOOM = 3;
/** The first view: the airport and the city around it. Never above {@link MAP_MAX_ZOOM}. */
export const MAP_INITIAL_ZOOM = 11;

/** The GeoJSON source and the layers drawn over the base map. */
export const AIRPORT_SOURCE_ID = "flight-airport-reference";
export const AIRPORT_HALO_LAYER_ID = "flight-airport-halo";
export const AIRPORT_POINT_LAYER_ID = "flight-airport-point";

export interface AirportPointCollection {
  type: "FeatureCollection";
  features: [
    {
      type: "Feature";
      geometry: { type: "Point"; coordinates: [number, number] };
      properties: { iata: string; icao: string; name: string };
    },
  ];
}

/** The one point the map overlays: the catalogue's reference position for this airport, as GeoJSON ([lng, lat]). */
export function airportReferencePoint(airport: Pick<Airport, "iataCode" | "icaoCode" | "name" | "latitudeDeg" | "longitudeDeg">): AirportPointCollection {
  return {
    type: "FeatureCollection",
    features: [
      {
        type: "Feature",
        geometry: { type: "Point", coordinates: [airport.longitudeDeg, airport.latitudeDeg] },
        properties: { iata: airport.iataCode, icao: airport.icaoCode, name: airport.name },
      },
    ],
  };
}

/** Whether the position can be drawn: a finite latitude and longitude in range. A record without one shows no map. */
export function hasMapPosition(airport: Pick<Airport, "latitudeDeg" | "longitudeDeg">): boolean {
  const { latitudeDeg: lat, longitudeDeg: lng } = airport;
  return Number.isFinite(lat) && Number.isFinite(lng) && Math.abs(lat) <= 90 && Math.abs(lng) <= 180;
}

/** The accessible name of the map. */
export function mapAriaLabel(airport: Pick<Airport, "iataCode" | "name">): string {
  return `${airport.name}（${airport.iataCode}）机场参考点地图`;
}

/** Said under the map in every state: what the marker is and what it is not. */
export function referencePointNote(airport: Pick<Airport, "latitudeDeg" | "longitudeDeg">): string {
  return `机场参考点：目录里这个机场的坐标（${formatLatitude(airport.latitudeDeg)}，${formatLongitude(airport.longitudeDeg)}），不代表航站楼、跑道或登机口的具体位置。地图最多放大到 ${MAP_MAX_ZOOM} 级。`;
}

/** Keyboard help, read out with the map's name. */
export const MAP_KEYBOARD_HELP = "地图可以用键盘操作：先聚焦地图，方向键平移，加号和减号缩放。页面上的文字详情不依赖地图。";

/** The map's built-in text, in Chinese: its accessible name and the hints shown when a gesture is held back. */
export function mapLocale(airport: Pick<Airport, "iataCode" | "name">): Record<string, string> {
  return {
    "Map.Title": mapAriaLabel(airport),
    "CooperativeGesturesHandler.WindowsHelpText": "按住 Ctrl 并滚动来缩放地图",
    "CooperativeGesturesHandler.MacHelpText": "按住 ⌘ 并滚动来缩放地图",
    "CooperativeGesturesHandler.MobileHelpText": "用两根手指移动地图",
  };
}

/** What every map request is asked with: the address as given, and no cookies, tokens or login of any kind. */
export interface AnonymousRequest {
  url: string;
  credentials: "omit";
}

/**
 * The map's `transformRequest`: every request the map makes (style, TileJSON, tiles, sprites, fonts) is anonymous.
 * `credentials: "omit"` keeps cookies off cross-origin requests to the tile host; nothing else is added.
 */
export function anonymousRequest(url: string): AnonymousRequest {
  return { url, credentials: "omit" };
}
