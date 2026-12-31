import { Map as GlMap, setWorkerUrl, type RequestParameters } from "maplibre-gl";
import "maplibre-gl/dist/maplibre-gl.css";
// MapLibre looks for its worker next to its own chunk, which a bundler does not produce; emit it as a same-origin
// static asset and say where it is.
import workerUrl from "maplibre-gl/dist/maplibre-gl-worker.mjs?url";
import { classifyMapError, isSlowLoad, LOAD_TIMEOUT_MS, tilesUnavailable, type TileCounts } from "@kongken/map-core/errors";
import { anonymousRequest } from "@kongken/map-core/request";
import { useCallback, useEffect, useRef, useState } from "react";
import {
  AIRPORT_HALO_LAYER_ID,
  AIRPORT_POINT_LAYER_ID,
  AIRPORT_SOURCE_ID,
  airportReferencePoint,
  MAP_INITIAL_ZOOM,
  MAP_MAX_ZOOM,
  MAP_MIN_ZOOM,
  mapLocale,
} from "@/lib/airport-map";
import type { Airport } from "@/lib/airport";
import { MapNotice, MapSection, type MapState } from "./MapParts";

setWorkerUrl(workerUrl);

type Failure = { title: string; text: string };

const STYLE_FAILED: Failure = { title: "地图样式没有加载成功", text: "地图样式服务暂时不可用或网络不通。没有切换到任何其他地图；可以重试。" };
const TILES_FAILED: Failure = { title: "地图瓦片没有加载成功", text: "地图瓦片服务暂时不可用或网络不通，地图内容无法显示。没有切换到任何其他地图；可以重试。" };
const CONTEXT_LOST: Failure = { title: "地图的 WebGL 上下文丢失了", text: "浏览器收回了绘图资源，地图无法继续显示。可以重试重新创建地图。" };
const START_FAILED: Failure = { title: "地图无法启动", text: "这个浏览器没能创建地图。可以重试；上面的机场资料不受影响。" };

/** A CSS variable of the token file (src/styles/tokens.css), read where the page is drawn so the dark scheme follows. */
function token(name: string): string {
  return getComputedStyle(document.documentElement).getPropertyValue(name).trim();
}

/** The marker: a soft halo and a solid point, painted from the Pigment Mist tokens. Colours are not written here. */
function paintMarker(map: GlMap): string {
  const point = token("--pm-slate");
  const rim = token("--pm-surface");
  if (!map.getLayer(AIRPORT_POINT_LAYER_ID)) return point;
  map.setPaintProperty(AIRPORT_HALO_LAYER_ID, "circle-color", point);
  map.setPaintProperty(AIRPORT_POINT_LAYER_ID, "circle-color", point);
  map.setPaintProperty(AIRPORT_POINT_LAYER_ID, "circle-stroke-color", rim);
  return point;
}

function addMarker(map: GlMap, airport: Pick<Airport, "iataCode" | "icaoCode" | "name" | "latitudeDeg" | "longitudeDeg">) {
  map.addSource(AIRPORT_SOURCE_ID, { type: "geojson", data: airportReferencePoint(airport) });
  map.addLayer({ id: AIRPORT_HALO_LAYER_ID, type: "circle", source: AIRPORT_SOURCE_ID, paint: { "circle-radius": 16, "circle-opacity": 0.22 } });
  map.addLayer({ id: AIRPORT_POINT_LAYER_ID, type: "circle", source: AIRPORT_SOURCE_ID, paint: { "circle-radius": 7, "circle-stroke-width": 2 } });
}

/**
 * The airport on a vector base map: an OpenFreeMap-style address from the build, the catalogue position as one
 * client-side GeoJSON point, zoom capped at {@link MAP_MAX_ZOOM}. Every request is anonymous (no cookies), the
 * default attribution control is off because the page shows the full credit itself, and when the style or the
 * tiles fail the block says so and offers a retry; it never switches to another map.
 */
