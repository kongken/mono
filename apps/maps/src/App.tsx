import { Copy, Crosshair, LinkSimple, Minus, Plus, X } from "@phosphor-icons/react";
import { Map as GlMap, Marker, setWorkerUrl, type StyleSpecification } from "maplibre-gl";
import "maplibre-gl/dist/maplibre-gl.css";
// MapLibre looks for its worker next to its own chunk, which a bundler does not produce;
// emit it as a same-origin asset and say where it is.
import workerUrl from "maplibre-gl/dist/maplibre-gl-worker.mjs?url";
import { useCallback, useEffect, useRef, useState } from "react";
import { parseStyleUrl } from "./lib/config.ts";
import { buildGameStyle, GAME_BACKGROUND } from "./lib/gameStyle.ts";
import { locationErrorMessage } from "./lib/geolocation.ts";
import { classifyMapError } from "./lib/mapErrors.ts";
import { formatLatLng, formatMapHash, MAX_ZOOM, MIN_ZOOM, sameView, viewFromHash, type MapView } from "./lib/mapHash.ts";
import { KIND_LABEL, placeWhere, type Place } from "./lib/places.ts";
import { webglAvailable } from "./lib/webgl.ts";
import { PlaceSearch } from "./PlaceSearch.tsx";

setWorkerUrl(workerUrl);

type Theme = "game" | "standard";
type Problem = { text: string; retry: boolean };
/** A point on the map; `place` is set when it came from the search box rather than a tap on the map. */
type Picked = { lat: number; lng: number; place?: Place };

const THEME_KEY = "oz-maps-theme-v1";
const STYLE = parseStyleUrl(import.meta.env.VITE_MAPS_STYLE_URL);
/** Without a loaded style and a first vector tile after this long, the visitor is told the map is slow or down. */
const LOAD_TIMEOUT_MS = 15000;
/** Vector tiles that fail with none ever loaded before the visitor is told the tiles are unavailable. */
const TILE_FAILURE_LIMIT = 3;
const LOCATE_ZOOM = 12;
/** How close the map goes to a place chosen in the search box. */
const CITY_ZOOM = 10;
const AIRPORT_ZOOM = 13;

function readTheme(): Theme {
  try {
    return localStorage.getItem(THEME_KEY) === "standard" ? "standard" : "game";
  } catch {
    return "game";
  }
}

function saveTheme(theme: Theme) {
  try {
    localStorage.setItem(THEME_KEY, theme);
  } catch {
    // The choice just is not remembered.
  }
}

/** The standard style's JSON, fetched once per address; a failed fetch is forgotten so a retry asks again. */
let baseStyle: Promise<StyleSpecification> | null = null;
function loadBaseStyle(url: string): Promise<StyleSpecification> {
  baseStyle ??= fetch(url, { credentials: "omit" })
    .then((response) => {
      if (!response.ok) throw new Error(`style request failed (${response.status})`);
      return response.json() as Promise<StyleSpecification>;
    })
    .catch((error) => {
      baseStyle = null;
      throw error;
    });
  return baseStyle;
}

const BLANK_STYLE: StyleSpecification = { version: 8, sources: {}, layers: [{ id: "blank", type: "background", paint: { "background-color": GAME_BACKGROUND } }] };

function currentView(map: GlMap): MapView {
  const center = map.getCenter();
  return { zoom: map.getZoom(), lat: center.lat, lng: center.lng };
}

/** Keep the address bar naming the current view, without adding history entries. */
function writeHash(map: GlMap) {
  const hash = formatMapHash(currentView(map));
  if (window.location.hash !== hash) history.replaceState(history.state, "", `${window.location.pathname}${window.location.search}${hash}`);
}

function pinElement(kind: "pick" | "me"): HTMLElement {
  const element = document.createElement("div");
  element.className = kind === "pick" ? "pin" : "me";
  element.setAttribute("aria-hidden", "true");
  // A click on a marker is not a click on the map under it.
  element.addEventListener("click", (event) => event.stopPropagation());
  return element;
}

async function copyText(text: string): Promise<boolean> {
  try {
    await navigator.clipboard.writeText(text);
    return true;
  } catch {
    return false;
  }
}

