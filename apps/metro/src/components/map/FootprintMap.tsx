import { Marker, type Map as GlMap } from "maplibre-gl";
import { useEffect, useMemo, useRef, useState } from "react";
import type { RiddenCity } from "@kongken/api-client/bff/metro/v1/rider_pb";
import { loadCities } from "@/lib/catalog";
import {
  boundsOf,
  FOOTPRINT_CENTER,
  FOOTPRINT_FIT_PADDING,
  FOOTPRINT_FIT_ZOOM,
  FOOTPRINT_INITIAL_ZOOM,
  FOOTPRINT_LABEL,
  FOOTPRINT_MAX_ZOOM,
  FOOTPRINT_MIN_ZOOM,
  FOOTPRINT_NOTE,
  groupCities,
  markerSize,
  planFootprint,
  type CityGroup,
} from "@/lib/footprint";
import type { CityPosition } from "@/lib/city-map";
import { formatKm } from "@/lib/format";
import { Link } from "@/lib/router";
import { useAsync } from "@/lib/useAsync";
import { BaseMapStatus, useBaseMap } from "./BaseMap";
import { MapFrame, MapStrip } from "./MapParts";

const place = (element: HTMLElement, { longitude, latitude }: CityPosition, map: GlMap) => new Marker({ element }).setLngLat([longitude, latitude]).addTo(map);
const single = (group: CityGroup) => group.cities.length === 1;

/**
 * A ridden city, or several too close together to draw apart: a real button, so it is reached and pressed from the
 * keyboard like any other. A city says what was ridden there; a group opens up.
 */
function riddenMarker(group: CityGroup, size: number, onPress: () => void): HTMLButtonElement {
  const [city] = group.cities;
  const button = document.createElement("button");
  button.type = "button";
  button.className =
    "grid cursor-pointer place-items-center rounded-full border-2 border-white bg-brand font-code text-xs font-bold text-white hover:z-10 focus-visible:z-10 focus-visible:outline-3 focus-visible:outline-offset-2 focus-visible:outline-ink aria-pressed:z-10 aria-pressed:border-4 aria-pressed:border-ink aria-pressed:bg-deep";
  // The halo of a group is a shadow, which forced colours remove; a double border says it there.
  button.classList.add(...(single(group) ? ["shadow-float"] : ["ring-3", "ring-brand/70", "forced-colors:border-4", "forced-colors:border-double"]));
  button.style.width = button.style.height = `${size}px`;
  button.textContent = String(group.lines);
  button.setAttribute("aria-label", single(group) ? `${city.name}，坐过 ${city.lines} 条线路` : `${city.name}等 ${group.cities.length} 座城市，坐过 ${group.lines} 条线路，放大查看`);
  button.dataset.testid = `footprint-${single(group) ? "city" : "group"}-${city.slug}`;
  button.addEventListener("click", onPress);
  return button;
}

/** A city of the catalogue that is not ridden in: context only, so it is neither pressed nor read out. */
function otherMarker(): HTMLSpanElement {
  const dot = document.createElement("span");
  dot.className = "pointer-events-none size-2 rounded-full border border-white bg-outline";
  dot.setAttribute("aria-hidden", "true");
  dot.dataset.testid = "footprint-other";
  return dot;
}

/**
 * A rider's cities on the base map. The positions are the catalogue's city centres, read here because only this map
 * needs them; the records themselves are the page's. It draws cities, not lines: a city's own page has its network.
 */
