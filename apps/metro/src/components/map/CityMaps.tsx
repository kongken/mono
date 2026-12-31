import { useState } from "react";
import type { LineFilter } from "@kongken/map-core/geo-package";
import type { Line } from "@kongken/api-client/bff/metro/v1/catalog_pb";
import type { CityPosition } from "@/lib/city-map";
import { ViewTabs, viewPanel } from "@/components/ViewTabs";
import { CityMapSlot } from "./CityMapSlot";

type View = "schematic" | "geographic";
const views: [View, string][] = [["schematic", "示意线路图"], ["geographic", "地图"]];

export interface CityMapsProps {
  cityName: string;
  /** The city's slug: the key the geographic package is indexed by. */
  slug: string;
  schematic: string | undefined;
  position: CityPosition | null;
  /** The city's catalog lines, for the network drawn over the map. */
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
 * The city's maps: the schematic picture of the catalogue and, in a build with a map style address and for a city
 * with a position, the geographic map. With both there are two tabs and the schematic one is open first, so nothing
 * of the geographic map (its code, style, tiles or geographic package) is fetched until the reader opens it.
 */
export function CityMaps({ cityName, slug, schematic, position, lines, ridden, riddenYearOf, filter, onOpenLine, selected, onSelect }: CityMapsProps) {
  const [view, setView] = useState<View>("schematic");
  const geographic = __METRO_MAP_STYLE_URL__ !== "" && position !== null;
  if (!schematic && !geographic) return null;

  // Shown as an image only: an SVG from a URL is never inlined into the page.
  const picture = schematic ? <img src={schematic} alt={`${cityName}线路图`} className="w-full rounded-xl bg-white p-2 shadow-card" loading="lazy" /> : null;
  const map = geographic ? (
    <CityMapSlot
      cityName={cityName}
      slug={slug}
      position={position}
      lines={lines}
      ridden={ridden}
      riddenYearOf={riddenYearOf}
      filter={filter}
      onOpenLine={onOpenLine}
      selected={selected}
      onSelect={onSelect}
    />
  ) : null;
  const both = picture !== null && map !== null;

  return (
    <section className="mt-12" aria-labelledby="map-h">
      <div className="mb-3 flex flex-wrap items-center justify-between gap-3">
        <h2 id="map-h" className="font-headline text-2xl font-bold text-ink">{picture ? "线路图" : "地图"}</h2>
        {both ? <ViewTabs id="map" aria-labelledby="map-h" views={views} value={view} onChange={setView} /> : null}
      </div>
      {/* The picture has nothing to focus, so its panel takes the focus itself; the map has its own controls. */}
      {both ? <div {...viewPanel("map", view)} tabIndex={view === "schematic" ? 0 : undefined}>{view === "schematic" ? picture : map}</div> : (picture ?? map)}
    </section>
  );
}
