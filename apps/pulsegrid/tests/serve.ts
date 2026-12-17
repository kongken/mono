import type { BrowserContext, Route } from "@playwright/test";

/** The reserved example host the e2e build points its style address at. */
export const TILE_HOST = "tiles.example.test";
export const STYLE_URL = `https://${TILE_HOST}/styles/liberty`;

const cors = { "access-control-allow-origin": "*" };

/** A small stand-in for the standard OpenFreeMap style: the OpenMapTiles source, a glyph server, and labels in three font stacks. */
const baseStyle = {
  version: 8,
  sources: { openmaptiles: { type: "vector", url: `https://${TILE_HOST}/planet` } },
  sprite: `https://${TILE_HOST}/sprites/ofm`,
  glyphs: `https://${TILE_HOST}/fonts/{fontstack}/{range}.pbf`,
  layers: [
    { id: "background", type: "background", paint: { "background-color": "#f8f4f0" } },
    { id: "water", type: "fill", source: "openmaptiles", "source-layer": "water", paint: { "fill-color": "#9ebdff" } },
    { id: "label_city", type: "symbol", source: "openmaptiles", "source-layer": "place", layout: { "text-field": ["get", "name"], "text-font": ["Noto Sans Regular"] } },
    { id: "label_country", type: "symbol", source: "openmaptiles", "source-layer": "place", layout: { "text-field": ["get", "name"], "text-font": ["Noto Sans Bold"] } },
    { id: "label_state", type: "symbol", source: "openmaptiles", "source-layer": "place", layout: { "text-field": ["get", "name"], "text-font": ["Noto Sans Italic"] } },
  ],
};

export type Behaviour = "ok" | "fail" | "abort";
export type Net = { style: number; tilejson: number; tiles: number; other: string[] };

/**
 * Answer the tile host and record who asked for what. Anything outside the app's own origin that is not the tile
 * host is logged in `other` (and the specs assert it stays empty), so a test can never reach a real server.
 */
export async function serve(context: BrowserContext, options: { style?: Behaviour; tiles?: Behaviour } = {}): Promise<Net> {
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
      return answer(route, options.tiles ?? "ok", { contentType: "application/x-protobuf", headers: cors, body: Buffer.alloc(0) });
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
