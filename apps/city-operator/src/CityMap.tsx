import { classifyMapError, isSlowLoad, LOAD_TIMEOUT_MS, tilesUnavailable, type TileCounts } from "@kongken/map-core/errors";
import { webgl2Available } from "@kongken/map-core/webgl";
import { latLngToCell } from "h3-js";
import { Map as GlMap, setWorkerUrl, type GeoJSONSource, type StyleSpecification } from "maplibre-gl";
import "maplibre-gl/dist/maplibre-gl.css";
// MapLibre looks for its worker next to its own chunk, which a bundler does not produce;
// emit it as a same-origin asset and say where it is.
import workerUrl from "maplibre-gl/dist/maplibre-gl-worker.mjs?url";
import { useEffect, useRef, useState } from "react";
import { hexCollection, shopCollection } from "./lib/hexes.ts";
import type { HeatMode } from "./lib/heat.ts";
import { HEX_SOURCE, SHOP_SOURCE, buildTacticalStyle, LAND } from "./lib/tacticalStyle.ts";
import { MAP_MAX_ZOOM, MAP_MIN_ZOOM, mapBounds, panBounds, type CityBox } from "./lib/view.ts";
import type { City, GameState } from "./engine/types.ts";

setWorkerUrl(workerUrl);

export type MapProblem = { text: string; retry: boolean; fatal: boolean };

/** The base style's JSON, fetched once per address; a failed fetch is forgotten so a retry asks again. */
let baseStyle: { url: string; promise: Promise<StyleSpecification> } | null = null;
function loadBaseStyle(url: string): Promise<StyleSpecification> {
  if (baseStyle?.url === url) return baseStyle.promise;
  const promise = fetch(url, { credentials: "omit" })
    .then((response) => {
      if (!response.ok) throw new Error(`style request failed (${response.status})`);
      return response.json() as Promise<StyleSpecification>;
    })
    .catch((error) => {
      if (baseStyle?.promise === promise) baseStyle = null;
      throw error;
    });
  baseStyle = { url, promise };
  return promise;
}

export interface CityMapProps {
  city: City;
  /** The box of the city (the camera is locked to it). The map is built once per city: the page gives each its own. */
  box: CityBox;
  /** The address of the base-map style, or the reason it cannot be used. */
  style: { ok: true; url: string } | { ok: false; error: string };
  game: GameState;
  mode: HeatMode;
  selected: number | null;
  /** Ask the map to centre on a cell; the number changes with every request. */
  focus: { cell: number; nonce: number } | null;
  onSelect: (cell: number | null) => void;
  onProblem: (problem: MapProblem | null) => void;
  onLoading: (loading: boolean) => void;
  retryNonce: number;
}

