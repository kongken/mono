import { test, expect, type BrowserContext, type Page, type Route } from "@playwright/test";

// The optional OpenFreeMap vector basemap (VITE_VECTOR_BASEMAP_STYLE_URL). It is a build-time option, so these
// specs run against a second build (see playwright.config.ts) whose style address is the reserved host
// vector.example.test. Every request to that host and to the PNG source is answered here: the specs never reach
// a real tile server. The look of the real OpenFreeMap style is checked by hand (docs/trip-map/data-and-maps.md).

const baseURL = process.env.E2E_VECTOR_BASE_URL!;
const STYLE = "https://vector.example.test/styles/liberty";
const STORAGE = "shanhai-basemap-v1";
const PNG = Buffer.from(
  "iVBORw0KGgoAAAANSUhEUgAAAAEAAAABCAYAAAAfFcSJAAAADUlEQVR42mP8z8BQDwAEhQGAhKmMIQAAAABJRU5ErkJggg==",
  "base64",
);
const style = {
  version: 8,
  sources: { openmaptiles: { type: "vector", tiles: ["https://vector.example.test/planet/{z}/{x}/{y}.pbf"], minzoom: 0, maxzoom: 14 } },
  layers: [
    { id: "background", type: "background", paint: { "background-color": "#cfe3f4" } },
    { id: "water", type: "fill", source: "openmaptiles", "source-layer": "water", paint: { "fill-color": "#9ec5e8" } },
  ],
};

type Net = { vector: string[]; png: string[]; other: string[] };

/** Answer the vector host and the PNG source, and record who asked for what. */
async function serve(
  context: BrowserContext,
  options: { style?: "ok" | "fail" | "abort"; tiles?: "ok" | "fail"; png?: "ok" | "fail" } = {},
): Promise<Net> {
  const net: Net = { vector: [], png: [], other: [] };
  const answer = (route: Route, mode: string, ok: () => Parameters<Route["fulfill"]>[0]) =>
    mode === "abort" ? route.abort() : mode === "fail" ? route.fulfill({ status: 503, body: "unavailable" }) : route.fulfill(ok());
  await context.route("https://vector.example.test/**", (route) => {
    const url = route.request().url();
    net.vector.push(url);
    if (url.endsWith("/styles/liberty"))
      return answer(route, options.style ?? "ok", () => ({
        contentType: "application/json",
        headers: { "access-control-allow-origin": "*" },
        body: JSON.stringify(style),
      }));
    // An empty body is a valid vector tile with no layers.
    return answer(route, options.tiles ?? "ok", () => ({
      contentType: "application/x-protobuf",
      headers: { "access-control-allow-origin": "*" },
      body: Buffer.alloc(0),
    }));
  });
  await context.route("https://tile.openstreetmap.org/**", (route) => {
    net.png.push(route.request().url());
    return answer(route, options.png ?? "ok", () => ({ contentType: "image/png", body: PNG }));
  });
  context.on("request", (request) => {
    const url = new URL(request.url());
    if (!["vector.example.test", "tile.openstreetmap.org"].includes(url.host) && !request.url().startsWith(baseURL) && !/^(data|blob):/.test(request.url()))
      net.other.push(request.url());
  });
  return net;
}

const open = async (page: Page, basemap: "osm" | "off" | null) => {
  if (basemap) await page.addInitScript(([key, value]) => localStorage.setItem(key, value), [STORAGE, basemap]);
  await page.goto(baseURL);
  await expect(page.getByRole("button", { name: "广东 待探索" })).toBeVisible();
};
const toggle = (page: Page) => page.locator(".basemap-toggle");
const enterGuangdong = async (page: Page) => {
  await page.getByRole("button", { name: "广东 待探索" }).click();
  await expect(page.locator(".map-heading h2")).toContainText("广东");
};
const shenzhen = (page: Page) => page.locator("path.leaflet-interactive[aria-label^='深圳']");
/**
 * Tap 深圳 once the map has stopped: it glides for a moment after a zoom or a change of view, and a forced click does
 * not wait for that and may land beside the city.
 */