export default function FootprintMap({ cities }: { cities: readonly RiddenCity[] }) {
  const [catalog, reload] = useAsync(loadCities, []);
  const base = useBaseMap({ position: FOOTPRINT_CENTER, zoom: FOOTPRINT_INITIAL_ZOOM, minZoom: FOOTPRINT_MIN_ZOOM, maxZoom: FOOTPRINT_MAX_ZOOM, title: FOOTPRINT_LABEL });
  const { map, coarse } = base;
  const footprint = useMemo(() => (catalog.status === "ready" ? planFootprint(cities, catalog.value) : null), [cities, catalog]);
  const [zoom, setZoom] = useState(FOOTPRINT_INITIAL_ZOOM);
  const groups = useMemo(() => (footprint ? groupCities(footprint.ridden, zoom, coarse) : []), [footprint, zoom, coarse]);
  const [picked, setPicked] = useState<string | null>(null);

  // Declared before the fit below, so the zoom that fit ends on is seen.
  useEffect(() => {
    if (!map) return;
    const onZoom = () => setZoom(map.getZoom());
    onZoom();
    map.on("zoomend", onZoom);
    return () => {
      map.off("zoomend", onZoom);
    };
  }, [map]);

  // Opens on the cities ridden in. A new map (a retry) fits again; the same map never does, so a view the reader
  // moved is left alone.
  const fitted = useRef<GlMap | null>(null);
  useEffect(() => {
    const bounds = footprint && boundsOf(footprint.ridden);
    if (!map || !bounds || fitted.current === map) return;
    fitted.current = map;
    map.fitBounds(bounds, { padding: FOOTPRINT_FIT_PADDING, maxZoom: FOOTPRINT_FIT_ZOOM, duration: 0 });
  }, [map, footprint]);

  useEffect(() => {
    if (!map || !footprint) return;
    const markers = footprint.others.map((city) => place(otherMarker(), city.position, map));
    return () => markers.forEach((marker) => marker.remove());
  }, [map, footprint]);

  const buttons = useRef(new Map<string, HTMLButtonElement>());
  // The city whose marker had the focus when the markers were last replaced: zooming regroups them, and the focus
  // must not fall off the map when it does.
  const focused = useRef<string | null>(null);
  useEffect(() => {
    if (!map) return;
    const drawn = buttons.current;
    const markers = groups.map((group) => {
      const [city] = group.cities;
      const press = () => {
        if (single(group)) setPicked((current) => (current === city.slug ? null : city.slug));
        else map.fitBounds(boundsOf(group.cities)!, { padding: FOOTPRINT_FIT_PADDING, maxZoom: FOOTPRINT_MAX_ZOOM });
      };
      const button = riddenMarker(group, markerSize(group.lines, coarse), press);
      drawn.set(city.slug, button);
      return place(button, city.position, map);
    });
    const held = groups.find((group) => group.cities.some((city) => city.slug === focused.current));
    if (held) drawn.get(held.cities[0].slug)?.focus({ preventScroll: true });
    return () => {
      focused.current = [...drawn].find(([, button]) => button === document.activeElement)?.[0] ?? null;
      for (const marker of markers) marker.remove();
      drawn.clear();
    };
  }, [map, groups, coarse]);

  // Only a city is picked, and only its own marker says so; a group is an action and has no pressed state.
  useEffect(() => {
    for (const group of groups) {
      if (single(group)) buttons.current.get(group.cities[0].slug)?.setAttribute("aria-pressed", String(group.cities[0].slug === picked));
    }
  }, [map, groups, picked, coarse]);

  const city = footprint?.ridden.find((c) => c.slug === picked);
  // The button that closes the bar goes with it, so the focus returns to the marker the bar was opened from, or to
  // the group that marker has since become part of.
  const close = () => {
    const from = groups.find((group) => group.cities.some((c) => c.slug === picked));
    setPicked(null);
    if (from) buttons.current.get(from.cities[0].slug)?.focus({ preventScroll: true });
  };
  return (
    <>
      <MapFrame label={FOOTPRINT_LABEL} testId="footprint-map" state={base.state} note={FOOTPRINT_NOTE}>
        {/* A stacking context of its own: a marker brought to the front stays under what the page writes over the map. */}
        <div className="absolute inset-0 isolate">
          <div ref={base.container} className="size-full" />
        </div>
        {/* The status stays in the page and only its text changes: one that arrives with its text is often not read out. */}
        <div className={city ? "absolute inset-x-0 top-0 flex items-center gap-3 bg-surface-lowest/95 px-3 py-2 shadow-float" : "contents"} data-testid={city ? "footprint-city-bar" : undefined}>
          <div role="status" className="min-w-0 flex-1">
            {city ? (
              <>
                <p className="truncate text-sm font-semibold text-ink">{city.name}</p>
                <p className="truncate text-xs text-on-variant">坐过 {city.lines} 条线路 · {formatKm(city.lengthKm)}</p>
              </>
            ) : null}
          </div>
          {city ? (
            <>
              <Link to={`/cities/${encodeURIComponent(city.slug)}`} className="shrink-0 py-1.5 text-sm font-semibold text-brand underline pointer-coarse:py-3">查看{city.name}</Link>
              <button type="button" onClick={close} className="size-8 shrink-0 text-lg leading-none text-on-variant hover:text-ink pointer-coarse:size-11" aria-label="关闭城市信息">×</button>
            </>
          ) : null}
        </div>
        {catalog.status === "loading" ? <MapStrip testId="footprint-strip" tone="busy">正在读取城市坐标…</MapStrip> : null}
        {catalog.status === "error" ? <MapStrip testId="footprint-strip" tone="alert" onRetry={reload}>城市坐标没有加载成功，暂时画不出足迹。底图仍可浏览，乘坐记录列表不受影响。</MapStrip> : null}
        <BaseMapStatus base={base} />
      </MapFrame>
      {footprint && footprint.unplaced.length > 0 ? (
        <p className="mt-1 text-xs text-on-variant" data-testid="footprint-unplaced">
          有 {footprint.unplaced.length} 座坐过的城市还没有坐标，没有画在地图上：{footprint.unplaced.join("、")}。
        </p>
      ) : null}
    </>
  );
}
