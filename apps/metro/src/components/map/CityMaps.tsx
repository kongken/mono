import { useRef, useState, type KeyboardEvent } from "react";
import { cn } from "@kongken/ui/utils";
import type { LineFilter } from "@kongken/map-core/geo-package";
import type { Line } from "@kongken/api-client/bff/metro/v1/catalog_pb";
import type { CityPosition } from "@/lib/city-map";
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
  const tabs = useRef<Partial<Record<View, HTMLButtonElement | null>>>({});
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

  // Two tabs: any arrow goes to the other one.
  const onKeyDown = (e: KeyboardEvent) => {
    const next: View | undefined =
      e.key === "ArrowLeft" || e.key === "ArrowRight" ? (view === "schematic" ? "geographic" : "schematic") : e.key === "Home" ? "schematic" : e.key === "End" ? "geographic" : undefined;
    if (!next) return;
    e.preventDefault();
    setView(next);
    tabs.current[next]?.focus();
  };

  return (
    <section className="mt-12" aria-labelledby="map-h">
      <div className="mb-3 flex flex-wrap items-center justify-between gap-3">
        <h2 id="map-h" className="font-headline text-2xl font-bold text-ink">{picture ? "线路图" : "地图"}</h2>
        {both ? (
          <div role="tablist" aria-labelledby="map-h" className="flex gap-1 rounded-full bg-surface-high p-1" onKeyDown={onKeyDown}>
            {views.map(([key, label]) => (
              <button
                key={key}
                ref={(el) => { tabs.current[key] = el; }}
                type="button"
                role="tab"
                id={`map-tab-${key}`}
                aria-selected={view === key}
                aria-controls="map-panel"
                tabIndex={view === key ? 0 : -1}
                onClick={() => setView(key)}
                className={cn("min-h-11 rounded-full px-3.5 py-2 text-sm font-semibold transition-colors", view === key ? "bg-deep text-white" : "text-on-variant hover:text-ink")}
              >
                {label}
              </button>
            ))}
          </div>
        ) : null}
      </div>
      {both ? <div role="tabpanel" id="map-panel" aria-labelledby={`map-tab-${view}`}>{view === "schematic" ? picture : map}</div> : (picture ?? map)}
    </section>
  );
}
