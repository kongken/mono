import { Map as GlMap, setWorkerUrl, type RequestParameters } from "maplibre-gl";
// The stylesheet travels inside this chunk. As a file of its own it could fail while the script loads, and Vite does
// not ask for a failed stylesheet again, so a retry would draw an unstyled map.
import mapCss from "maplibre-gl/dist/maplibre-gl.css?inline";
// MapLibre looks for its worker next to its own chunk, which a bundler does not produce; emit it as a same-origin
// static asset and say where it is.
import workerUrl from "maplibre-gl/dist/maplibre-gl-worker.mjs?url";
import { classifyMapError, isSlowLoad, LOAD_TIMEOUT_MS, tilesUnavailable, type TileCounts } from "@kongken/map-core/errors";
import { anonymousRequest } from "@kongken/map-core/request";
import { useEffect, useRef, useState } from "react";
import { MAP_INITIAL_ZOOM, MAP_MAX_ZOOM, MAP_MIN_ZOOM, mapLocale, type CityPosition } from "@/lib/city-map";
import { MapFrame, MapNotice, type MapState } from "./MapParts";

setWorkerUrl(workerUrl);
const sheet = document.createElement("style");
sheet.textContent = mapCss;
document.head.append(sheet);

type Failure = { title: string; text: string };

const STYLE_FAILED: Failure = { title: "地图样式没有加载成功", text: "地图样式服务暂时不可用或网络不通。没有切换到任何其他地图；可以重试。" };
const TILES_FAILED: Failure = { title: "地图瓦片没有加载成功", text: "地图瓦片服务暂时不可用或网络不通，地图内容无法显示。没有切换到任何其他地图；可以重试。" };
const CONTEXT_LOST: Failure = { title: "地图的 WebGL 上下文丢失了", text: "浏览器收回了绘图资源，地图无法继续显示。可以重试重新创建地图。" };
const START_FAILED: Failure = { title: "地图无法启动", text: "这个浏览器没能创建地图。可以重试；线路列表不受影响。" };

/**
 * The city on a vector base map, from the style address of the build. Every request is anonymous (the session
 * Cookie of the BFF or OzID never reaches the tile host), MapLibre's own attribution control is off because the
 * frame shows the full credit itself, and when the style or the tiles fail the frame says so and offers a retry;
 * it never switches to another map.
 */
export default function CityMap({ cityName, position }: { cityName: string; position: CityPosition }) {
  const [attempt, setAttempt] = useState(0);
  const [state, setState] = useState<MapState>("loading");
  const [failure, setFailure] = useState<Failure | null>(null);
  const [note, setNote] = useState(false);
  const container = useRef<HTMLDivElement>(null);
  const [coarse] = useState(() => window.matchMedia("(pointer: coarse)").matches);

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
    let map: GlMap | null = null;
    const tiles: TileCounts = { ok: 0, failed: 0 };
    // Tiles the host answered with 404. MapLibre loads them empty and reports no error.
    let missing = 0;

    const stop = () => {
      live = false;
      clearTimeout(timer);
      map?.remove();
      map = null;
    };
    // The map is torn down on a failure so it asks for nothing more; the notice replaces it.
    const fail = (next: Failure) => {
      if (!live) return;
      stop();
      setFailure(next);
      setState("error");
    };

    try {
      map = new GlMap({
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
    const current = map;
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
    return stop;
  }, [attempt, latitude, longitude, cityName, coarse]);

  return (
    <MapFrame cityName={cityName} state={state}>
      {/* MapLibre's stylesheet sets `position: relative` on the element it draws into, so this wrapper fills the frame. */}
      <div className="absolute inset-0">
        <div ref={container} className="size-full" data-testid="city-map-canvas" data-cooperative-gestures={String(coarse)} />
      </div>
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
