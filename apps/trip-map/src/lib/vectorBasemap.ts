import L from "leaflet";
import { MaplibreGL } from "@maplibre/maplibre-gl-leaflet";
import { setWorkerUrl } from "maplibre-gl";
import "maplibre-gl/dist/maplibre-gl.css";
// MapLibre looks for its worker next to its own chunk, which a bundler does not produce;
// emit it as a same-origin asset and say where it is.
import workerUrl from "maplibre-gl/dist/maplibre-gl-worker.mjs?url";
import type { Map as GlMap } from "maplibre-gl";

setWorkerUrl(workerUrl);

/**
 * Optional vector basemap: a MapLibre GL map rendered under the Leaflet overlays, so
 * region polygons, labels, clicks, zoom and coordinates keep working as with PNG tiles.
 *
 * This module (and maplibre-gl with it) is only fetched when the vector basemap is
 * configured and the visitor turns the basemap on; see OsmProvinceMap.
 */

/** Without a loaded style and a first vector tile after this long, the PNG basemap takes over. */
export const VECTOR_TIMEOUT_MS = 20000;
/** Vector tiles that fail with none ever loaded before the PNG basemap takes over. */
const TILE_FAILURE_LIMIT = 3;

export type VectorHandle = {
  /** Remove the vector layer and stop watching it. Safe to call more than once. */
  remove: () => void;
};

type Internals = { _glMap?: GlMap | null; _container?: HTMLElement };

/** Whether this browser can create the WebGL 2 context MapLibre GL needs. */
export function webglAvailable(): boolean {
  try {
    return Boolean(document.createElement("canvas").getContext("webgl2"));
  } catch {
    return false;
  }
}

/**
 * The plugin creates its MapLibre map inside onAdd, which Leaflet may call from an event
 * handler, so a failure there (no WebGL) would escape as an uncaught error. This keeps it
 * inside the layer and reports it as an event.
 */
class GuardedLayer extends MaplibreGL {
  onAdd(map: L.Map): this {
    try {
      return super.onAdd(map);
    } catch (error) {
      this.fire("glfailed", { error });
      return this;
    }
  }

  onRemove(map: L.Map): this {
    const internals = this as unknown as Internals;
    if (!internals._glMap) {
      // onAdd failed before the GL map existed; only the container is left to remove.
      internals._container?.remove();
      return this;
    }
    return super.onRemove(map);
  }
}

type Options = {
  styleUrl: string;
  /** HTML credits; replaces the ones read from the style so they are always the formal text. */
  attribution: string;
  /** Called at most once, asynchronously, when the vector basemap cannot be used. */
  onFailure: (reason: string) => void;
};

/**
 * Add the vector basemap to a Leaflet map. Failures (no WebGL, style, sprite, font or
 * TileJSON errors, vector tiles that never load, a lost GL context, a timeout) are
 * reported once through onFailure, after which the caller should remove it and use PNG.
 */
export function addVectorBasemap(map: L.Map, options: Options): VectorHandle {
  let layer: GuardedLayer | null = null;
  let finished = false;
  let timer: ReturnType<typeof setTimeout> | undefined;

  const remove = () => {
    finished = true;
    clearTimeout(timer);
    const current = layer;
    layer = null;
    if (!current) return;
    try {
      map.removeLayer(current);
    } catch {
      // The map itself is being torn down; nothing is left to clean up.
    }
  };
  const fail = (reason: string) => {
    if (finished) return;
    finished = true;
    clearTimeout(timer);
    // Deferred so the caller always has its handle before it hears about a failure.
    setTimeout(() => options.onFailure(reason), 0);
  };

  if (!webglAvailable()) {
    fail("webgl-unavailable");
    return { remove };
  }

  const created = new GuardedLayer({
    style: options.styleUrl,
    attributionControl: { customAttribution: options.attribution },
    // Leaflet handles every gesture; the GL map only draws.
    interactive: false,
    fadeDuration: 150,
  } as ConstructorParameters<typeof MaplibreGL>[0]);
  layer = created;
  created.on("glfailed", () => fail("webgl-failed"));
  created.on("add", () => {
    const gl = created.getMaplibreMap();
    let loaded = false;
    let tilesOk = 0;
    let tilesFailed = 0;
    const vectorSource = (id?: string) =>
      Boolean(id && (gl.getSource(id) as { type?: string } | undefined)?.type === "vector");
    const judgeTiles = () => {
      if (tilesOk === 0 && tilesFailed >= TILE_FAILURE_LIMIT) fail("tiles-unavailable");
    };
    gl.on("load", () => {
      loaded = true;
    });
    gl.on("sourcedata", (event) => {
      const data = event as unknown as { tile?: unknown; sourceId?: string };
      if (data.tile && vectorSource(data.sourceId)) tilesOk++;
    });
    gl.on("idle", () => {
      // Everything requested has settled: vector tiles that all failed mean no basemap.
      if (tilesOk === 0 && tilesFailed > 0) fail("tiles-unavailable");
    });
    gl.on("error", (event) => {
      const data = event as unknown as { tile?: unknown; sourceId?: string };
      if (data.tile) {
        // One missing tile is not a reason to give up; raster sources are decoration.
        if (vectorSource(data.sourceId)) {
          tilesFailed++;
          judgeTiles();
        }
      } else if (!loaded) {
        // Style, TileJSON, sprite or font errors before the first render.
        fail("style-unavailable");
      }
    });
    gl.getCanvas().addEventListener("webglcontextlost", () => fail("context-lost"));
    timer = setTimeout(() => {
      if (!(loaded && tilesOk > 0)) fail("timeout");
    }, VECTOR_TIMEOUT_MS);
  });
  created.addTo(map);
  return { remove };
}
