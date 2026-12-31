import { Map as GlMap, setWorkerUrl, type RequestParameters } from "maplibre-gl";
// The stylesheet travels inside this chunk. As a file of its own it could fail while the script loads, and Vite does
// not ask for a failed stylesheet again, so a retry would draw an unstyled map.
import mapCss from "maplibre-gl/dist/maplibre-gl.css?inline";
// MapLibre looks for its worker next to its own chunk, which a bundler does not produce; emit it as a same-origin
// static asset and say where it is.
import workerUrl from "maplibre-gl/dist/maplibre-gl-worker.mjs?url";
import { classifyMapError, isSlowLoad, LOAD_TIMEOUT_MS, tilesUnavailable, type TileCounts } from "@kongken/map-core/errors";
import { anonymousRequest } from "@kongken/map-core/request";
import { GEO_NOTE, GEO_NOTE_PLAIN, geoPackageUrl, planLinePaint, type LineFilter } from "@kongken/map-core/geo-package";
import { useCallback, useEffect, useMemo, useRef, useState } from "react";
import type { Line } from "@kongken/api-client/bff/metro/v1/catalog_pb";
import { MAP_FIT_PADDING, MAP_INITIAL_ZOOM, MAP_MAX_ZOOM, MAP_MIN_ZOOM, mapLocale, type CityPosition } from "@/lib/city-map";
import { formatKm, yearOf } from "@/lib/format";
import { statusLabel } from "@/lib/status";
import { LineBadge, readableOn } from "@/components/extras";
import { Button } from "@kongken/ui/button";
import { MapFrame, MapNotice, MapStrip, type MapState } from "./MapParts";
import { focusGeoLine, geoOverlayInstalled, installGeoOverlay, lineCodeAt, paintCity, paintGeoOverlay, type PaintedCity } from "./geo-layers";
import { useGeoOverlay, type Overlay } from "./useGeoOverlay";

setWorkerUrl(workerUrl);
const sheet = document.createElement("style");
sheet.textContent = mapCss;
document.head.append(sheet);

type Failure = { title: string; text: string };

const STYLE_FAILED: Failure = { title: "地图样式没有加载成功", text: "地图样式服务暂时不可用或网络不通。没有切换到任何其他地图；可以重试。" };
const TILES_FAILED: Failure = { title: "地图瓦片没有加载成功", text: "地图瓦片服务暂时不可用或网络不通，地图内容无法显示。没有切换到任何其他地图；可以重试。" };
const CONTEXT_LOST: Failure = { title: "地图的 WebGL 上下文丢失了", text: "浏览器收回了绘图资源，地图无法继续显示。可以重试重新创建地图。" };
const START_FAILED: Failure = { title: "地图无法启动", text: "这个浏览器没能创建地图。可以重试；线路列表不受影响。" };

