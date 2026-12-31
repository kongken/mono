import type { Map as GlMap } from "maplibre-gl";
import { GEO_NOTE, GEO_NOTE_PLAIN, geoPackageUrl, planLinePaint, type LineFilter } from "@kongken/map-core/geo-package";
import { useCallback, useEffect, useMemo, useRef, useState } from "react";
import type { Line } from "@kongken/api-client/bff/metro/v1/catalog_pb";
import { MAP_FIT_PADDING, MAP_INITIAL_ZOOM, MAP_MAX_ZOOM, MAP_MIN_ZOOM, mapAriaLabel, type CityPosition } from "@/lib/city-map";
import { formatKm, yearOf } from "@/lib/format";
import { statusLabel } from "@/lib/status";
import { LineBadge, readableOn } from "@/components/extras";
import { Button } from "@kongken/ui/button";
import { BaseMapStatus, useBaseMap } from "./BaseMap";
import { MapFrame, MapStrip } from "./MapParts";
import { focusGeoLine, geoOverlayInstalled, installGeoOverlay, lineCodeAt, paintCity, paintGeoOverlay, type PaintedCity } from "./geo-layers";
import { useGeoOverlay, type Overlay } from "./useGeoOverlay";

/** What the overlay's own strip says while the network is not drawn. */
function overlayStrip(overlay: Overlay, cityName: string): { text: string; tone: "info" | "busy" | "alert"; retry?: () => void } | null {
  switch (overlay.state) {
    case "loading":
      return { text: `正在读取${cityName}的地理线网…`, tone: "busy" };
    case "error":
      return { text: `${overlay.error ?? "地理线网没有加载成功"}。底图仍可浏览，下方线路列表不受影响。`, tone: "alert", retry: overlay.retry };
    case "absent":
      return { text: "地理包里没有这座城市的线网，这里只有底图；下方线路列表不受影响。", tone: "info" };
    default:
      return null;
  }
}

export interface CityMapProps {
  cityName: string;
  /** The city's slug: the key the geographic package is indexed by. */
  slug: string;
  position: CityPosition;
  /** The city's catalog lines: the overlay's colours and names come from here, never from OpenStreetMap. */
  lines: readonly Line[];
  /** The codes this reader has ridden, or null when nobody is signed in or the records are unknown. */
  ridden: ReadonlySet<string> | null;
  /** The year of a ridden line, when the records have one. */
  riddenYearOf?: (code: string) => number | undefined;
  /** The city page's own filter, which the map reflects. */
  filter: LineFilter;
  /** Open the ride editor for a line, as the list's own button does. */
  onOpenLine?: (line: Line) => void;
  /** The page's selected line, if it has one: the map keeps it highlighted. */
  selected?: string | null;
  /** Called when the map selects a line, so the page can react to it. */
  onSelect?: (code: string | null) => void;
}

/**
 * The city on a vector base map and — in a build that names a geographic package — the city's real line network
 * drawn over it.
 *
 * The base map and the package are two different Produced Works of OpenStreetMap, so each keeps its own credit line.
 * The base map itself, with its requests and its failures, is `useBaseMap`; the package is read with
 * `credentials: "omit"` in `@kongken/map-core/geo-fetch`. When the package fails, the base map stays usable and a
 * strip says what could not be read, with a retry of its own.
 */
