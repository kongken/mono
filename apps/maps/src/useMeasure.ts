import { Marker, type GeoJSONSourceSpecification, type GeoJSONSource, type Map as GlMap } from "maplibre-gl";
import { useCallback, useEffect, useRef, useState } from "react";
import { MAX_POINTS, pathCoordinates } from "./lib/measure.ts";
import { snapPin, type Pin } from "./lib/pinHash.ts";

const SOURCE = "oz-measure-line";
const CASING = "oz-measure-casing";
const LINE = "oz-measure-line";

function lineData(points: readonly Pin[]): GeoJSONSourceSpecification["data"] {
  const coordinates = pathCoordinates(points);
  return {
    type: "FeatureCollection",
    features: coordinates.length < 2 ? [] : [{ type: "Feature", properties: {}, geometry: { type: "LineString", coordinates } }],
  };
}

/**
 * Draw the measured line, adding its source and layers when the style does not have them yet. A style that is
 * still loading cannot take them; the caller draws again on `style.load`, which is also how the line survives a
 * theme change (a new style starts without it).
 */
function drawLine(map: GlMap, points: readonly Pin[]) {
  try {
    const data = lineData(points);
    const source = map.getSource(SOURCE) as GeoJSONSource | undefined;
    if (source) {
      source.setData(data);
      return;
    }
    map.addSource(SOURCE, { type: "geojson", data });
    map.addLayer({ id: CASING, type: "line", source: SOURCE, layout: { "line-cap": "round", "line-join": "round" }, paint: { "line-color": "#ffffff", "line-width": 8, "line-opacity": 0.9 } });
    map.addLayer({ id: LINE, type: "line", source: SOURCE, layout: { "line-cap": "round", "line-join": "round" }, paint: { "line-color": "#d9480f", "line-width": 4 } });
  } catch {
    // The style is not ready: `style.load` draws it.
  }
}

function removeLine(map: GlMap) {
  try {
    for (const id of [LINE, CASING]) if (map.getLayer(id)) map.removeLayer(id);
    if (map.getSource(SOURCE)) map.removeSource(SOURCE);
  } catch {
    // Nothing to remove from a style that is gone.
  }
}

function pointElement(number: number): HTMLElement {
  const element = document.createElement("div");
  element.className = number === 1 ? "measure-point start" : "measure-point";
  element.textContent = String(number);
  element.setAttribute("aria-hidden", "true");
  // A click on a point is not a click on the map under it.
  element.addEventListener("click", (event) => event.stopPropagation());
  return element;
}

/**
 * The state of the distance-measuring mode: whether it is on, the points chosen in it, and their markers and line
 * on the map. While it is on, a tap on the map adds a point instead of placing the pin. Nothing here reads the
 * address or the browser's location, so measuring never changes what a shared link says.
 */
export function useMeasure(map: GlMap | null) {
  const [active, setActive] = useState(false);
  const [points, setPoints] = useState<Pin[]>([]);
  /** For handlers that outlive a render: the map's click handler and a location answer that arrives later. */
  const activeRef = useRef(false);
  const pointsRef = useRef<Pin[]>([]);
  const markers = useRef<Marker[]>([]);

  const commit = useCallback((next: Pin[]) => {
    pointsRef.current = next;
    setPoints(next);
  }, []);

  /** Add a point at the end; a point on top of the last one and a point past the limit are not added. */
  const addPoint = useCallback(
    (point: Pin): boolean => {
      const snapped = snapPin(point);
      const current = pointsRef.current;
      const last = current[current.length - 1];
      if (current.length >= MAX_POINTS || (last && last.lat === snapped.lat && last.lng === snapped.lng)) return false;
      commit([...current, snapped]);
      return true;
    },
    [commit],
  );

  /** Make a point the first one, if the mode is on and nothing has been chosen yet (a position answer can arrive late). */
  const startAt = useCallback((point: Pin): boolean => activeRef.current && pointsRef.current.length === 0 && addPoint(point), [addPoint]);

  const enter = useCallback(() => {
    activeRef.current = true;
    setActive(true);
  }, []);

  /** Leave the mode and forget the measurement: the pin, the share link and the map click are as they were. */
  const exit = useCallback(() => {
    activeRef.current = false;
    setActive(false);
    commit([]);
  }, [commit]);

  const undo = useCallback(() => commit(pointsRef.current.slice(0, -1)), [commit]);
  const clear = useCallback(() => commit([]), [commit]);

  // A tap on the map is a point while the mode is on; Escape leaves it.
  useEffect(() => {
    if (!map || !active) return;
    const onClick = (event: { lngLat: { lat: number; wrap: () => { lng: number } } }) => addPoint({ lat: event.lngLat.lat, lng: event.lngLat.wrap().lng });
    const onKey = (event: KeyboardEvent) => {
      const target = event.target as HTMLElement | null;
      // Escape in a field, or while an input method is composing, belongs to that field; so does Escape in the
      // saved-places list, which it closes.
      if (event.key !== "Escape" || event.isComposing || target?.closest("input, textarea, select, [contenteditable], .panel.favorites")) return;
      exit();
    };
    const canvas = map.getCanvas();
    canvas.style.cursor = "crosshair";
    map.on("click", onClick);
    window.addEventListener("keydown", onKey);
    return () => {
      canvas.style.cursor = "";
      map.off("click", onClick);
      window.removeEventListener("keydown", onKey);
    };
  }, [map, active, addPoint, exit]);

  // The markers and the line follow the points.
  useEffect(() => {
    if (!map) return;
    const held = markers.current;
    while (held.length > points.length) held.pop()?.remove();
    points.forEach((point, index) => {
      const marker = (held[index] ??= new Marker({ element: pointElement(index + 1) }));
      marker.setLngLat([point.lng, point.lat]).addTo(map);
    });
    if (points.length < 2 && !map.getSource(SOURCE)) return;
    drawLine(map, points);
    const redraw = () => drawLine(map, points);
    map.on("style.load", redraw);
    return () => void map.off("style.load", redraw);
  }, [map, points]);

  // Without a map (it is being torn down) the markers go with it.
  useEffect(() => {
    if (!map) return;
    const held = markers.current;
    return () => {
      for (const marker of held.splice(0)) marker.remove();
      removeLine(map);
    };
  }, [map]);

  return { active, activeRef, points, enter, exit, undo, clear, addPoint, startAt };
}