/** What the overlay's own strip says while the network is not drawn. */
function overlayStrip(overlay: Overlay, cityName: string): { text: string; tone: "info" | "alert"; retry?: () => void } | null {
  switch (overlay.state) {
    case "loading":
      return { text: `正在读取${cityName}的地理线网…`, tone: "info" };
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
 * Every request is anonymous: the base map's through `transformRequest`, the package's through `credentials: "omit"`
 * in `@kongken/map-core/geo-fetch`. MapLibre's own attribution control is off because the frame writes the credits
 * itself. When the style or the tiles fail the frame says so and offers a retry; it never switches to another map.
 * When the package fails, the base map stays usable and a strip says what could not be read, with a retry of its own.
 */
export default function CityMap({ cityName, slug, position, lines, ridden, riddenYearOf, filter, onOpenLine, selected, onSelect }: CityMapProps) {
  const [attempt, setAttempt] = useState(0);
  const [state, setState] = useState<MapState>("loading");
  const [failure, setFailure] = useState<Failure | null>(null);
  const [note, setNote] = useState(false);
  // The map instance, in state because the overlay's effects must re-run against a new one and never against a
  // removed map: it changes exactly when a map is created or torn down.
  const [map, setMap] = useState<GlMap | null>(null);
  const [hovered, setHovered] = useState<string | null>(null);
  const container = useRef<HTMLDivElement>(null);
  const [coarse] = useState(() => window.matchMedia("(pointer: coarse)").matches);

  const overlay = useGeoOverlay({ base: __METRO_GEO_BASE_URL__, slug, position });
  const painted = useMemo<PaintedCity | null>(() => {
    if (!overlay.city) return null;
    const colors = new Map(lines.map((line) => [line.code, line.color]));
    const plan = planLinePaint(overlay.city.lines.map((line) => line.code), new Set(colors.keys()), { ridden, filter });
    return paintCity(overlay.city, plan, (code) => colors.get(code), ridden !== null);
  }, [overlay.city, lines, ridden, filter]);

  const retry = () => {
    setFailure(null);
    setNote(false);
    setState("loading");
    setAttempt((n) => n + 1);
  };

  const { latitude, longitude } = position;
  useEffect(() => {
    const element = container.current;
    if (!element) return;
    let live = true;
    let styleReady = false;
    let timer: ReturnType<typeof setTimeout> | undefined;
    let instance: GlMap | null = null;
    const tiles: TileCounts = { ok: 0, failed: 0 };
    // Tiles the host answered with 404. MapLibre loads them empty and reports no error.
    let missing = 0;

    const stop = () => {
      live = false;
      clearTimeout(timer);
      instance?.remove();
      instance = null;
    };
    // The map is torn down on a failure so it asks for nothing more; the notice replaces it.
    const fail = (next: Failure) => {
      if (!live) return;
      stop();
      setFailure(next);
      setState("error");
      setMap(null);
    };

    try {
      instance = new GlMap({
        container: element,
        style: __METRO_MAP_STYLE_URL__,
        center: [longitude, latitude],
        zoom: MAP_INITIAL_ZOOM,
        minZoom: MAP_MIN_ZOOM,
        maxZoom: MAP_MAX_ZOOM,
        maxPitch: 0,
        attributionControl: false,
        hash: false,
        // A touch screen scrolls the page with one finger and moves the map with two.
        cooperativeGestures: coarse,
        locale: mapLocale(cityName),
        transformRequest: (url) => anonymousRequest(url) as unknown as RequestParameters,
        // CJK labels use the browser's own fonts, so no font range is fetched for them.
        localIdeographFontFamily: '"PingFang SC", "Hiragino Sans GB", "Microsoft YaHei", "Noto Sans CJK SC", sans-serif',
      });
    } catch {
      queueMicrotask(() => fail(START_FAILED));
      return stop;
    }
    const current = instance;
    // The map is an external system this effect creates; publishing it lets the overlay's own effects attach to it
    // (and detach when it is torn down). There is no render-time equivalent: the instance only exists after mount.
    // eslint-disable-next-line react/set-state-in-effect
    setMap(current);
    current.dragRotate.disable();
    current.touchZoomRotate.disableRotation();
    current.keyboard.disableRotation();

    const vector = (id?: string) => Boolean(id && (current.getSource(id) as { type?: string } | undefined)?.type === "vector");
    timer = setTimeout(() => {
      if (live && isSlowLoad({ styleReady, tilesOk: tiles.ok, elapsedMs: LOAD_TIMEOUT_MS })) setState("slow");
    }, LOAD_TIMEOUT_MS);

    current.on("style.load", () => {
      styleReady = true;
    });
    current.on("sourcedata", (event) => {
      const data = event as unknown as { tile?: { latestFeatureIndex?: unknown }; sourceId?: string };
      if (!live || !data.tile || !vector(data.sourceId)) return;
      // Only a tile that was really answered has a feature index, even when it holds no features.
      if (!data.tile.latestFeatureIndex) {
        missing++;
        return;
      }
      tiles.ok++;
      setState("ready");
    });
    current.on("idle", () => {
      if (!live) return;
      // Some tiles may be missing at the edge of a tileset; none at all means there is nothing to show.
      if (tilesUnavailable({ ok: tiles.ok, failed: tiles.failed + missing }, { settled: true })) return fail(TILES_FAILED);
      if (styleReady) setState("ready");
    });
    current.on("error", (event) => {
      if (!live) return;
      const data = event as unknown as { tile?: unknown; sourceId?: string; error?: { status?: unknown; name?: unknown; message?: unknown } };
      const kind = classifyMapError(data, { styleReady });
      if (kind === "tile") {
        // One missing tile is not a reason to alarm anybody; every tile failing is.
        if (!vector(data.sourceId)) return;
        tiles.failed++;
        if (tilesUnavailable(tiles)) fail(TILES_FAILED);
      } else if (kind === "style") {
        fail(STYLE_FAILED);
      } else if (kind === "source") {
        // The tile source's own description did not load: it will never deliver a tile.
        if (vector(data.sourceId) && tiles.ok === 0) fail(TILES_FAILED);
      } else if (kind === "resource") {
        setNote(true);
      }
    });
    current.getCanvas().addEventListener("webglcontextlost", () => fail(CONTEXT_LOST));
    return () => {
      setMap(null);
      stop();
    };
  }, [attempt, latitude, longitude, cityName, coarse]);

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
    <MapFrame cityName={cityName} state={state} note={drawn ? GEO_NOTE : GEO_NOTE_PLAIN} credit={credit}>
      {/* MapLibre's stylesheet sets `position: relative` on the element it draws into, so this wrapper fills the frame. */}
      <div className="absolute inset-0">
        <div ref={container} className="size-full" data-testid="city-map-canvas" data-cooperative-gestures={String(coarse)} data-overlay={overlay.state} data-bands={bands} />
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
      {failure ? (
        <MapNotice title={failure.title} alert onRetry={retry}>{failure.text}</MapNotice>
      ) : state === "loading" ? (
        <MapNotice title="地图加载中…" />
      ) : state === "slow" ? (
        <MapNotice title="地图加载得比较慢" onRetry={retry}>样式或瓦片服务响应很慢，仍在尝试加载。也可以现在重试。</MapNotice>
      ) : note ? (
        <p role="status" className="absolute inset-x-0 bottom-0 bg-surface-lowest px-3 py-2 text-xs text-on-variant">部分地图资源（字体或图标）没有加载，文字可能不完整。</p>
      ) : null}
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
