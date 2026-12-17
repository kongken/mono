import type { Map as GlMap } from "maplibre-gl";
import { useCallback, useMemo, useRef, useState, type RefObject } from "react";
import {
  buildingHint,
  clampPitch,
  extrudedInView,
  MAX_PITCH,
  normalizeBearing,
  applyBuildings,
  START_PITCH,
  TILT_STEP,
  TURN_STEP,
  type BuildingHint,
} from "./lib/buildings3d.ts";
import type { Theme } from "./lib/theme.ts";

const EASE_MS = 400;

export type ViewModeState = {
  /** 3D buildings are on: the map may be tilted and turned. Off is the flat map every visit starts with. */
  enabled: boolean;
  bearing: number;
  pitch: number;
  /** Buildings standing in the view at the last time the map was idle; null until it has been looked at. */
  extruded: number | null;
};

const FLAT: ViewModeState = { enabled: false, bearing: 0, pitch: 0, extruded: null };

function duration(): number {
  return window.matchMedia?.("(prefers-reduced-motion: reduce)").matches ? 0 : EASE_MS;
}

/** Tilt and turn by hand (mouse, touch, keyboard) only while 3D is on; the flat map stays flat. */
function allowGestures(map: GlMap, on: boolean) {
  map.setMaxPitch(on ? MAX_PITCH : 0);
  if (on) {
    map.dragRotate.enable();
    map.touchZoomRotate.enableRotation();
    map.touchPitch.enable();
    map.keyboard.enableRotation();
  } else {
    map.dragRotate.disable();
    map.touchZoomRotate.disableRotation();
    map.touchPitch.disable();
    map.keyboard.disableRotation();
  }
}

/**
 * The 3D view of the map: stand the buildings up, tilt, turn, face north, and go back to the flat map. The map
 * itself is created by the page; `bind` hands it over (and gives a way to let go). Nothing here moves the centre or the
 * zoom, so the view in the address is the same before, during and after, and 2D is what a new page starts with.
 */
