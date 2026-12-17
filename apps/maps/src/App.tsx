import { Copy, Crosshair, LinkSimple, MapPinLine, Minus, Plus, Ruler, Star, Storefront, X } from "@phosphor-icons/react";
import { Map as GlMap, Marker, setWorkerUrl, type StyleSpecification } from "maplibre-gl";
import "maplibre-gl/dist/maplibre-gl.css";
// MapLibre looks for its worker next to its own chunk, which a bundler does not produce;
// emit it as a same-origin asset and say where it is.
import workerUrl from "maplibre-gl/dist/maplibre-gl-worker.mjs?url";
import { useCallback, useEffect, useRef, useState } from "react";
import { CoordinateForm } from "./CoordinateForm.tsx";
import { FavoritesPanel, SavePlace } from "./Favorites.tsx";
import { parseStyleUrl } from "./lib/config.ts";
import { buildGameStyle, GAME_BACKGROUND } from "./lib/gameStyle.ts";
import { persistenceMessage, type Favorite } from "./lib/favorites.ts";
import { locationErrorMessage } from "./lib/geolocation.ts";
import { readTheme, saveTheme, type Theme } from "./lib/theme.ts";
import { classifyMapError } from "./lib/mapErrors.ts";
import { formatLatLng, MAX_ZOOM, MIN_ZOOM, sameView, viewFromHash, type MapView } from "./lib/mapHash.ts";
import { formatShareHash, parsePinHash, snapPin, type Pin } from "./lib/pinHash.ts";
import { categoryById, POI_MIN_ZOOM, type Poi, type PoiCategoryId } from "./lib/poi.ts";
import { PoiLayer, type PoiState } from "./lib/poiLayer.ts";
import { KIND_LABEL, placeWhere, type Place } from "./lib/places.ts";
import { webglAvailable } from "./lib/webgl.ts";
import { MeasurePanel } from "./MeasurePanel.tsx";
import { PlaceSearch } from "./PlaceSearch.tsx";
import { PoiExplorer } from "./PoiExplorer.tsx";
import { useFavorites } from "./useFavorites.ts";
import { useMeasure } from "./useMeasure.ts";
import { useViewMode } from "./useViewMode.ts";
import { ViewPad, ViewToggle } from "./ViewControls.tsx";

setWorkerUrl(workerUrl);

type Problem = { text: string; retry: boolean };

const STYLE = parseStyleUrl(import.meta.env.VITE_MAPS_STYLE_URL);
/** Without a loaded style and a first vector tile after this long, the visitor is told the map is slow or down. */
const LOAD_TIMEOUT_MS = 15000;
/** Vector tiles that fail with none ever loaded before the visitor is told the tiles are unavailable. */
const TILE_FAILURE_LIMIT = 3;
const LOCATE_ZOOM = 12;
/** A place named by coordinates is shown at least this close: street level, where a single point can be told apart. */
const PIN_ZOOM = 14;
/** How close the map goes to a place chosen in the search box. */
const CITY_ZOOM = 10;
const AIRPORT_ZOOM = 13;
/** How far from a tap (in pixels) a place marker still counts as hit; a fingertip is wider than a pointer. */
const POI_HIT_MOUSE = 12;
const POI_HIT_TOUCH = 22;
const POI_IDLE: PoiState = { category: null, status: { kind: "idle" } };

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

/**
 * Keep the address bar naming the current view and the pin the visitor picked, if any, without adding history
 * entries. Only a pin the visitor placed is written: the location marker (the blue dot) never is.
 */