export default function CityMap({ cityName, slug, position, lines, ridden, riddenYearOf, filter, onOpenLine, selected, onSelect }: CityMapProps) {
  const base = useBaseMap({ position, zoom: MAP_INITIAL_ZOOM, minZoom: MAP_MIN_ZOOM, maxZoom: MAP_MAX_ZOOM, title: mapAriaLabel(cityName) });
  const { map } = base;
  const [hovered, setHovered] = useState<string | null>(null);

  const overlay = useGeoOverlay({ base: __METRO_GEO_BASE_URL__, slug, position });
  const painted = useMemo<PaintedCity | null>(() => {
    if (!overlay.city) return null;
    const colors = new Map(lines.map((line) => [line.code, line.color]));
    const plan = planLinePaint(overlay.city.lines.map((line) => line.code), new Set(colors.keys()), { ridden, filter });
    return paintCity(overlay.city, plan, (code) => colors.get(code), ridden !== null);
  }, [overlay.city, lines, ridden, filter]);

  // The overlay's layers exist only while the style does; MapLibre can load a style again on its own, and that takes
  // every layer with it, so they are installed from the style's own event as well as from here.
  useEffect(() => {
    if (!map) return;
    const install = () => {
      if (!map.getStyle()) return;
      installGeoOverlay(map);
      if (painted) paintGeoOverlay(map, painted);
    };
    if (map.isStyleLoaded()) install();
    map.on("style.load", install);
    return () => {
      map.off("style.load", install);
    };
  }, [map, painted]);

  // Repaint on every change of the network, the ride set or the page's filter. The source keeps the layer order, so a
  // change never reorders the bands and the ridden line stays on top.
  useEffect(() => {
    if (!map || !geoOverlayInstalled(map)) return;
    paintGeoOverlay(map, painted ?? { lines: [], stations: [] });
  }, [map, painted]);

  // Fit the city's network once it is read: the document's own extent, then the manifest's, then the position the map
  // already opened on. A city whose catalog centre sits away from its lines (Macau, Jinhua) opens on the lines. A new
  // map (a retry, a new style) fits again; the same map never re-fits, so a reader who pans away keeps their view.
  const fitted = useRef<{ map: GlMap; snapshot: string | undefined } | null>(null);
  useEffect(() => {
    if (!map || !overlay.extent) return;
    if (fitted.current?.map === map && fitted.current.snapshot === overlay.manifest?.snapshot) return;
    const [west, south, east, north] = overlay.extent;
    fitted.current = { map, snapshot: overlay.manifest?.snapshot };
    map.fitBounds([[west, south], [east, north]], { padding: MAP_FIT_PADDING, maxZoom: MAP_MAX_ZOOM, duration: 0 });
  }, [map, overlay.extent, overlay.manifest?.snapshot]);

  const byCode = useMemo(() => new Map(lines.map((line) => [line.code, line])), [lines]);
  const focus = useCallback((code: string | null) => {
    if (!map || !painted) return;
    const line = code ? painted.lines.find((l) => l.code === code) : undefined;
    focusGeoLine(map, line);
    map.getCanvas().style.cursor = line ? "pointer" : "";
  }, [map, painted]);

  // The line under the pointer, and the one the reader picked: the page's own selection wins over the hover.
  const highlighted = selected ?? hovered;
  useEffect(() => {
    focus(highlighted);
  }, [focus, highlighted]);

  useEffect(() => {
    if (!map || !painted) return;
    const onMove = (event: { point: { x: number; y: number } }) => setHovered(lineCodeAt(map, event.point));
    const onClick = (event: { point: { x: number; y: number } }) => {
      const code = lineCodeAt(map, event.point);
      if (code) onSelect?.(code);
    };
    const onOut = () => setHovered(null);
    map.on("mousemove", onMove);
    map.on("click", onClick);
    map.on("mouseout", onOut);
    return () => {
      map.off("mousemove", onMove);
      map.off("click", onClick);
      map.off("mouseout", onOut);
    };
  }, [map, painted, onSelect]);

  const picked = highlighted ? byCode.get(highlighted) : undefined;
  const strip = overlayStrip(overlay, cityName);
  const drawn = overlay.state === "drawn" && painted !== null;
  const credit = drawn && overlay.manifest
    ? { text: overlay.manifest.attribution, url: noticeUrl(overlay.manifest.notice), testId: "city-map-geo-credit" }
    : undefined;
  // What the overlay actually drew, as `code:tier:colour` triples. It is small (a city has tens of lines), it is the
  // same join the map makes, and it lets a test — or someone supporting a report — see what the map believed without
  // reaching into MapLibre's internals.
  const bands = painted ? painted.lines.map((line) => `${line.code}:${line.tier}:${line.style.color}`).join(" ") : "";

  return (
    <MapFrame label={mapAriaLabel(cityName)} state={base.state} note={drawn ? GEO_NOTE : GEO_NOTE_PLAIN} credit={credit}>
      {/* MapLibre's stylesheet sets `position: relative` on the element it draws into, so this wrapper fills the frame. */}
      <div className="absolute inset-0">
        <div ref={base.container} className="size-full" data-testid="city-map-canvas" data-cooperative-gestures={String(base.coarse)} data-overlay={overlay.state} data-bands={bands} />
      </div>
      {picked ? (
        <LineBar
          line={picked}
          ridden={ridden?.has(picked.code) ?? false}
          year={riddenYearOf?.(picked.code)}
          onOpen={onOpenLine ? () => onOpenLine(picked) : undefined}
          onClose={() => onSelect?.(null)}
        />
      ) : null}
      {strip ? <MapStrip tone={strip.tone} onRetry={strip.retry} testId="city-map-geo-strip">{strip.text}</MapStrip> : null}
      <BaseMapStatus base={base} />
    </MapFrame>
  );
}

/** The package's NOTICE, when the manifest names one: the licence text a reader can open. */
function noticeUrl(notice: string | undefined): string | undefined {
  const base = __METRO_GEO_BASE_URL__;
  if (!notice || !base) return undefined;
  return geoPackageUrl(base, notice) ?? undefined;
}

/** The line a reader is pointing at or has picked: what it is, whether it is ridden, and the way to its editor. */
function LineBar({ line, ridden, year, onOpen, onClose }: { line: Line; ridden: boolean; year?: number; onOpen?: () => void; onClose: () => void }) {
  const opened = yearOf(line.commencedOn);
  return (
    <div className="absolute inset-x-0 top-0 flex items-center gap-3 bg-surface-lowest/95 px-3 py-2 shadow-float" data-testid="city-map-line-bar" role="status">
      <LineBadge color={line.color} label={line.number ? String(line.number) : line.code} />
      <div className="min-w-0 flex-1">
        <p className="truncate text-sm font-semibold text-ink">{line.name}</p>
        <p className="truncate text-xs text-on-variant">
          {[line.code, statusLabel(line.status), `${line.stations} 站`, formatKm(line.lengthKm), opened ? `${opened} 年开通` : ""].filter(Boolean).join(" · ")}
        </p>
      </div>
      <span
        className="shrink-0 rounded-full px-2 py-0.5 font-code text-[11px] font-medium"
        style={{ backgroundColor: ridden ? line.color : "#eff4ff", color: ridden ? readableOn(line.color) : "#414844" }}
        data-testid="city-map-line-state"
      >
        {ridden ? (year ? `已坐过 · ${year} 年` : "已坐过") : "未坐过"}
      </span>
      {onOpen ? <Button size="sm" variant="outline" className="h-8 shrink-0" onClick={onOpen} data-testid="city-map-line-open">足迹</Button> : null}
      <button type="button" onClick={onClose} className="shrink-0 px-1 text-lg leading-none text-on-variant hover:text-ink" aria-label="关闭线路信息" data-testid="city-map-line-close">×</button>
    </div>
  );
}
