import { expect, test, type Page } from "@playwright/test";
import { setup } from "./support";
import { serveTiles, TILE_COOKIE, TILE_HOST, tileOf, type TileHost } from "./map-serve";

// The optional geographic map, in a build with VITE_METRO_MAP_STYLE_URL set to the reserved example host
// (playwright.config.ts). The build without it is covered by nomap.spec.ts.

const SHANGHAI = { latitudeDeg: 31.2304, longitudeDeg: 121.4737 };
const SCHEMATIC = "https://img.example.test/sh.svg";
const origin = () => new URL(test.info().project.use.baseURL!).origin;

async function openCity(page: Page, opts: { city?: Record<string, unknown>; host?: (h: TileHost) => void; signedIn?: boolean } = {}) {
  const requests: string[] = [];
  page.on("request", (r) => requests.push(r.url()));
  const { fake } = await setup(page, { signedIn: opts.signedIn });
  Object.assign(fake.state.cities[0]!, { mapSvgUrl: SCHEMATIC, ...SHANGHAI, ...opts.city });
  const host = await serveTiles(page.context(), origin());
  await page.context().route("https://img.example.test/**", (r) => r.fulfill({ contentType: "image/svg+xml", body: '<svg xmlns="http://www.w3.org/2000/svg" width="40" height="20"/>' }));
  opts.host?.(host);
  await page.goto("/cities/shanghai");
  await expect(page.getByTestId("line-sh-1")).toBeVisible();
  return { host, fake, requests };
}

const map = (page: Page) => page.getByTestId("city-map");
const tab = (page: Page, name: string) => page.getByRole("tab", { name, exact: true });
const ready = async (page: Page) => {
  await expect(map(page)).toHaveAttribute("data-map-state", "ready", { timeout: 30000 });
  await expect(page.locator("canvas.maplibregl-canvas")).toBeVisible();
};
const noOverflow = (page: Page) => page.evaluate(() => document.documentElement.scrollWidth <= window.innerWidth);
const mapRequests = (urls: string[]) => urls.filter((u) => new URL(u).host === TILE_HOST || /CityMap|maplibre/i.test(u));

test("the schematic map is open first and nothing of the geographic map is fetched until its tab is opened", async ({ page }) => {
  const { host, requests } = await openCity(page);
  await expect(tab(page, "示意线路图")).toHaveAttribute("aria-selected", "true");
  await expect(page.getByRole("img", { name: "上海线路图" })).toBeVisible();
  await expect(map(page)).toHaveCount(0);
  await page.waitForTimeout(300);
  expect(mapRequests(requests)).toEqual([]);

  await tab(page, "地图").click();
  await ready(page);
  // This build names no geographic package, so the map is the plain base map: no manifest is asked for, and the note
  // and credit are the base map's own.
  await expect(page.getByTestId("city-map-canvas")).toHaveAttribute("data-overlay", "off");
  expect(requests.filter((u) => /manifest\.json|\.geojson/.test(u))).toEqual([]);
  await expect(page.getByRole("img", { name: "上海线路图" })).toHaveCount(0);
  await expect(page.getByRole("tabpanel", { name: "地图" })).toBeVisible();
  // Centred on the catalogue's position.
  expect(host.tiles).toContain(tileOf(SHANGHAI.latitudeDeg, SHANGHAI.longitudeDeg, 10));
  // The canvas fills the frame, and the page does not scroll sideways.
  const frame = (await page.getByTestId("city-map-frame").boundingBox())!;
  const canvas = (await page.locator("canvas.maplibregl-canvas").boundingBox())!;
  expect(canvas.width).toBeGreaterThanOrEqual(frame.width - 2);
  expect(canvas.height).toBeGreaterThanOrEqual(frame.height - 2);
  expect(await noOverflow(page)).toBe(true);

  // Named and explained; the page shows the whole credit itself.
  await expect(page.getByRole("group", { name: "上海地理底图" })).toHaveAttribute("aria-describedby", "city-map-help");
  await expect(page.getByTestId("city-map-note")).toContainText("不含本站的线路与乘坐记录");
  await expect(page.locator(".maplibregl-ctrl-attrib")).toHaveCount(0);
  const credit = page.getByLabel("地图署名");
  await expect(credit).toHaveText("OpenFreeMap · © OpenMapTiles · Data from OpenStreetMap");
  await expect(credit.getByRole("link", { name: "Data from OpenStreetMap" })).toHaveAttribute("href", "https://www.openstreetmap.org/copyright");

  await tab(page, "示意线路图").click();
  await expect(page.getByRole("img", { name: "上海线路图" })).toBeVisible();
  await expect(page.locator("canvas")).toHaveCount(0);
});