function writeHash(map: GlMap, pin: Pin | null) {
  const hash = formatShareHash(currentView(map), pin);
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
  /** The same map as `mapRef`, as state, for the measuring mode's effects. */
  const [mapInstance, setMapInstance] = useState<GlMap | null>(null);
  const markers = useRef<{ pick: Marker | null; me: Marker | null }>({ pick: null, me: null });
  const applyToken = useRef(0);
  const styleReady = useRef(false);
  const tiles = useRef({ ok: 0, failed: 0 });
  const loadTimer = useRef<ReturnType<typeof setTimeout> | undefined>(undefined);
  const noticeTimer = useRef<ReturnType<typeof setTimeout> | undefined>(undefined);
  const shareInput = useRef<HTMLInputElement>(null);
  const gotoButton = useRef<HTMLButtonElement>(null);
  const poiButton = useRef<HTMLButtonElement>(null);
  const favoritesButton = useRef<HTMLButtonElement>(null);
  /** The pin the visitor placed (by tapping, by coordinates or by a link), for the handlers that outlive a render. */
  const pickedRef = useRef<Pin | null>(null);
  /** Draws the places of the chosen category (the explorer panel); lives as long as the map. */
  const poiRef = useRef<PoiLayer | null>(null);

  const [theme, setTheme] = useState<Theme>(readTheme);
  const themeRef = useRef(theme);
  const view = useViewMode(themeRef);
  const bindView = view.bind;
  // A page that cannot draw a map at all (bad configuration, no WebGL) never creates one and never asks a map server.
  const [blocked] = useState<Problem | null>(() => {
    if (!STYLE.ok) return { text: `地图样式地址配置无效：${STYLE.error}`, retry: false };
    if (!webglAvailable()) return { text: "此浏览器或设备无法使用 WebGL 2，地图无法显示。请更换或升级浏览器，或开启硬件加速后刷新。", retry: false };
    return null;
  });
  const [fatal, setFatal] = useState<Problem | null>(blocked);
  const [warning, setWarning] = useState<Problem | null>(null);
  const [loading, setLoading] = useState(false);
  const [picked, setPicked] = useState<Pin | null>(null);
  /** The catalogue place the pin was put on from the search box; any other way of placing a pin clears it. */
  const [pickedPlace, setPickedPlace] = useState<Place | null>(null);
  /** The place of the category explorer the pin was put on by tapping its marker; any other way of placing a pin clears it. */
  const [pickedPoi, setPickedPoi] = useState<Poi | null>(null);
  const [poiOpen, setPoiOpen] = useState(false);
  const [poiState, setPoiState] = useState<PoiState>(POI_IDLE);
  const [locating, setLocating] = useState(false);
  const [notice, setNotice] = useState<{ text: string; error: boolean; retry?: boolean } | null>(null);
  const [share, setShare] = useState<{ url: string; copied: boolean; pinned: boolean } | null>(null);
  const [copiedPoint, setCopiedPoint] = useState(false);
  const [gotoOpen, setGotoOpen] = useState(false);
  const [favoritesOpen, setFavoritesOpen] = useState(false);
  const favorites = useFavorites();
  /** Said to a screen reader after a jump; the map, the pin and the coordinates panel are the answer for everyone else. */
  const [jumpNote, setJumpNote] = useState("");
  const { activeRef: measuringRef, ...measure } = useMeasure(mapInstance);
  /** Whether the position being asked for is to become the first point of a measurement (retry asks for the same). */
  const locateAsStart = useRef(false);

  const say = useCallback((text: string, error = false, retry = false) => {
    clearTimeout(noticeTimer.current);
    setNotice({ text, error, retry });
    if (!error) noticeTimer.current = setTimeout(() => setNotice(null), 6000);
  }, []);

  /**
   * The one place the pin is shown, replaced or removed: the marker, the coordinates panel and the address bar
   * all follow it, so a refresh or a copied address brings the same pin back. Only a pin the visitor placed
   * gets here; the location marker does not.
   */
  const showPin = useCallback((pin: Pin | null, place: Place | null = null, poi: Poi | null = null) => {
    const map = mapRef.current;
    pickedRef.current = pin;
    setCopiedPoint(false);
    setPicked(pin);
    setPickedPlace(place);
    setPickedPoi(poi);
    if (!map) return;
    if (pin) {
      markers.current.pick ??= new Marker({ element: pinElement("pick"), anchor: "bottom" });
      markers.current.pick.setLngLat([pin.lng, pin.lat]).addTo(map);
    } else {
      markers.current.pick?.remove();
    }
    writeHash(map, pin);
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
    setMapInstance(map);
    // A flat map until the visitor switches 3D on: no tilt or rotation by drag, touch or keyboard (see useViewMode).
    const unbindView = bindView(map);
    // A pin the link carries is shown at once. This also writes the address, in its canonical form.
    showPin(parsePinHash(window.location.hash));
    const poiLayer = new PoiLayer(map, setPoiState);
    poiRef.current = poiLayer;

    const vector = (id?: string) => Boolean(id && (map.getSource(id) as { type?: string } | undefined)?.type === "vector");
    map.on("moveend", () => writeHash(map, pickedRef.current));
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
    // While measuring, a tap on the map is a point of the measurement (useMeasure) and not a pin.
    map.on("click", (event) => {
      if (measuringRef.current) return;
      // A marker of the explorer is a place of its own: the pin goes on it and the panel names it.
      const poi = poiLayer.hit(event.point, window.matchMedia("(pointer: coarse)").matches ? POI_HIT_TOUCH : POI_HIT_MOUSE);
      if (poi) showPin(snapPin({ lat: poi.lat, lng: poi.lng }), null, poi);
      else showPin(snapPin({ lat: event.lngLat.lat, lng: event.lngLat.wrap().lng }));
    });
    const onHashChange = () => {
      // Read the pin before the map moves: moving it rewrites the address.
      const view = viewFromHash(window.location.hash);
      const pin = parsePinHash(window.location.hash);
      if (!sameView(view, currentView(map))) map.jumpTo({ center: [view.lng, view.lat], zoom: view.zoom });
      // The address says what is shown: the pin it names is placed, none removes the pin, and an invalid
      // address is replaced by the view and pin that are shown now.
      showPin(pin);
    };
    window.addEventListener("hashchange", onHashChange);
    void applyTheme(themeRef.current);

    return () => {
      window.removeEventListener("hashchange", onHashChange);
      unbindView();
      clearTimeout(timer.current);
      token.current++;
      held.pick?.remove();
      held.me?.remove();
      held.pick = null;
      held.me = null;
      poiLayer.dispose();
      poiRef.current = null;
      map.remove();
      mapRef.current = null;
      setMapInstance(null);
    };
    // The map is created once; theme changes go through applyTheme.
  }, [applyTheme, bindView, blocked, measuringRef, showPin]);

  const chooseTheme = (next: Theme) => {
    if (next === theme) return;
    setTheme(next);
    themeRef.current = next;
    saveTheme(next);
    void applyTheme(next);
  };

  /**
   * A place chosen in the search box is placed as typed coordinates are: the map jumps there, the pin goes on it and
   * the address names both at once, so a link copied right now is already right. The panel also names the place.
   */
  const goToPlace = (place: Place) => {
    const map = mapRef.current;
    if (!map) return;
    const pin = snapPin({ lat: place.lat, lng: place.lng });
    map.jumpTo({ center: [pin.lng, pin.lat], zoom: place.kind === "airport" ? AIRPORT_ZOOM : CITY_ZOOM });
    showPin(pin, place);
    setJumpNote(`已跳转到${KIND_LABEL[place.kind]}${place.name}，并放置了图钉。`);
  };

  const choosePoiCategory = (category: PoiCategoryId | null) => poiRef.current?.setCategory(category);

  /** Closing the explorer takes its markers off the map; the pin and its panel are the visitor's and stay. */
  const closePoi = () => {
    poiRef.current?.setCategory(null);
    setPoiState(POI_IDLE);
    setPoiOpen(false);
    poiButton.current?.focus();
  };

  const zoomToPoi = () => mapRef.current?.easeTo({ zoom: Math.max(mapRef.current.getZoom(), POI_MIN_ZOOM) });

  const closePicked = () => {
    showPin(null);
    setJumpNote("");
  };

  const closeGoto = () => {
    setGotoOpen(false);
    gotoButton.current?.focus();
  };

  const closeFavorites = () => {
    setFavoritesOpen(false);
    favoritesButton.current?.focus();
  };

  /** A saved place is gone back to as a place chosen in the search box is: the map jumps there and the pin goes on it. */
  const goToFavorite = (favorite: Favorite) => {
    const map = mapRef.current;
    if (!map) return;
    const pin = snapPin({ lat: favorite.lat, lng: favorite.lng });
    const zoom = favorite.kind === "airport" ? AIRPORT_ZOOM : favorite.kind === "city" ? CITY_ZOOM : Math.max(map.getZoom(), PIN_ZOOM);
    map.jumpTo({ center: [pin.lng, pin.lat], zoom });
    showPin(pin);
    closeFavorites();
    setJumpNote(`已回到收藏的地点${favorite.name}，并放置了图钉。`);
  };

  /** Saved places that could not be read are said once, when the page opens (storage that is merely off is said on use). */
  const [loadProblem] = useState(() => (favorites.persistence === "unavailable" ? null : persistenceMessage(favorites.persistence, favorites.skipped)));
  useEffect(() => {
    if (loadProblem) say(loadProblem, true);
  }, [loadProblem, say]);

  /** Move to coordinates the visitor typed (already checked) and drop the pin there. */
  const goTo = (lat: number, lng: number) => {
    const map = mapRef.current;
    if (!map) return;
    const pin = snapPin({ lat, lng });
    // A jump, not a flight: the view and the pin are in the address at once, so a link copied right now is already right.
    map.jumpTo({ center: [pin.lng, pin.lat], zoom: Math.max(map.getZoom(), PIN_ZOOM) });
    showPin(pin);
    closeGoto();
    setJumpNote(`已跳转到 ${formatLatLng(pin.lat, pin.lng)}，并放置了图钉。`);
  };

  const locate = (asStart = false) => {
    const map = mapRef.current;
    if (!map || locating) return;
    locateAsStart.current = asStart;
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
        const accuracy = Math.round(position.coords.accuracy);
        // Only the visitor's own press of "use my position as the start" makes it a point; the plain button never does.
        if (asStart && measure.startAt({ lat: position.coords.latitude, lng: position.coords.longitude })) say(`已把你的位置设为起点（精度约 ${accuracy} 米）。`);
        else say(`已定位到你的位置（精度约 ${accuracy} 米）。`);
      },
      (error) => {
        setLocating(false);
        say(locationErrorMessage(error.code, window.isSecureContext), true, window.isSecureContext);
      },
      { enableHighAccuracy: false, timeout: 10000, maximumAge: 60000 },
    );
  };

  const openShare = async () => {
    const map = mapRef.current;
    const pin = pickedRef.current;
    if (map) writeHash(map, pin);
    // The link is the address as it is now: the view and, only if the visitor placed one, that pin. Never the location marker.
    const url = window.location.href;
    const pinned = pin !== null;
    setShare({ url, copied: false, pinned });
    const copied = await copyText(url);
    setShare({ url, copied, pinned });
    if (!copied) requestAnimationFrame(() => shareInput.current?.select());
  };

  const copyPoint = async () => {
    if (!picked) return;
    setCopiedPoint(await copyText(formatLatLng(picked.lat, picked.lng)));
  };

  /** The measuring mode is explicit: it starts and ends only with this button (or the panel's exit, or Escape). */
  const toggleMeasure = () => {
    if (measure.active) {
      measure.exit();
      return;
    }
    setShare(null);
    measure.enter();
  };

  const retry = () => void applyTheme(theme);
  const hasMap = !blocked;

  return (
    <div
      className="app"
      data-theme={theme}
      data-goto={gotoOpen ? "open" : undefined}
      data-measure={measure.active ? "on" : undefined}
      data-share={share ? "open" : undefined}
      data-favorites={favoritesOpen ? "open" : undefined}
      data-view={view.state.enabled ? "3d" : "2d"}
      data-pitch={view.state.pitch}
      data-bearing={view.state.bearing}
    >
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
        {hasMap && <ViewToggle state={view.state} actions={view.actions} />}
      </header>

      {/* One tool at a time in the top-left corner: the coordinate form takes the search box's place while it is open. */}
      {hasMap && <PlaceSearch hidden={gotoOpen} onSelect={goToPlace} />}

      {hasMap && (
        <div className="controls">
          <button type="button" className="icon-button" aria-label="放大地图" onClick={() => mapRef.current?.zoomIn()}>
            <Plus weight="bold" />
          </button>
          <button type="button" className="icon-button" aria-label="缩小地图" onClick={() => mapRef.current?.zoomOut()}>
            <Minus weight="bold" />
          </button>
          <button
            type="button"
            className="locate-button"
            aria-label={locating ? "当前位置：正在定位" : "当前位置：定位到我的位置"}
            aria-busy={locating}
            disabled={locating}
            onClick={() => locate()}
          >
            <Crosshair weight="bold" aria-hidden="true" />
            <span>{locating ? "定位中…" : "当前位置"}</span>
          </button>
          <button type="button" className="icon-button" aria-label="分享当前视角" onClick={() => void openShare()}>
            <LinkSimple weight="bold" />
          </button>
          <button
            ref={poiButton}
            type="button"
            className="icon-button"
            aria-label="探索周边"
            title="探索周边：餐厅、咖啡、酒店、便利店、地铁站、卫生间"
            aria-expanded={poiOpen}
            onClick={() => (poiOpen ? closePoi() : setPoiOpen(true))}
          >
            <Storefront weight="bold" />
          </button>
          <button
            ref={gotoButton}
            type="button"
            className="icon-button"
            aria-label="输入坐标跳转"
            title="输入坐标跳转"
            aria-expanded={gotoOpen}
            onClick={() => (gotoOpen ? closeGoto() : setGotoOpen(true))}
          >
            <MapPinLine weight="bold" />
          </button>
          <button
            type="button"
            className="icon-button"
            aria-label="测距"
            title="测距：量两点或多点之间的直线距离"
            aria-pressed={measure.active}
            onClick={toggleMeasure}
          >
            <Ruler weight="bold" />
          </button>
          <button
            ref={favoritesButton}
            type="button"
            className="icon-button"
            aria-label="收藏夹"
            title="收藏夹"
            aria-expanded={favoritesOpen}
            onClick={() => (favoritesOpen ? closeFavorites() : setFavoritesOpen(true))}
          >
            <Star weight={favoritesOpen ? "fill" : "bold"} />
          </button>
          <ViewPad state={view.state} actions={view.actions} />
        </div>
      )}

      <p className="visually-hidden" role="status">
        {jumpNote}
      </p>

      <div className="messages">
        {hasMap && gotoOpen && <CoordinateForm onGo={goTo} onClose={closeGoto} />}
        {hasMap && poiOpen && <PoiExplorer state={poiState} onChoose={choosePoiCategory} onZoomIn={zoomToPoi} onClose={closePoi} />}
        {view.hint && !fatal && (
          <p className="message" role="status" data-testid="view-hint" data-kind={view.hint.kind}>
            {view.hint.text}
          </p>
        )}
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
            {notice.retry && (
              <button type="button" className="text-button" onClick={() => locate(locateAsStart.current)}>
                重试
              </button>
            )}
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

      {share && !favoritesOpen && (
        <section className="panel share" aria-label="分享视角">
          <div className="panel-head">
            <strong>{share.pinned ? "分享当前视角和图钉" : "分享当前视角"}</strong>
            <button type="button" className="icon-button small" aria-label="关闭分享" onClick={() => setShare(null)}>
              <X weight="bold" />
            </button>
          </div>
          <input ref={shareInput} readOnly aria-label="分享链接" value={share.url} onFocus={(event) => event.currentTarget.select()} />
          <p role="status">
            {share.copied ? `链接已复制，打开它会还原这个视角${share.pinned ? "和图钉" : ""}。` : "无法自动复制，请手动选择上面的链接复制。"}
          </p>
          <button type="button" className="primary-button" onClick={() => void openShare()}>
            <Copy weight="bold" /> 再次复制
          </button>
        </section>
      )}

      {measure.active && (
        <MeasurePanel points={measure.points} locating={locating} onUndo={measure.undo} onClear={measure.clear} onExit={measure.exit} onStartHere={() => locate(true)} />
      )}

      {picked && !favoritesOpen && (
        <section className="panel picked" aria-label="所选位置">
          <div className="panel-head">
            <strong>所选位置</strong>
            <button type="button" className="icon-button small" aria-label="关闭坐标" onClick={closePicked}>
              <X weight="bold" />
            </button>
          </div>
          {pickedPlace && (
            <p className="place-name" data-testid="picked-place">
              <span className="result-kind">{KIND_LABEL[pickedPlace.kind]}</span> {pickedPlace.name}
              {pickedPlace.iata && <span className="result-code">{pickedPlace.iata}</span>}
              <span className="place-where">
                {pickedPlace.nameEn} · {placeWhere(pickedPlace)}
              </span>
            </p>
          )}
          {pickedPoi && (
            <p className="place-name" data-testid="picked-poi">
              <span className="result-kind" style={{ color: categoryById(pickedPoi.category).color }}>
                {pickedPoi.kind}
              </span>{" "}
              {pickedPoi.name ?? "未命名"}
              <span className="place-where">
                {[pickedPoi.localName && `当地名称：${pickedPoi.localName}`, pickedPoi.name === null && "数据里没有这个地点的名称", "数据来自 OpenStreetMap"].filter(Boolean).join(" · ")}
              </span>
            </p>
          )}
          <p className="coords" data-testid="picked-coords">
            {formatLatLng(picked.lat, picked.lng)}
          </p>
          <p className="hint">纬度, 经度。分享当前视角时会带上这个图钉。</p>
          <SavePlace
            pin={picked}
            place={pickedPlace}
            favorites={favorites}
            onSaved={(name, problem) => (problem ? say(problem, true) : setJumpNote(`已收藏${name}。`))}
            onOpenList={() => setFavoritesOpen(true)}
          >
            <button type="button" className="primary-button" onClick={() => void copyPoint()}>
              <Copy weight="bold" /> {copiedPoint ? "已复制" : "复制坐标"}
            </button>
          </SavePlace>
        </section>
      )}

      {hasMap && favoritesOpen && <FavoritesPanel favorites={favorites} onGo={goToFavorite} onClose={closeFavorites} />}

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