const tapShenzhen = async (page: Page) => {
  let last = "";
  await expect
    .poll(async () => {
      const before = last;
      last = JSON.stringify(await shenzhen(page).boundingBox());
      return last === before && (await page.locator(".osm-map .leaflet-zoom-anim").count()) === 0;
    }, { intervals: [300] })
    .toBe(true);
  await shenzhen(page).click({ force: true });
};
const vectorCanvas = (page: Page) => page.locator(".osm-map .leaflet-gl-layer canvas");
const noOverflow = (page: Page) => page.evaluate(() => document.documentElement.scrollWidth <= window.innerWidth);
const credits = (page: Page) => page.locator(".osm-map .leaflet-control-attribution");
const tileZooms = (urls: string[]) => urls.filter((u) => u.endsWith(".pbf")).map((u) => Number(u.match(/planet\/(\d+)\//)![1]));

test("off by default: no vector or PNG request, no map engine downloaded, the SVG map works", async ({ page, context }) => {
  const net = await serve(context);
  const files: string[] = [];
  page.on("request", (r) => files.push(r.url()));
  await open(page, null);
  await expect(toggle(page)).toHaveAttribute("aria-pressed", "false");
  await expect(toggle(page)).toHaveText("矢量底图");
  // The hint tells where the browser would go if the basemap were turned on.
  await expect(toggle(page)).toHaveAttribute("title", /vector\.example\.test/);
  await enterGuangdong(page);
  await page.getByRole("button", { name: "深圳市，标记去过" }).first().click();
  await expect(page.getByRole("button", { name: "深圳市，取消去过" }).first()).toBeVisible();
  expect(net.vector).toEqual([]);
  expect(net.png).toEqual([]);
  expect(net.other).toEqual([]);
  expect(files.filter((u) => /vectorBasemap|maplibre|leaflet-gl/i.test(u))).toEqual([]);
  expect(await noOverflow(page)).toBe(true);
});

test("on: the vector basemap draws under the borders; zoom, tap and credits work; no PNG request", async ({ page, context }) => {
  const net = await serve(context);
  await open(page, null);
  await enterGuangdong(page);
  await toggle(page).click();
  await expect(vectorCanvas(page)).toBeVisible();
  await expect(shenzhen(page)).toHaveCount(1);
  await expect.poll(() => tileZooms(net.vector).length).toBeGreaterThan(0);
  // Only the configured style host is asked; the map engine's worker is the site's own file.
  expect(net.vector[0]).toBe(STYLE);
  expect(net.png).toEqual([]);
  expect(net.other.filter((u) => !/\/assets\//.test(u))).toEqual([]);
  // The formal OpenFreeMap / OpenMapTiles / OpenStreetMap credits, as links.
  const c = credits(page);
  await expect(c.getByRole("link", { name: "OpenFreeMap" })).toHaveAttribute("href", "https://openfreemap.org");
  await expect(c.getByRole("link", { name: "© OpenMapTiles" })).toHaveAttribute("href", "https://www.openmaptiles.org/");
  await expect(c.getByRole("link", { name: "OpenStreetMap" })).toHaveAttribute("href", "https://www.openstreetmap.org/copyright");
  await expect(c).not.toContainText("Mapbox");
  // The vector layer is muted like the PNG tiles, and the Leaflet overlay still receives the pointer.
  await expect(page.locator(".osm-map .leaflet-tile-pane .leaflet-gl-layer")).toHaveCount(1);
  const before = Math.max(...tileZooms(net.vector));
  const seen = net.vector.length;
  for (let i = 0; i < 3; i++) await page.getByRole("button", { name: "放大地图" }).click();
  await expect.poll(() => Math.max(...tileZooms(net.vector))).toBeGreaterThan(before);
  expect(net.vector.length).toBeGreaterThan(seen);
  await page.getByRole("button", { name: "回到全省视图" }).click();
  // Tapping a city marks it, with the same colour and list state as on the SVG map.
  await tapShenzhen(page);
  await expect(shenzhen(page)).toHaveAttribute("aria-pressed", "true");
  await expect(page.getByRole("button", { name: "深圳市，取消去过" }).first()).toBeVisible();
  expect(await noOverflow(page)).toBe(true);
  await expect(page.getByText("加载失败")).toHaveCount(0);
});

test("the whole province comes back even when it is asked for while the map is still zooming", async ({ page, context }) => {
  await serve(context);
  await open(page, null);
  await enterGuangdong(page);
  await toggle(page).click();
  await expect(vectorCanvas(page)).toBeVisible();
  await expect(shenzhen(page)).toHaveCount(1);
  const width = async () => Math.round((await shenzhen(page).boundingBox())!.width);
  const whole = await width();
  // In the page, so that the second button is pressed within the animation of the first.
  const zoomed = await page.evaluate(async () => {
    const press = (name: string) => document.querySelector<HTMLButtonElement>(`.map-controls button[aria-label="${name}"]`)!.click();
    press("放大地图");
    for (let i = 0; i < 60; i++) {
      await new Promise((next) => requestAnimationFrame(next));
      if (!document.querySelector(".osm-map .leaflet-zoom-anim")) continue;
      press("回到全省视图");
      return true;
    }
    return false;
  });
  expect(zoomed).toBe(true);
  await expect(page.locator(".osm-map .leaflet-zoom-anim")).toHaveCount(0);
  await expect.poll(width).toBe(whole);
});

test("the national view uses the vector basemap too, and turning it off restores the SVG map", async ({ page, context }) => {
  const net = await serve(context);
  await open(page, "osm");
  await expect(vectorCanvas(page)).toBeVisible();
  await expect(page.locator(".osm-map path.leaflet-interactive").first()).toBeVisible();
  await expect.poll(() => tileZooms(net.vector).length).toBeGreaterThan(0);
  expect(net.png).toEqual([]);
  await toggle(page).click();
  await expect(page.locator(".osm-map")).toHaveCount(0);
  await expect(page.locator("g.map-region").first()).toBeVisible();
  expect(await page.evaluate((k) => localStorage.getItem(k), STORAGE)).toBe("off");
  // The SVG map has its own zoom buttons again.
  await page.getByRole("button", { name: "放大地图" }).click();
});

test("the style is unavailable: the PNG basemap takes over, with its own credits, and tapping still works", async ({ page, context }) => {
  const net = await serve(context, { style: "fail" });
  await open(page, null);
  await enterGuangdong(page);
  await toggle(page).click();
  await expect(page.getByText(/矢量底图不可用，已改用/)).toBeVisible();
  await expect.poll(() => net.png.length).toBeGreaterThan(0);
  await expect(page.locator(".osm-map .leaflet-tile-pane img.leaflet-tile").first()).toBeAttached();
  await expect(vectorCanvas(page)).toHaveCount(0);
  await expect(credits(page)).toContainText("OpenStreetMap");
  await expect(credits(page)).not.toContainText("OpenFreeMap");
  await tapShenzhen(page);
  await expect(shenzhen(page)).toHaveAttribute("aria-pressed", "true");
  // The failure is remembered for the page session: no new style request on the next province.
  const asked = net.vector.length;
  await page.getByRole("button", { name: "返回全国地图" }).click();
  await expect(page.locator(".osm-map")).toBeVisible();
  expect(net.vector.length).toBe(asked);
});

test("the style loads but the map data does not: the PNG basemap takes over", async ({ page, context }) => {
  const net = await serve(context, { tiles: "fail" });
  await open(page, "osm");
  await expect(page.getByText(/矢量底图不可用，已改用/)).toBeVisible();
  await expect.poll(() => net.png.length).toBeGreaterThan(0);
  await expect(vectorCanvas(page)).toHaveCount(0);
});

test("the style host is unreachable: the PNG basemap takes over", async ({ page, context }) => {
  const net = await serve(context, { style: "abort", tiles: "fail" });
  await open(page, "osm");
  await expect(page.getByText(/矢量底图不可用，已改用/)).toBeVisible();
  await expect.poll(() => net.png.length).toBeGreaterThan(0);
});

test("without WebGL the PNG basemap is used and the style is never requested", async ({ page, context }) => {
  const net = await serve(context);
  await page.addInitScript(() => {
    const original = HTMLCanvasElement.prototype.getContext;
    HTMLCanvasElement.prototype.getContext = function (this: HTMLCanvasElement, type: string, ...rest: unknown[]) {
      if (/webgl/i.test(type)) return null;
      return (original as (...args: unknown[]) => unknown).call(this, type, ...rest);
    } as typeof original;
  });
  await open(page, "osm");
  await expect(page.getByText(/矢量底图不可用，已改用/)).toBeVisible();
  await expect.poll(() => net.png.length).toBeGreaterThan(0);
  expect(net.vector.filter((u) => u.endsWith("/styles/liberty"))).toEqual([]);
});

test("vector and PNG both unavailable: a notice, and the basemap can be closed for the offline SVG map", async ({ page, context }) => {
  await serve(context, { style: "abort", tiles: "fail", png: "fail" });
  await open(page, "osm");
  await expect(page.getByText(/加载失败，可关闭底图后继续浏览/)).toBeVisible();
  // Region marking works on top of the blank basemap, and closing it restores the offline SVG map.
  await expect(page.locator(".osm-map path.leaflet-interactive").first()).toBeVisible();
  await toggle(page).click();
  await expect(page.locator(".osm-map")).toHaveCount(0);
  await enterGuangdong(page);
  await page.getByRole("button", { name: "深圳市，标记去过" }).first().click();
  await expect(page.getByRole("button", { name: "深圳市，取消去过" }).first()).toBeVisible();
  expect(await noOverflow(page)).toBe(true);
});