export default function AirportMap({ airport }: { airport: Airport }) {
  const [attempt, setAttempt] = useState(0);
  const [state, setState] = useState<MapState>("loading");
  const [failure, setFailure] = useState<Failure | null>(null);
  const [note, setNote] = useState(false);
  const [markerColor, setMarkerColor] = useState("");
  const container = useRef<HTMLDivElement>(null);
  const coarse = typeof window.matchMedia === "function" && window.matchMedia("(pointer: coarse)").matches;

  const retry = useCallback(() => {
    setFailure(null);
    setNote(false);
    setState("loading");
    setAttempt((n) => n + 1);
  }, []);

  const { latitudeDeg, longitudeDeg, iataCode, icaoCode, name } = airport;
  useEffect(() => {
    const element = container.current;
    if (!element) return;
    let live = true;
    // Set only when the effect is cleaned up (not when the map is torn down after a failure).
    let disposed = false;
    let styleReady = false;
    const tiles: TileCounts = { ok: 0, failed: 0 };
    let timer: ReturnType<typeof setTimeout> | undefined;
    let map: GlMap | null = null;

    const stop = () => {
      live = false;
      clearTimeout(timer);
      scheme?.removeEventListener("change", recolor);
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
    const recolor = () => {
      if (map) setMarkerColor(paintMarker(map));
    };
    const scheme = typeof window.matchMedia === "function" ? window.matchMedia("(prefers-color-scheme: dark)") : null;

    try {
      map = new GlMap({
        container: element,
        style: __FLIGHT_MAP_STYLE_URL__,
        center: [longitudeDeg, latitudeDeg],
        zoom: MAP_INITIAL_ZOOM,
        minZoom: MAP_MIN_ZOOM,
        maxZoom: MAP_MAX_ZOOM,
        maxPitch: 0,
        attributionControl: false,
        hash: false,
        // A touch screen scrolls the page with one finger and moves the map with two.
        cooperativeGestures: coarse,
        locale: mapLocale({ iataCode, name }),
        transformRequest: (url) => anonymousRequest(url) as unknown as RequestParameters,
        // CJK labels use the browser's own fonts, so no font range is fetched for them.
        localIdeographFontFamily: '"PingFang SC", "Hiragino Sans GB", "Microsoft YaHei", "Noto Sans CJK SC", sans-serif',
      });
    } catch {
      map = null;
      queueMicrotask(() => {
        if (disposed) return;
        setFailure(START_FAILED);
        setState("error");
      });
      return () => {
        disposed = true;
        stop();
      };
    }
    const current = map;
    current.dragRotate.disable();
    current.touchZoomRotate.disableRotation();
    current.keyboard.disableRotation();
    scheme?.addEventListener("change", recolor);

    const vector = (id?: string) => Boolean(id && (current.getSource(id) as { type?: string } | undefined)?.type === "vector");
    timer = setTimeout(() => {
      if (live && isSlowLoad({ styleReady, tilesOk: tiles.ok, elapsedMs: LOAD_TIMEOUT_MS })) setState("slow");
    }, LOAD_TIMEOUT_MS);

    current.on("style.load", () => {
      styleReady = true;
      addMarker(current, { latitudeDeg, longitudeDeg, iataCode, icaoCode, name });
      setMarkerColor(paintMarker(current));
    });
    current.on("sourcedata", (event) => {
      const data = event as unknown as { tile?: unknown; sourceId?: string };
      if (!data.tile || !vector(data.sourceId)) return;
      tiles.ok++;
      setState((s) => (s === "slow" || s === "loading" ? "ready" : s));
    });
    current.on("idle", () => {
      if (!live) return;
      if (tilesUnavailable(tiles, { settled: true })) return fail(TILES_FAILED);
      if (styleReady) setState("ready");
    });
    current.on("error", (event) => {
      const data = event as unknown as { tile?: unknown; sourceId?: string; error?: { status?: unknown; name?: unknown; message?: unknown } };
      const kind = classifyMapError(data, { styleReady });
      if (kind === "tile") {
        // One missing tile is not a reason to alarm anybody; every tile failing is.
        if (vector(data.sourceId)) {
          tiles.failed++;
          if (tilesUnavailable(tiles)) fail(TILES_FAILED);
        }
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
      disposed = true;
      stop();
    };
  }, [attempt, latitudeDeg, longitudeDeg, iataCode, icaoCode, name, coarse]);

  return (
    <MapSection airport={airport} state={state}>
      {/* MapLibre's own stylesheet sets `position: relative` on the element it draws into, so the box that fills the frame is this wrapper and the map takes all of it. */}
      <div className="absolute inset-0">
        <div ref={container} className="size-full" data-testid="airport-map-canvas" data-cooperative-gestures={coarse ? "true" : "false"} data-marker-color={markerColor} />
      </div>
      {failure ? (
        <MapNotice title={failure.title} alert onRetry={retry}>
          {failure.text}
        </MapNotice>
      ) : state === "loading" ? (
        <MapNotice title="地图加载中…" />
      ) : state === "slow" ? (
        <MapNotice title="地图加载得比较慢" onRetry={retry}>
          样式或瓦片服务响应很慢，仍在尝试加载。也可以现在重试。
        </MapNotice>
      ) : note ? (
        <p className="absolute inset-x-0 bottom-0 bg-pm-surface px-3 py-2 text-meta text-pm-secondary" role="status" data-testid="map-resource-note">
          部分地图资源（字体或图标）没有加载，文字可能不完整。
        </p>
      ) : null}
    </MapSection>
  );
}
