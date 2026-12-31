// The pure part of the optional geographic city map (docs/metro/features.md): where it looks and what is said
// about it. No MapLibre here, so the page's own bundle and the unit tests never load it; the component that does
// is components/map/CityMap.tsx, loaded only when the build has a style address and the reader opens the map.

/** The first view: the city and its inner suburbs. */
export const MAP_INITIAL_ZOOM = 10;
/** The farthest out: the region around the city. */
export const MAP_MIN_ZOOM = 4;
/** Close enough to read the streets around a station. */
export const MAP_MAX_ZOOM = 16;

export type CityPosition = { latitude: number; longitude: number };

/** Where the city's map is centred, or null when the catalogue has no usable position: then there is no map. */
export function cityPosition(city: { latitudeDeg?: number; longitudeDeg?: number }): CityPosition | null {
  const { latitudeDeg: latitude, longitudeDeg: longitude } = city;
  if (latitude === undefined || longitude === undefined) return null;
  if (!Number.isFinite(latitude) || !Number.isFinite(longitude) || Math.abs(latitude) > 90 || Math.abs(longitude) > 180) return null;
  return { latitude, longitude };
}

/** The accessible name of the map. */
export const mapAriaLabel = (cityName: string) => `${cityName}地理底图`;

/** Said under the map in every state: what it shows and what it does not. */
export const MAP_NOTE = "这是城市的地理底图，不含本站的线路与乘坐记录；图上的轨道与站点来自 OpenStreetMap，可能与线路目录不同。";

/** Keyboard help, read out with the map's name. */
export const MAP_KEYBOARD_HELP = "地图可以用键盘操作：先聚焦地图，方向键平移，加号和减号缩放。页面上的线路列表不依赖地图。";

/** The map's built-in text, in Chinese: its accessible name and the hints shown when a gesture is held back. */
export function mapLocale(cityName: string): Record<string, string> {
  return {
    "Map.Title": mapAriaLabel(cityName),
    "CooperativeGesturesHandler.WindowsHelpText": "按住 Ctrl 并滚动来缩放地图",
    "CooperativeGesturesHandler.MacHelpText": "按住 ⌘ 并滚动来缩放地图",
    "CooperativeGesturesHandler.MobileHelpText": "用两根手指移动地图",
  };
}
