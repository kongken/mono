import { Map as GlMap, setWorkerUrl, type RequestParameters } from "maplibre-gl";
// The stylesheet travels inside this chunk. As a file of its own it could fail while the script loads, and Vite does
// not ask for a failed stylesheet again, so a retry would draw an unstyled map.
import mapCss from "maplibre-gl/dist/maplibre-gl.css?inline";
// MapLibre looks for its worker next to its own chunk, which a bundler does not produce; emit it as a same-origin
// static asset and say where it is.
import workerUrl from "maplibre-gl/dist/maplibre-gl-worker.mjs?url";
import { useEffect, useRef, useState, type RefObject } from "react";
import { classifyMapError, isSlowLoad, LOAD_TIMEOUT_MS, tilesUnavailable, type TileCounts } from "@kongken/map-core/errors";
import { anonymousRequest } from "@kongken/map-core/request";
import { mapLocale, type CityPosition } from "@/lib/city-map";
import { MapNotice, type MapState } from "./MapParts";

setWorkerUrl(workerUrl);
const sheet = document.createElement("style");
sheet.textContent = mapCss;
document.head.append(sheet);

type Failure = { title: string; text: string };

const STYLE_FAILED: Failure = { title: "地图样式没有加载成功", text: "地图样式服务暂时不可用或网络不通。没有切换到任何其他地图；可以重试。" };
const TILES_FAILED: Failure = { title: "地图瓦片没有加载成功", text: "地图瓦片服务暂时不可用或网络不通，地图内容无法显示。没有切换到任何其他地图；可以重试。" };
const CONTEXT_LOST: Failure = { title: "地图的 WebGL 上下文丢失了", text: "浏览器收回了绘图资源，地图无法继续显示。可以重试重新创建地图。" };
const START_FAILED: Failure = { title: "地图无法启动", text: "这个浏览器没能创建地图。可以重试；页面上的列表不受影响。" };

export interface BaseMapOptions {
  /** Where the map opens; what is drawn on it may then move the view. */
  position: CityPosition;
  zoom: number;
  minZoom: number;
  maxZoom: number;
  /** The accessible name of the map. */
  title: string;
}

export interface BaseMap {
  /** The element MapLibre draws into. */
  container: RefObject<HTMLDivElement | null>;
  /** The live map, or null before it exists and after it failed. */
  map: GlMap | null;
  state: MapState;
  failure: Failure | null;
  /** Some font or icon did not load, so labels may be incomplete. */
  incomplete: boolean;
  /** Whether the pointer is a finger, for which the map holds back one-finger gestures. */
  coarse: boolean;
  retry: () => void;
}

/**
 * The vector base map every map of this application is drawn on: its creation, its anonymous requests, and what a
 * failure means. Every request goes through `transformRequest` without credentials. When the style or the tiles fail
 * it says so and offers a retry; it never switches to another map. MapLibre's own attribution control is off because
 * the frame writes the credits itself.
 */
export function useBaseMap({ position, zoom, minZoom, maxZoom, title }: BaseMapOptions): BaseMap {
  const [attempt, setAttempt] = useState(0);
  const [state, setState] = useState<MapState>("loading");
  const [failure, setFailure] = useState<Failure | null>(null);
  const [incomplete, setIncomplete] = useState(false);
  // The map instance, in state because the effects that draw on it must re-run against a new one and never against a
  // removed map: it changes exactly when a map is created or torn down.
  const [map, setMap] = useState<GlMap | null>(null);
  const container = useRef<HTMLDivElement>(null);
  const [coarse] = useState(() => window.matchMedia("(pointer: coarse)").matches);

  const retry = () => {
    setFailure(null);
    setIncomplete(false);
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
        zoom,
        minZoom,
        maxZoom,
        maxPitch: 0,
        attributionControl: false,
        hash: false,
        // A touch screen scrolls the page with one finger and moves the map with two.
        cooperativeGestures: coarse,
        locale: mapLocale(title),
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
        setIncomplete(true);
      }
    });
    current.getCanvas().addEventListener("webglcontextlost", () => fail(CONTEXT_LOST));
    return () => {
      setMap(null);
      stop();
    };
  }, [attempt, latitude, longitude, zoom, minZoom, maxZoom, title, coarse]);

  return { container, map, state, failure, incomplete, coarse, retry };
}

/** What the reader is told while the base map loads, is slow or has failed, over the map's own frame. */
export function BaseMapStatus({ base }: { base: BaseMap }) {
  if (base.failure) return <MapNotice title={base.failure.title} alert onRetry={base.retry}>{base.failure.text}</MapNotice>;
  if (base.state === "loading") return <MapNotice title="地图加载中…" />;
  if (base.state === "slow") return <MapNotice title="地图加载得比较慢" onRetry={base.retry}>样式或瓦片服务响应很慢，仍在尝试加载。也可以现在重试。</MapNotice>;
  if (base.incomplete) return <p role="status" className="absolute inset-x-0 bottom-0 bg-surface-lowest px-3 py-2 text-xs text-on-variant">部分地图资源（字体或图标）没有加载，文字可能不完整。</p>;
  return null;
}