test("the tabs work from the keyboard", async ({ page }) => {
  await openCity(page);
  await tab(page, "示意线路图").focus();
  await page.keyboard.press("ArrowRight");
  await expect(tab(page, "地图")).toBeFocused();
  await expect(tab(page, "地图")).toHaveAttribute("aria-selected", "true");
  await page.keyboard.press("Home");
  await expect(tab(page, "示意线路图")).toBeFocused();
  await expect(tab(page, "示意线路图")).toHaveAttribute("aria-selected", "true");
});

test("a city without a schematic map shows the geographic one directly; without a position there is none", async ({ page }) => {
  const { fake, host } = await openCity(page, { city: { mapSvgUrl: "" } });
  await expect(page.getByRole("tablist")).toHaveCount(0);
  await expect(page.getByRole("heading", { name: "地图", exact: true })).toBeVisible();
  await ready(page);

  Object.assign(fake.state.cities[0]!, { mapSvgUrl: SCHEMATIC, latitudeDeg: undefined, longitudeDeg: undefined });
  fake.state.version++;
  const asked = host.counts.style;
  await page.reload();
  await expect(page.getByRole("img", { name: "上海线路图" })).toBeVisible();
  await expect(page.getByRole("tablist")).toHaveCount(0);
  await expect(map(page)).toHaveCount(0);
  expect(host.counts.style).toBe(asked);
});

test("a signed-in rider's map requests carry no cookie or token, and no other host is contacted", async ({ page, context }) => {
  await context.addCookies([{ name: TILE_COOKIE.name, value: TILE_COOKIE.value, domain: TILE_HOST, path: "/", secure: true, sameSite: "None" }]);
  const { host, requests } = await openCity(page, { signedIn: true });
  await tab(page, "地图").click();
  await ready(page);
  expect(host.counts.style).toBeGreaterThan(0);
  expect(host.counts.tilejson).toBeGreaterThan(0);
  expect(host.counts.tiles).toBeGreaterThan(0);
  // The control: the same cookie is visible to a request that asks for credentials, so the check means something.
  await page.evaluate((url) => fetch(url, { credentials: "include", mode: "cors" }).then(() => undefined), `https://${TILE_HOST}/control`);
  expect(host.sawControlCookie).toBe(true);
  expect(host.identified).toEqual([]);
  const hosts = new Set(requests.map((u) => new URL(u).host).filter(Boolean));
  expect([...hosts].sort()).toEqual([new URL(origin()).host, "img.example.test", TILE_HOST].sort());
});

test("touch screens hold back one-finger gestures so the page can scroll; a mouse does not", async ({ page }, info) => {
  await openCity(page);
  await tab(page, "地图").click();
  await ready(page);
  await expect(page.getByTestId("city-map-canvas")).toHaveAttribute("data-cooperative-gestures", String(info.project.name === "mobile-map"));
});