export function CityMap({ city, box, style, game, mode, selected, focus, onSelect, onProblem, onLoading, retryNonce }: CityMapProps) {
  const container = useRef<HTMLDivElement>(null);
  const mapRef = useRef<GlMap | null>(null);
  const latest = useRef({ city, game, mode, selected, onSelect, onProblem, onLoading });
  latest.current = { city, game, mode, selected, onSelect, onProblem, onLoading };
  const [blocked] = useState<MapProblem | null>(() => {
    if (!style.ok) return { text: `地图样式地址配置无效：${style.error}`, retry: false, fatal: true };
    if (!webgl2Available()) return { text: "此浏览器或设备无法使用 WebGL 2，地图无法显示。请更换或升级浏览器，或开启硬件加速后刷新。", retry: false, fatal: true };
    return null;
  });

  // The map (and the problem of a page that can draw none) is reported to the page once.
  useEffect(() => {
    latest.current.onProblem(blocked);
  }, [blocked]);

  useEffect(() => {
    if (blocked || !style.ok || !container.current) return;
    const element = container.current;
    const styleUrl = style.url;
    let disposed = false;
    let ready = false;
    let timer: ReturnType<typeof setTimeout> | undefined;
    let map: GlMap | null = null;
    const tiles: TileCounts = { ok: 0, failed: 0 };
    const startedAt = Date.now();
    const problem = (p: MapProblem | null) => latest.current.onProblem(p);

    latest.current.onLoading(true);
    problem(null);
    loadBaseStyle(styleUrl)
      .then((base) => {
        if (disposed) return;
        const built = buildTacticalStyle(base);
        map = new GlMap({
          container: element,
          style: built,
          bounds: mapBounds(box),
          fitBoundsOptions: { padding: { top: 150, bottom: 40, left: 20, right: 20 } },
          minZoom: MAP_MIN_ZOOM,
          maxZoom: MAP_MAX_ZOOM,
          maxBounds: panBounds(box),
          maxPitch: 0,
          attributionControl: false,
          hash: false,
          // Chinese labels are drawn by the browser's own fonts, so no font range is fetched for them.
          localIdeographFontFamily: '"PingFang SC", "Hiragino Sans GB", "Microsoft YaHei", "Noto Sans CJK SC", sans-serif',
        });
        mapRef.current = map;
        // A flat map: no rotation by drag, touch or keyboard.
        map.dragRotate.disable();
        map.touchZoomRotate.disableRotation();
        map.keyboard.disableRotation();
        map.getCanvas().setAttribute("aria-label", "城市地图");

        const vector = (id?: string) => Boolean(id && (map!.getSource(id) as { type?: string } | undefined)?.type === "vector");
        map.on("load", () => {
          ready = true;
          paint(map!);
        });
        map.on("sourcedata", (event) => {
          const data = event as unknown as { tile?: unknown; sourceId?: string };
          if (!data.tile || !vector(data.sourceId)) return;
          tiles.ok++;
          problem(null);
        });
        map.on("idle", () => {
          latest.current.onLoading(false);
          if (tilesUnavailable(tiles, { settled: true })) problem({ text: "地图瓦片加载失败，底图暂时无法显示（经营仍可继续）。请检查网络后重试。", retry: true, fatal: false });
        });
        map.on("error", (event) => {
          const data = event as unknown as { tile?: unknown; sourceId?: string; error?: { status?: unknown; name?: unknown; message?: unknown } };
          if (data.tile) {
            if (vector(data.sourceId)) {
              tiles.failed++;
              if (tilesUnavailable(tiles)) problem({ text: "地图瓦片加载失败，底图暂时无法显示（经营仍可继续）。请检查网络后重试。", retry: true, fatal: false });
            }
            return;
          }
          const kind = classifyMapError(data, { styleReady: ready });
          if (kind === "style") {
            latest.current.onLoading(false);
            problem({ text: "地图样式加载失败。请检查网络连接，稍后重试。", retry: true, fatal: true });
          } else if (kind === "resource") {
            problem({ text: "部分地图资源（字体）没有加载，文字可能不完整。", retry: true, fatal: false });
          }
        });
        map.on("click", (event) => {
          const { city: c, onSelect: select } = latest.current;
          const index = c.indexOf.get(latLngToCell(event.lngLat.lat, event.lngLat.lng, c.resolution));
          select(index ?? null);
        });
        timer = setTimeout(() => {
          if (isSlowLoad({ styleReady: ready, tilesOk: tiles.ok, elapsedMs: Date.now() - startedAt })) {
            problem({ text: "地图加载很慢，或样式、瓦片服务暂时不可用。仍在尝试加载。", retry: true, fatal: false });
          }
        }, LOAD_TIMEOUT_MS);
      })
      .catch(() => {
        if (disposed) return;
        latest.current.onLoading(false);
        problem({ text: "地图样式加载失败。请检查网络连接，稍后重试。", retry: true, fatal: true });
      });

    return () => {
      disposed = true;
      clearTimeout(timer);
      map?.remove();
      mapRef.current = null;
    };
  }, [blocked, style, retryNonce, box]);

  // The overlay follows the game: the hexagons by mode, the markers by shops, the frame by the chosen cell.
  useEffect(() => {
    const map = mapRef.current;
    if (map && map.getSource(HEX_SOURCE)) paint(map); // not isStyleLoaded(): that is false while a source is still taking the last update
  }, [city, game, mode, selected]);

  useEffect(() => {
    const map = mapRef.current;
    if (!map || !focus) return;
    const cell = city.cells[focus.cell];
    map.easeTo({ center: [cell.lng, cell.lat], zoom: Math.max(map.getZoom(), 14.2), duration: 400 });
  }, [city, focus]);

  function paint(map: GlMap) {
    const { city: c, game: g, mode: m, selected: s } = latest.current;
    (map.getSource(HEX_SOURCE) as GeoJSONSource | undefined)?.setData(hexCollection(c, g, m, s) as never);
    (map.getSource(SHOP_SOURCE) as GeoJSONSource | undefined)?.setData(shopCollection(c, g) as never);
    // What the overlay shows, for the browser tests (and for anybody inspecting the page): the canvas itself is opaque.
    const el = container.current;
    if (el) {
      el.dataset.heatMode = m;
      el.dataset.hexCount = String(c.cells.length);
      el.dataset.shopCount = String(g.shops.length);
      el.dataset.selected = s === null ? "" : c.cells[s].h3;
    }
  }

  return <div className="map" ref={container} style={{ background: LAND }} data-testid="map" />;
}
