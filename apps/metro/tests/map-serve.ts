// The metro copy of apps/flight/tests/map-serve.ts (applications do not import from each other).
import type { BrowserContext, Route } from "@playwright/test";

/** The reserved example host the map build points its style address at; no spec reaches a real map server. */
export const TILE_HOST = "tiles.example.test";
export const STYLE_URL = `https://${TILE_HOST}/styles/liberty`;
/** The cookie planted for the tile host: a request that carries it was not anonymous. */
export const TILE_COOKIE = { name: "tile_host_session", value: "must-never-be-sent" };

const cors = { "access-control-allow-origin": "*" };

// A style with the two layers the page needs to prove it draws: no sprite and no glyphs, so the only requests are
// the style, its TileJSON and the vector tiles.
const style = {
  version: 8,
  sources: { openmaptiles: { type: "vector", url: `https://${TILE_HOST}/planet` } },
  layers: [
    { id: "background", type: "background", paint: { "background-color": "#f8f4f0" } },
    { id: "water", type: "fill", source: "openmaptiles", "source-layer": "water", paint: { "fill-color": "#9ebdff" } },
  ],
};

/** `hang` never answers: the request stays open, as a host that accepts the connection and says nothing. */
export type Behaviour = "ok" | "fail" | "missing" | "abort" | "hang";

export interface TileHost {
  /** How the style, the TileJSON and the tiles are answered; change them between a failure and its retry. */
  mode: { style: Behaviour; tilejson: Behaviour; tiles: Behaviour };
  counts: { style: number; tilejson: number; tiles: number; control: number };
  /** `z/x/y` of every tile asked for. */
  tiles: string[];
  /** Every request to the tile host that carried a Cookie, Authorization or similar header. */
  identified: string[];
  /** Everything outside the page's own origin that is not the tile host. */
  strays: string[];
  /** Whether the harness can see a cookie at all (a control request made with credentials). */
  sawControlCookie: boolean;
}

/** Answer the tile host and record who asked for what. Anything not the page's own origin and not the tile host is a stray. */
export async function serveTiles(context: BrowserContext, origin: string): Promise<TileHost> {
  const host: TileHost = {
    mode: { style: "ok", tilejson: "ok", tiles: "ok" },
    counts: { style: 0, tilejson: 0, tiles: 0, control: 0 },
    tiles: [],
    identified: [],
    strays: [],
    sawControlCookie: false,
  };
  const answer = (route: Route, mode: Behaviour, ok: Parameters<Route["fulfill"]>[0]) =>
    mode === "hang" ? new Promise<void>(() => {}) : mode === "abort" ? route.abort() : mode === "missing" ? route.fulfill({ status: 404, headers: cors, body: "" }) : mode === "fail" ? route.fulfill({ status: 503, headers: cors, body: "unavailable" }) : route.fulfill(ok);

  await context.route(`https://${TILE_HOST}/**`, async (route) => {
    const request = route.request();
    const url = new URL(request.url());
    const headers = await request.allHeaders();
    const carried = ["cookie", "authorization", "x-csrf-token", "proxy-authorization"].filter((name) => headers[name]);
    if (url.pathname === "/control") {
      host.counts.control++;
      host.sawControlCookie ||= Boolean(headers["cookie"]);
      return route.fulfill({ status: 204, headers: { ...cors, "access-control-allow-credentials": "true", "access-control-allow-origin": origin } });
    }
    if (carried.length > 0) host.identified.push(`${url.pathname} (${carried.join(", ")})`);
    if (url.pathname === "/styles/liberty") {
      host.counts.style++;
      return answer(route, host.mode.style, { contentType: "application/json", headers: cors, body: JSON.stringify(style) });
    }
    if (url.pathname === "/planet") {
      host.counts.tilejson++;
      return answer(route, host.mode.tilejson, {
        contentType: "application/json",
        headers: cors,
        body: JSON.stringify({ tilejson: "3.0.0", tiles: [`https://${TILE_HOST}/planet/v1/{z}/{x}/{y}.pbf`], minzoom: 0, maxzoom: 14, vector_layers: [] }),
      });
    }
    const tile = /^\/planet\/v1\/(\d+)\/(\d+)\/(\d+)\.pbf$/.exec(url.pathname);
    if (tile) {
      host.counts.tiles++;
      host.tiles.push(`${tile[1]}/${tile[2]}/${tile[3]}`);
      // An empty body is a valid vector tile with no layers.
      return answer(route, host.mode.tiles, { contentType: "application/x-protobuf", headers: cors, body: Buffer.alloc(0) });
    }
    host.strays.push(url.pathname);
    return route.fulfill({ status: 404, headers: cors, body: "" });
  });
  context.on("request", (request) => {
    const url = new URL(request.url());
    if (url.origin !== origin && url.host !== TILE_HOST && !/^(data|blob):/.test(request.url())) host.strays.push(request.url());
  });
  return host;
}

/** The slippy-map tile (z/x/y) that contains a position. MapLibre's tiles at zoom z are the 2^z grid of this scheme. */
export function tileOf(lat: number, lng: number, z: number): string {
  const n = 2 ** z;
  const x = Math.floor(((lng + 180) / 360) * n);
  const rad = (lat * Math.PI) / 180;
  const y = Math.floor(((1 - Math.log(Math.tan(rad) + 1 / Math.cos(rad)) / Math.PI) / 2) * n);
  return `${z}/${x}/${y}`;
}