export function useViewMode(themeRef: RefObject<Theme>) {
  const mapRef = useRef<GlMap | null>(null);
  const enabledRef = useRef(false);
  const shownRef = useRef(false);
  /** Where an ease started by a button is heading, so a second press builds on the first instead of the frame it is at. */
  const heading = useRef<{ bearing?: number; pitch?: number }>({});
  const settleTimer = useRef<ReturnType<typeof setTimeout> | undefined>(undefined);
  const hasSourceRef = useRef(true);
  const [state, setState] = useState<ViewModeState>(FLAT);
  const [hint, setHint] = useState<BuildingHint | null>(null);

  const readCamera = useCallback((map: GlMap) => {
    const bearing = Math.round(normalizeBearing(map.getBearing()));
    const pitch = Math.round(map.getPitch());
    setState((current) => (current.bearing === bearing && current.pitch === pitch ? current : { ...current, bearing, pitch }));
  }, []);

  /** Draw the buildings, flat or standing, into the style that is showing now (also after a theme switch replaced it). */
  const put = useCallback((map: GlMap) => {
    const mode = enabledRef.current ? "3d" : "flat";
    const { hasSource } = applyBuildings(map, themeRef.current, mode);
    hasSourceRef.current = hasSource;
    shownRef.current = mode === "3d" && hasSource;
  }, [themeRef]);

  /** The note under the map: refreshed from what is drawn when the map is idle, from the zoom alone while it moves. */
  const look = useCallback((map: GlMap, settled: boolean) => {
    if (!enabledRef.current) {
      setHint(null);
      return;
    }
    const zoomed = buildingHint({ zoom: map.getZoom(), hasSource: hasSourceRef.current, extruded: null });
    if (!settled) {
      setHint((current) => (zoomed ?? (current?.kind === "no-buildings" ? current : null)));
      return;
    }
    const extruded = hasSourceRef.current ? extrudedInView(map) : 0;
    setState((current) => (current.extruded === extruded ? current : { ...current, extruded }));
    setHint(buildingHint({ zoom: map.getZoom(), hasSource: hasSourceRef.current, extruded }));
  }, []);

  /** Finish going back to 2D once the camera has come to rest: take the layer out and lock the map flat. */
  const settleFlat = useCallback((map: GlMap) => {
    if (enabledRef.current || mapRef.current !== map) return;
    if (!shownRef.current && map.getPitch() === 0 && map.getBearing() === 0) return;
    allowGestures(map, false);
    if (map.getPitch() !== 0 || map.getBearing() !== 0) map.jumpTo({ pitch: 0, bearing: 0 });
    put(map);
    readCamera(map);
  }, [put, readCamera]);

  const bind = useCallback(
    (map: GlMap) => {
      mapRef.current = map;
      enabledRef.current = false;
      shownRef.current = false;
      hasSourceRef.current = true;
      setState(FLAT);
      setHint(null);
      allowGestures(map, false);
      const onStyle = () => {
        put(map);
        look(map, false);
      };
      const onCamera = () => readCamera(map);
      const onMoveEnd = () => {
        heading.current = {};
        settleFlat(map);
        look(map, false);
      };
      const onIdle = () => look(map, true);
      map.on("style.load", onStyle);
      map.on("rotate", onCamera);
      map.on("pitch", onCamera);
      map.on("moveend", onMoveEnd);
      map.on("idle", onIdle);
      return () => {
        map.off("style.load", onStyle);
        map.off("rotate", onCamera);
        map.off("pitch", onCamera);
        map.off("moveend", onMoveEnd);
        map.off("idle", onIdle);
        clearTimeout(settleTimer.current);
        if (mapRef.current === map) mapRef.current = null;
      };
    },
    [look, put, readCamera, settleFlat],
  );

  const turnOn = useCallback(() => {
    const map = mapRef.current;
    if (!map || enabledRef.current) return;
    enabledRef.current = true;
    setState({ enabled: true, bearing: Math.round(normalizeBearing(map.getBearing())), pitch: Math.round(map.getPitch()), extruded: null });
    allowGestures(map, true);
    put(map);
    look(map, false);
    // Only the tilt changes: the centre and the zoom stay where they are.
    map.easeTo({ pitch: Math.max(map.getPitch(), START_PITCH), duration: duration() });
  }, [look, put]);

  const reset2D = useCallback(() => {
    const map = mapRef.current;
    if (!map || !enabledRef.current) return;
    enabledRef.current = false;
    setState((current) => ({ ...current, enabled: false, extruded: null }));
    setHint(null);
    // The gestures are locked now so nothing turns the map again on the way down; the layer goes when it is flat.
    map.dragRotate.disable();
    map.touchZoomRotate.disableRotation();
    map.touchPitch.disable();
    map.keyboard.disableRotation();
    const ms = duration();
    map.easeTo({ pitch: 0, bearing: 0, duration: ms });
    // `moveend` normally finishes the job; this is for an ease that has nothing to move and so never ends.
    clearTimeout(settleTimer.current);
    settleTimer.current = setTimeout(() => settleFlat(map), ms + 100);
  }, [settleFlat]);

  const toggle = useCallback(() => (enabledRef.current ? reset2D() : turnOn()), [reset2D, turnOn]);

  const resetNorth = useCallback(() => {
    const previous = heading.current;
    mapRef.current?.easeTo({ bearing: 0, duration: duration() });
    // After the ease starts: stopping the one before it ends it with a `moveend`, which clears this.
    heading.current = { ...previous, bearing: 0 };
  }, []);

  const tilt = useCallback((direction: 1 | -1) => {
    const map = mapRef.current;
    if (!map || !enabledRef.current) return;
    const pitch = clampPitch((heading.current.pitch ?? map.getPitch()) + direction * TILT_STEP);
    const previous = heading.current;
    map.easeTo({ pitch, duration: duration() });
    heading.current = { ...previous, pitch };
  }, []);

  const turn = useCallback((direction: 1 | -1) => {
    const map = mapRef.current;
    if (!map || !enabledRef.current) return;
    const bearing = (heading.current.bearing ?? map.getBearing()) - direction * TURN_STEP;
    const previous = heading.current;
    map.easeTo({ bearing, duration: duration() });
    heading.current = { ...previous, bearing };
  }, []);

  const actions = useMemo(() => ({ toggle, resetNorth, reset2D, tilt, turn }), [toggle, resetNorth, reset2D, tilt, turn]);
  return { state, hint, bind, actions };
}
