import { mapAriaLabel, type CityPosition } from "@/lib/city-map";
import type { LineFilter } from "@kongken/map-core/geo-package";
import type { Line } from "@kongken/api-client/bff/metro/v1/catalog_pb";
import { LazyMap } from "./LazyMap";

export interface CityMapSlotProps {
  cityName: string;
  /** The city's slug: the key the geographic package is indexed by. */
  slug: string;
  position: CityPosition;
  /** The city's catalog lines: the overlay's colours and names come from here, never from OpenStreetMap. */
  lines: readonly Line[];
  /** The codes this reader has ridden, or null when nobody is signed in or the records are unknown. */
  ridden: ReadonlySet<string> | null;
  riddenYearOf?: (code: string) => number | undefined;
  /** The city page's own filter, which the map reflects. */
  filter: LineFilter;
  onOpenLine?: (line: Line) => void;
  selected?: string | null;
  onSelect?: (code: string | null) => void;
}

/**
 * The geographic map's place on the city page. It holds no MapLibre: that chunk is fetched by the dynamic import
 * below, only when the reader opens the map and only when this browser can draw it. A build without
 * VITE_METRO_MAP_STYLE_URL never renders this and does not contain the map code at all (the constant is replaced
 * at build time and the import falls away with it).
 */
export function CityMapSlot(props: CityMapSlotProps) {
  if (__METRO_MAP_STYLE_URL__ === "") return null;
  return <LazyMap load={loadCityMap} props={props} frame={{ label: mapAriaLabel(props.cityName) }} unaffected="线路列表" />;
}

const loadCityMap = () => import("./CityMap");