export function App() {
  const container = useRef<HTMLDivElement>(null);
  const mapRef = useRef<GlMap | null>(null);
  const markers = useRef<{ pick: Marker | null; me: Marker | null }>({ pick: null, me: null });
  const applyToken = useRef(0);
  const styleReady = useRef(false);
  const tiles = useRef({ ok: 0, failed: 0 });
  const loadTimer = useRef<ReturnType<typeof setTimeout> | undefined>(undefined);
  const noticeTimer = useRef<ReturnType<typeof setTimeout> | undefined>(undefined);
  const shareInput = useRef<HTMLInputElement>(null);

  const [theme, setTheme] = useState<Theme>(readTheme);
  const themeRef = useRef(theme);
  // A page that cannot draw a map at all (bad configuration, no WebGL) never creates one and never asks a map server.
  const [blocked] = useState<Problem | null>(() => {
    if (!STYLE.ok) return { text: `地图样式地址配置无效：${STYLE.error}`, retry: false };
    if (!webglAvailable()) return { text: "此浏览器或设备无法使用 WebGL 2，地图无法显示。请更换或升级浏览器，或开启硬件加速后刷新。", retry: false };
    return null;
  });
  const [fatal, setFatal] = useState<Problem | null>(blocked);
  const [warning, setWarning] = useState<Problem | null>(null);
  const [loading, setLoading] = useState(false);
  const [picked, setPicked] = useState<Picked | null>(null);
  const [locating, setLocating] = useState(false);
  const [notice, setNotice] = useState<{ text: string; error: boolean } | null>(null);
  const [share, setShare] = useState<{ url: string; copied: boolean } | null>(null);
  const [copiedPoint, setCopiedPoint] = useState(false);

  const say = useCallback((text: string, error = false) => {
    clearTimeout(noticeTimer.current);
    setNotice({ text, error });
    if (!error) noticeTimer.current = setTimeout(() => setNotice(null), 6000);
  }, []);

  /** Draw the standard style, or the game theme derived from it. The camera is never touched. */
  const applyTheme = useCallback(async (next: Theme) => {
    const map = mapRef.current;
    if (!map || !STYLE.ok) return;
    const token = ++applyToken.current;
    clearTimeout(loadTimer.current);
    styleReady.current = false;
    tiles.current = { ok: 0, failed: 0 };
    setFatal(null);
    setWarning(null);
    setLoading(true);
    try {
      if (next === "game") {
        const base = await loadBaseStyle(STYLE.url);
        if (token !== applyToken.current) return;
        map.setStyle(buildGameStyle(base), { diff: false });
      } else {
        map.setStyle(STYLE.url, { diff: false });
      }
    } catch {
      if (token !== applyToken.current) return;
      setLoading(false);
      setFatal({ text: "地图样式加载失败。请检查网络连接，稍后重试。", retry: true });
      return;
    }
    loadTimer.current = setTimeout(() => {
      if (token !== applyToken.current || (styleReady.current && tiles.current.ok > 0)) return;
      setWarning({ text: "地图加载很慢，或样式、瓦片服务暂时不可用。仍在尝试加载。", retry: true });
    }, LOAD_TIMEOUT_MS);
  }, []);

  useEffect(() => {
    if (blocked || !container.current || !STYLE.ok) return;
    const initial = viewFromHash(window.location.hash);
    const held = markers.current;
    const token = applyToken;
    const timer = loadTimer;
    const map = new GlMap({
      container: container.current,
      style: BLANK_STYLE,
      center: [initial.lng, initial.lat],
      zoom: initial.zoom,
      minZoom: MIN_ZOOM,
      maxZoom: MAX_ZOOM,
      maxPitch: 0,
      attributionControl: false,
      hash: false,
      // Chinese, Japanese and Korean labels are drawn by the browser's own fonts, so no font range is fetched for them.
      localIdeographFontFamily: '"PingFang SC", "Hiragino Sans GB", "Microsoft YaHei", "Noto Sans CJK SC", sans-serif',
    });
    mapRef.current = map;
    // A flat map: no rotation by drag, touch or keyboard.
    map.dragRotate.disable();
    map.touchZoomRotate.disableRotation();
    map.keyboard.disableRotation();
    writeHash(map);

    const vector = (id?: string) => Boolean(id && (map.getSource(id) as { type?: string } | undefined)?.type === "vector");
    map.on("moveend", () => writeHash(map));
    map.on("style.load", () => {
      styleReady.current = true;
    });
    const tilesUnavailable = () => setWarning({ text: "地图瓦片加载失败，地图内容暂时无法显示。请检查网络后重试。", retry: true });
    map.on("idle", () => {
      setLoading(false);
      // Everything requested has settled: vector tiles that all failed mean there is nothing to draw.
      if (styleReady.current && tiles.current.ok === 0 && tiles.current.failed > 0) tilesUnavailable();
    });
    map.on("sourcedata", (event) => {
      const data = event as unknown as { tile?: unknown; sourceId?: string };
      if (!data.tile || !vector(data.sourceId)) return;
      tiles.current.ok++;
      setWarning((current) => (current && current.text.startsWith("地图瓦片") ? null : current));
    });
    map.on("error", (event) => {
      const data = event as unknown as { tile?: unknown; sourceId?: string; error?: { status?: unknown; url?: unknown } };
      if (data.tile) {
        // One missing tile is not a reason to alarm anybody; every tile failing is.
        if (vector(data.sourceId)) {
          tiles.current.failed++;
          if (tiles.current.ok === 0 && tiles.current.failed >= TILE_FAILURE_LIMIT) tilesUnavailable();
        }
      } else {
        const kind = classifyMapError(data.error, { styleReady: styleReady.current, theme: themeRef.current, styleUrl: STYLE.ok ? STYLE.url : "" });
        if (kind === "style") {
          setLoading(false);
          setFatal({ text: "地图样式加载失败。请检查网络连接，稍后重试。", retry: true });
        } else if (kind === "resource") {
          setWarning((current) => current ?? { text: "部分地图资源（字体或图标）没有加载，文字可能不完整。", retry: true });
        }
      }
    });
    map.on("click", (event) => {
      const point = { lat: event.lngLat.lat, lng: event.lngLat.wrap().lng };
      markers.current.pick ??= new Marker({ element: pinElement("pick"), anchor: "bottom" });
      markers.current.pick.setLngLat(event.lngLat).addTo(map);
      setCopiedPoint(false);
      setPicked(point);
    });
    const onHashChange = () => {
      const view = viewFromHash(window.location.hash);
      if (!sameView(view, currentView(map))) map.jumpTo({ center: [view.lng, view.lat], zoom: view.zoom });
      // An invalid hash is replaced by the view the map now shows.
      writeHash(map);
    };
    window.addEventListener("hashchange", onHashChange);
    void applyTheme(themeRef.current);

    return () => {
      window.removeEventListener("hashchange", onHashChange);
      clearTimeout(timer.current);
      token.current++;
      held.pick?.remove();
      held.me?.remove();
      held.pick = null;
      held.me = null;
      map.remove();
      mapRef.current = null;
    };
    // The map is created once; theme changes go through applyTheme.
  }, [applyTheme, blocked]);

  const chooseTheme = (next: Theme) => {
    if (next === theme) return;
    setTheme(next);
    themeRef.current = next;
    saveTheme(next);
    void applyTheme(next);
  };

  /** A place chosen in the search box is shown as a tapped point would be: centred, marked, with its coordinates. */
  const goToPlace = (place: Place) => {
    const map = mapRef.current;
    if (!map) return;
    const lngLat: [number, number] = [place.lng, place.lat];
    markers.current.pick ??= new Marker({ element: pinElement("pick"), anchor: "bottom" });
    markers.current.pick.setLngLat(lngLat).addTo(map);
    setCopiedPoint(false);
    setPicked({ lat: place.lat, lng: place.lng, place });
    map.flyTo({ center: lngLat, zoom: place.kind === "airport" ? AIRPORT_ZOOM : CITY_ZOOM, essential: true });
  };

  const closePicked = () => {
    markers.current.pick?.remove();
    setPicked(null);
  };

  const locate = () => {
    const map = mapRef.current;
    if (!map || locating) return;
    if (!("geolocation" in navigator)) {
      say(locationErrorMessage("unsupported", window.isSecureContext), true);
      return;
    }
    setLocating(true);
    setNotice(null);
    navigator.geolocation.getCurrentPosition(
      (position) => {
        setLocating(false);
        const lngLat: [number, number] = [position.coords.longitude, position.coords.latitude];
        markers.current.me ??= new Marker({ element: pinElement("me") });
        markers.current.me.setLngLat(lngLat).addTo(map);
        map.flyTo({ center: lngLat, zoom: Math.max(map.getZoom(), LOCATE_ZOOM), essential: true });
        say(`已定位到你的位置（精度约 ${Math.round(position.coords.accuracy)} 米）。`);
      },
      (error) => {
        setLocating(false);
        say(locationErrorMessage(error.code, window.isSecureContext), true);
      },
      { enableHighAccuracy: false, timeout: 10000, maximumAge: 60000 },
    );
  };

  const openShare = async () => {
    const map = mapRef.current;
    if (map) writeHash(map);
    const url = window.location.href;
    setShare({ url, copied: false });
    const copied = await copyText(url);
    setShare({ url, copied });
    if (!copied) requestAnimationFrame(() => shareInput.current?.select());
  };

  const copyPoint = async () => {
    if (!picked) return;
    setCopiedPoint(await copyText(formatLatLng(picked.lat, picked.lng)));
  };

  const retry = () => void applyTheme(theme);
  const hasMap = !blocked;

  return (
    <div className="app" data-theme={theme}>
      <div ref={container} className="map" role="application" aria-label="地图" />

      <header className="toolbar">
        <span className="brand">Oz 地图</span>
        <div className="segmented" role="group" aria-label="地图主题">
          <button type="button" aria-pressed={theme === "game"} onClick={() => chooseTheme("game")}>
            游戏地图
          </button>
          <button type="button" aria-pressed={theme === "standard"} onClick={() => chooseTheme("standard")}>
            标准地图
          </button>
        </div>
      </header>

      {hasMap && <PlaceSearch onSelect={goToPlace} />}

      {hasMap && (
        <div className="controls">
          <button type="button" className="icon-button" aria-label="放大地图" onClick={() => mapRef.current?.zoomIn()}>
            <Plus weight="bold" />
          </button>
          <button type="button" className="icon-button" aria-label="缩小地图" onClick={() => mapRef.current?.zoomOut()}>
            <Minus weight="bold" />
          </button>
          <button type="button" className="icon-button" aria-label="定位到我的位置" aria-busy={locating} disabled={locating} onClick={locate}>
            <Crosshair weight="bold" />
          </button>
          <button type="button" className="icon-button" aria-label="分享当前视角" onClick={() => void openShare()}>
            <LinkSimple weight="bold" />
          </button>
        </div>
      )}

      <div className="messages">
        {loading && !fatal && (
          <p className="message" role="status">
            地图加载中…
          </p>
        )}
        {warning && !fatal && (
          <p className="message warn" role="alert">
            {warning.text}
            {warning.retry && (
              <button type="button" className="text-button" onClick={retry}>
                重试
              </button>
            )}
          </p>
        )}
        {notice && (
          <p className={notice.error ? "message warn" : "message"} role={notice.error ? "alert" : "status"}>
            {notice.text}
            <button type="button" className="text-button" aria-label="关闭提示" onClick={() => setNotice(null)}>
              关闭
            </button>
          </p>
        )}
      </div>

      {fatal && (
        <div className="overlay" role="alert">
          <p>{fatal.text}</p>
          {fatal.retry && (
            <button type="button" className="primary-button" onClick={retry}>
              重试
            </button>
          )}
        </div>
      )}

      {share && (
        <section className="panel share" aria-label="分享视角">
          <div className="panel-head">
            <strong>分享当前视角</strong>
            <button type="button" className="icon-button small" aria-label="关闭分享" onClick={() => setShare(null)}>
              <X weight="bold" />
            </button>
          </div>
          <input ref={shareInput} readOnly aria-label="分享链接" value={share.url} onFocus={(event) => event.currentTarget.select()} />
          <p role="status">{share.copied ? "链接已复制，打开它会还原这个视角。" : "无法自动复制，请手动选择上面的链接复制。"}</p>
          <button type="button" className="primary-button" onClick={() => void openShare()}>
            <Copy weight="bold" /> 再次复制
          </button>
        </section>
      )}

      {picked && (
        <section className="panel picked" aria-label="所选位置">
          <div className="panel-head">
            <strong>所选位置</strong>
            <button type="button" className="icon-button small" aria-label="关闭坐标" onClick={closePicked}>
              <X weight="bold" />
            </button>
          </div>
          {picked.place && (
            <p className="place-name" data-testid="picked-place">
              <span className="result-kind">{KIND_LABEL[picked.place.kind]}</span> {picked.place.name}
              {picked.place.iata && <span className="result-code">{picked.place.iata}</span>}
              <span className="place-where">
                {picked.place.nameEn} · {placeWhere(picked.place)}
              </span>
            </p>
          )}
          <p className="coords" data-testid="picked-coords">
            {formatLatLng(picked.lat, picked.lng)}
          </p>
          <p className="hint">纬度, 经度</p>
          <button type="button" className="primary-button" onClick={() => void copyPoint()}>
            <Copy weight="bold" /> {copiedPoint ? "已复制" : "复制坐标"}
          </button>
        </section>
      )}

      <footer className="attribution" aria-label="地图署名">
        <a href="https://openfreemap.org" target="_blank" rel="noopener noreferrer">
          OpenFreeMap
        </a>{" "}
        <a href="https://www.openmaptiles.org/" target="_blank" rel="noopener noreferrer">
          © OpenMapTiles
        </a>{" "}
        Data from{" "}
        <a href="https://www.openstreetmap.org/copyright" target="_blank" rel="noopener noreferrer">
          OpenStreetMap
        </a>
        {" · "}
        城市坐标：
        <a href="https://www.geonames.org/" target="_blank" rel="noopener noreferrer">
          GeoNames
        </a>{" "}
        (
        <a href="https://creativecommons.org/licenses/by/4.0/" target="_blank" rel="noopener noreferrer">
          CC BY 4.0
        </a>
        )，机场：
        <a href="https://ourairports.com/data/" target="_blank" rel="noopener noreferrer">
          OurAirports
        </a>
      </footer>
    </div>
  );
}