test("without WebGL 2 the map explains itself and nothing is requested", async ({ page }) => {
  await page.addInitScript(() => {
    const original = HTMLCanvasElement.prototype.getContext;
    HTMLCanvasElement.prototype.getContext = function (this: HTMLCanvasElement, id: string, ...rest: unknown[]) {
      return id === "webgl2" ? null : (original as (...args: unknown[]) => unknown).call(this, id, ...rest);
    } as typeof original;
  });
  const { requests } = await openCity(page);
  await tab(page, "地图").click();
  await expect(map(page)).toHaveAttribute("data-map-state", "unsupported");
  await expect(page.getByTestId("map-notice")).toContainText("无法使用 WebGL 2");
  await expect(page.getByTestId("map-retry")).toHaveCount(0);
  await expect(page.getByLabel("地图署名")).toBeVisible();
  await expect(page.getByTestId("line-sh-1")).toBeVisible();
  await page.waitForTimeout(300);
  expect(mapRequests(requests)).toEqual([]);
  expect(await noOverflow(page)).toBe(true);
});

for (const [what, broken, how, title] of [
  ["a failing style", "style", "fail", "地图样式没有加载成功"],
  ["a failing TileJSON", "tilejson", "fail", "地图瓦片没有加载成功"],
  ["failing tiles", "tiles", "fail", "地图瓦片没有加载成功"],
  // MapLibre itself takes a 404 for an empty tile and reports nothing.
  ["a tileset whose every tile is 404", "tiles", "missing", "地图瓦片没有加载成功"],
] as const) {
  test(`${what} says so, uses no other map, and the retry draws it`, async ({ page }) => {
    const { host } = await openCity(page, { host: (h) => (h.mode[broken] = how) });
    await tab(page, "地图").click();
    await expect(map(page)).toHaveAttribute("data-map-state", "error", { timeout: 30000 });
    await expect(page.getByTestId("map-notice")).toContainText(title);
    await expect(page.getByTestId("map-notice")).toContainText("没有切换到任何其他地图");
    await expect(page.getByLabel("地图署名")).toBeVisible();
    await expect(page.getByTestId("line-sh-1")).toBeVisible();
    host.mode[broken] = "ok";
    await page.getByTestId("map-retry").click();
    await ready(page);
    await expect(page.getByTestId("map-notice")).toHaveCount(0);
  });
}

test("the map script failing to load offers a retry, and the retry loads it, styled", async ({ page }) => {
  const { requests } = await openCity(page);
  let down = true;
  await page.route(/\/assets\/CityMap-[^/]+\.js/, (r) => (down ? r.abort() : r.fallback()));
  await tab(page, "地图").click();
  await expect(page.getByTestId("map-notice")).toContainText("地图组件没有加载成功");
  await expect(page.getByTestId("line-sh-1")).toBeVisible();
  down = false;
  await page.getByTestId("map-retry").click();
  await ready(page);
  // MapLibre's stylesheet is part of the script: there is no second file that could be missing after a retry.
  await expect(page.locator("canvas.maplibregl-canvas")).toHaveCSS("position", "absolute");
  expect(requests.filter((u) => /\/assets\/CityMap-[^/]+\.css/.test(u))).toEqual([]);
});

test("losing the WebGL context ends in a notice with a retry that draws the map again", async ({ page }) => {
  await openCity(page);
  await tab(page, "地图").click();
  await ready(page);
  await page.locator("canvas.maplibregl-canvas").evaluate((c) => c.dispatchEvent(new Event("webglcontextlost", { cancelable: true })));
  await expect(page.getByTestId("map-notice")).toContainText("WebGL 上下文丢失");
  await page.getByTestId("map-retry").click();
  await ready(page);
});

test("a style that never answers is called slow after 15 seconds, with a retry", async ({ page }) => {
  await page.clock.install();
  const { host } = await openCity(page, { host: (h) => (h.mode.style = "hang") });
  await tab(page, "地图").click();
  await expect.poll(() => host.counts.style).toBeGreaterThan(0);
  await expect(map(page)).toHaveAttribute("data-map-state", "loading");
  await page.clock.fastForward(16_000);
  await expect(map(page)).toHaveAttribute("data-map-state", "slow");
  await expect(page.getByTestId("map-retry")).toBeVisible();
});
