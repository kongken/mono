import { expect, type BrowserContext, type Page, type Route } from "@playwright/test";
import { buildingTile, type Building } from "./mvt.ts";

/** The reserved example host the e2e build points its style address at. */
export const TILE_HOST = "tiles.example.test";
export const STYLE_URL = `https://${TILE_HOST}/styles/liberty`;

const cors = { "access-control-allow-origin": "*" };

const baseStyle = {
  version: 8,
  sources: { openmaptiles: { type: "vector", url: `https://${TILE_HOST}/planet` } },
  sprite: `https://${TILE_HOST}/sprites/ofm`,
  glyphs: `https://${TILE_HOST}/fonts/{fontstack}/{range}.pbf`,
  layers: [
    { id: "background", type: "background", paint: { "background-color": "#f8f4f0" } },
    { id: "building", type: "fill", source: "openmaptiles", "source-layer": "building", minzoom: 13, maxzoom: 14, paint: { "fill-color": "#d9d9d9" } },
    // Like the real Liberty style, which already carries an extrusion layer for the same data.
    { id: "building-3d", type: "fill-extrusion", source: "openmaptiles", "source-layer": "building", minzoom: 14, filter: ["!", ["has", "hide_3d"]], paint: { "fill-extrusion-base": ["get", "render_min_height"], "fill-extrusion-color": "#d9d9d9", "fill-extrusion-height": ["get", "render_height"], "fill-extrusion-opacity": 0.8 } },
    { id: "water", type: "fill", source: "openmaptiles", "source-layer": "water", paint: { "fill-color": "#9ebdff" } },
    { id: "label_city", type: "symbol", source: "openmaptiles", "source-layer": "place", layout: { "text-field": ["get", "name"], "text-font": ["Noto Sans Regular"] } },
    { id: "label_country", type: "symbol", source: "openmaptiles", "source-layer": "place", layout: { "text-field": ["get", "name"], "text-font": ["Noto Sans Bold"] } },
    { id: "label_state", type: "symbol", source: "openmaptiles", "source-layer": "place", layout: { "text-field": ["get", "name"], "text-font": ["Noto Sans Italic"] } },
  ],
};

export type Behaviour = "ok" | "fail" | "abort";
/**
 * What the tiles hold. "none" is an empty tile; the others carry a `building` layer: "tall" has buildings with heights
 * (one with a base above the ground, one hidden for 3D that must not stand up); "hidden" only a footprint hidden for
 * 3D, "flat" only footprints without any height.
 */
export type Buildings = "none" | "tall" | "hidden" | "flat";

const FOOTPRINTS: Record<Exclude<Buildings, "none">, Building[]> = {
  tall: [
    { x: 400, y: 400, size: 1200, properties: { render_height: 60, render_min_height: 0 } },
    { x: 2200, y: 400, size: 1200, properties: { render_height: 90, render_min_height: 30 } },
    { x: 400, y: 2400, size: 1200, properties: { render_height: 120, hide_3d: true } },
    { x: 2200, y: 2400, size: 1200, properties: {} },
  ],
  hidden: [{ x: 400, y: 400, size: 3000, properties: { render_height: 120, hide_3d: true } }],
  flat: [{ x: 400, y: 400, size: 3000, properties: { render_min_height: 0 } }],
};
export type Net = { style: number; tilejson: number; tiles: number; other: string[] };

/**
 * Wait until more than `seen` tiles have been asked for and no further one is for half a second. Call it before
 * counting requests: a map that has just been opened or moved still asks for the tiles of its view.
 */
export async function tilesSettled(page: Page, net: Net, seen = 0): Promise<void> {
  await expect
    .poll(async () => {
      const before = net.tiles;
      await page.waitForTimeout(500);
      return before > seen && net.tiles === before;
    }, { timeout: 15000 })
    .toBe(true);
}

/** Answer the tile host and record who asked for what; anything outside the app's own origin is logged in `other`. */
export async function serve(context: BrowserContext, options: { style?: Behaviour; tiles?: Behaviour; buildings?: Buildings } = {}): Promise<Net> {
  const net: Net = { style: 0, tilejson: 0, tiles: 0, other: [] };
  const answer = (route: Route, mode: Behaviour, ok: Parameters<Route["fulfill"]>[0]) =>
    mode === "abort" ? route.abort() : mode === "fail" ? route.fulfill({ status: 503, headers: cors, body: "unavailable" }) : route.fulfill(ok);
  await context.route(`https://${TILE_HOST}/**`, (route) => {
    const url = new URL(route.request().url());
    if (url.pathname === "/styles/liberty") {
      net.style++;
      return answer(route, options.style ?? "ok", { contentType: "application/json", headers: cors, body: JSON.stringify(baseStyle) });
    }
    if (url.pathname === "/planet") {
      net.tilejson++;
      return route.fulfill({
        contentType: "application/json",
        headers: cors,
        body: JSON.stringify({ tilejson: "3.0.0", tiles: [`https://${TILE_HOST}/planet/v1/{z}/{x}/{y}.pbf`], minzoom: 0, maxzoom: 14, vector_layers: [] }),
      });
    }
    if (url.pathname.endsWith(".pbf") && url.pathname.startsWith("/planet/")) {
      net.tiles++;
      // An empty body is a valid vector tile with no layers.
      const kind = options.buildings ?? "none";
      return answer(route, options.tiles ?? "ok", { contentType: "application/x-protobuf", headers: cors, body: kind === "none" ? Buffer.alloc(0) : buildingTile(FOOTPRINTS[kind]) });
    }
    net.other.push(url.pathname);
    return route.fulfill({ status: 404, headers: cors, body: "" });
  });
  context.on("request", (request) => {
    const url = new URL(request.url());
    if (url.host !== TILE_HOST && url.hostname !== "127.0.0.1" && !/^(data|blob):/.test(request.url())) net.other.push(request.url());
  });
  return net;
}
