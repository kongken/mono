import { expect, test, type Page } from "@playwright/test";
import { expectNoHorizontalScroll, open } from "./support";
import { serveTiles, TILE_COOKIE, TILE_HOST, tileOf, type TileHost } from "./map-serve";

// The optional airport map, in a build with VITE_FLIGHT_MAP_STYLE_URL set to the reserved example host
// tiles.example.test (playwright.config.ts). The specs answer that host themselves; no real map server is reached.
// The same specs run at 1280 and at 390 wide (the second with touch input). The build without the variable is
// covered by nomap.spec.ts.

const HKG = { lat: 22.308, lng: 113.9185 };

/** Opens an airport page with the tile host mocked. The context is shared with the page, so the routes apply to it. */
async function openAirport(page: Page, code = "HKG", mutate?: (host: TileHost) => void) {
  const origin = new URL(test.info().project.use.baseURL!).origin;
  const host = await serveTiles(page.context(), origin);
  mutate?.(host);
  const session = await open(page, `/?airport=${code}`);
  return { host, ...session };
}

const state = (page: Page) => page.getByTestId("airport-map");
const ready = async (page: Page) => {
  await expect(state(page)).toHaveAttribute("data-map-state", "ready", { timeout: 30000 });
  await expect(page.locator("canvas.maplibregl-canvas")).toBeVisible();
};

test("the map shows the airport, with the full credit and an honest caption", async ({ page }) => {
  const { host } = await openAirport(page);
  await expect(page.getByTestId("airport-detail")).toBeVisible();
  await ready(page);

  // Named for assistive technology, with keyboard instructions attached.
  const group = page.getByRole("group", { name: "Synthetic Hong Kong International Airport（HKG）机场参考点地图" });
  await expect(group).toBeVisible();
  await expect(group).toHaveAttribute("aria-describedby", "airport-map-help");
  await expect(page.locator("#airport-map-help")).toContainText("方向键平移");

  // The reference point is described as such, and the page does not pretend to know a terminal.
  const note = page.getByTestId("map-reference-note");
  await expect(note).toContainText("机场参考点");
  await expect(note).toContainText("22.3080° 北纬，113.9185° 东经");
  await expect(note).toContainText("不代表航站楼、跑道或登机口的具体位置");

  // MapLibre's own credit control is off; the page shows the whole credit, as links.
  await expect(page.locator(".maplibregl-ctrl-attrib")).toHaveCount(0);
  const credit = page.getByLabel("地图署名");
  await expect(credit).toHaveText("OpenFreeMap · © OpenMapTiles · Data from OpenStreetMap");
  await expect(credit.getByRole("link", { name: "OpenFreeMap" })).toHaveAttribute("href", "https://openfreemap.org");
  await expect(credit.getByRole("link", { name: "© OpenMapTiles" })).toHaveAttribute("href", "https://www.openmaptiles.org/");
  await expect(credit.getByRole("link", { name: "Data from OpenStreetMap" })).toHaveAttribute("href", "https://www.openstreetmap.org/copyright");

  // The canvas fills the whole frame (a collapsed map would still be "visible" and still ask for tiles).
  const frame = (await page.getByTestId("airport-map-frame").boundingBox())!;
  const canvas = (await page.locator("canvas.maplibregl-canvas").boundingBox())!;
  expect(canvas.width).toBeGreaterThanOrEqual(frame.width - 2);
  expect(canvas.height).toBeGreaterThanOrEqual(318);

  // The first view is centred on the airport: the tile that holds it was asked for.
  expect(host.tiles).toContain(tileOf(HKG.lat, HKG.lng, 11));
  // Text details stay complete beside the map.
  await expect(page.getByTestId("fact-position")).toContainText("22.3080° 北纬");
  await expect(page.getByTestId("source")).toBeVisible();
});

test("the map cannot be zoomed in past level 13, and the keyboard works", async ({ page }) => {
  const { host } = await openAirport(page);
  await ready(page);
  await page.locator("canvas.maplibregl-canvas").focus();
  // One level per press; a press during the previous animation is dropped, so each one waits for its zoom to start.
  for (let i = 0; i < 6; i++) {
    await page.keyboard.press("Equal");
    await page.waitForTimeout(400);
  }
  await expect.poll(() => host.tiles.some((tile) => tile.startsWith("13/")), { timeout: 15000 }).toBe(true);
  // Let anything still in flight arrive, then: nothing deeper than 13 was ever requested.
  await page.waitForTimeout(500);
  expect(Math.max(...host.tiles.map((tile) => Number(tile.split("/")[0])))).toBe(13);
  expect(host.tiles).toContain(tileOf(HKG.lat, HKG.lng, 13));
});

test("touch screens hold back one-finger gestures so the page can scroll; a mouse does not", async ({ page }, testInfo) => {
  await openAirport(page);
  await ready(page);
  const touch = testInfo.project.name === "mobile-map";
  await expect(page.getByTestId("airport-map-canvas")).toHaveAttribute("data-cooperative-gestures", String(touch));
});

test("every request to the tile host is anonymous and nothing else is contacted", async ({ page, context }) => {
  const origin = new URL(test.info().project.use.baseURL!).origin;
  await context.addCookies([{ name: TILE_COOKIE.name, value: TILE_COOKIE.value, domain: TILE_HOST, path: "/", secure: true, sameSite: "None" }]);
  const host = await serveTiles(context, origin);
  const session = await open(page, "/?airport=HKG");
  await ready(page);
  expect(host.counts.style).toBeGreaterThan(0);
  expect(host.counts.tilejson).toBeGreaterThan(0);
  expect(host.counts.tiles).toBeGreaterThan(0);

  // The control: the same cookie *is* visible to a request that asks for credentials, so the check above means something.
  await page.evaluate((url) => fetch(url, { credentials: "include", mode: "cors" }).then(() => undefined), `https://${TILE_HOST}/control`);
  expect(host.counts.control).toBe(1);
  expect(host.sawControlCookie).toBe(true);

  expect(host.identified).toEqual([]);
  expect(host.strays).toEqual([]);
  // Only the page's own static files and the tile host: no font service, tracker or other map.
  const hosts = new Set(session.requests.map((url) => new URL(url).host).filter((h) => h !== ""));
  expect([...hosts].sort()).toEqual([new URL(origin).host, TILE_HOST].sort());
});

test("without WebGL 2 the block explains itself and neither the style nor a tile is requested", async ({ page, context }) => {
  await page.addInitScript(() => {
    const original = HTMLCanvasElement.prototype.getContext;
    HTMLCanvasElement.prototype.getContext = function (this: HTMLCanvasElement, id: string, ...rest: unknown[]) {
      return id === "webgl2" ? null : (original as (...args: unknown[]) => unknown).call(this, id, ...rest);
    } as typeof original;
  });
  const origin = new URL(test.info().project.use.baseURL!).origin;
  const host = await serveTiles(context, origin);
  const session = await open(page, "/?airport=HKG");
  await expect(state(page)).toHaveAttribute("data-map-state", "unsupported");
  await expect(page.getByTestId("map-notice")).toContainText("无法使用 WebGL 2");
  await expect(page.getByTestId("map-retry")).toHaveCount(0);
  // The credit stays, and the text details are complete.
  await expect(page.getByLabel("地图署名")).toHaveText("OpenFreeMap · © OpenMapTiles · Data from OpenStreetMap");
  await expect(page.getByTestId("fact-position")).toContainText("22.3080° 北纬");
  await expect(page.getByTestId("source")).toBeVisible();
  // The same-city / regional list does not depend on the map: it is complete without WebGL.
  await expect(page.getByTestId("peer-card")).toHaveCount(2);
  await expect(page.getByTestId("peer-card").first()).toContainText("直线距离");
  await expectNoHorizontalScroll(page);
  await page.waitForTimeout(500);
  expect(host.counts).toEqual({ style: 0, tilejson: 0, tiles: 0, control: 0 });
  expect(session.requests.filter((url) => new URL(url).host === TILE_HOST)).toEqual([]);
  // Not even the map's own script was fetched.
  expect(session.requests.filter((url) => /AirportMap/.test(url))).toEqual([]);
  expect(host.strays).toEqual([]);
});

test("losing the WebGL context ends in a notice with a retry that draws the map again", async ({ page }) => {
  const { host } = await openAirport(page);
  await ready(page);
  await page.locator("canvas.maplibregl-canvas").evaluate((canvas) => canvas.dispatchEvent(new Event("webglcontextlost", { cancelable: true })));
  await expect(state(page)).toHaveAttribute("data-map-state", "error");
  await expect(page.getByTestId("map-notice")).toContainText("WebGL 上下文丢失");
  await expect(page.getByLabel("地图署名")).toBeVisible();
  await expectNoHorizontalScroll(page);
  await page.getByTestId("map-retry").click();
  await ready(page);
  await expect(page.getByTestId("map-notice")).toHaveCount(0);
  expect(host.strays).toEqual([]);
});

test("a style that fails shows an error with a retry, and the retry works; no other map is used", async ({ page }) => {
  const { host } = await openAirport(page, "HKG", (h) => (h.mode.style = "fail"));
  await expect(state(page)).toHaveAttribute("data-map-state", "error", { timeout: 30000 });
  await expect(page.getByTestId("map-notice")).toContainText("地图样式没有加载成功");
  await expect(page.getByTestId("map-notice")).toContainText("没有切换到任何其他地图");
  await expect(page.getByLabel("地图署名")).toHaveText("OpenFreeMap · © OpenMapTiles · Data from OpenStreetMap");
  // The details are still there, and so is the same-city / regional list with its distances.
  await expect(page.getByTestId("fact-position")).toContainText("22.3080° 北纬");
  await expect(page.getByTestId("peer-card")).toHaveCount(2);
  await expect(page.getByTestId("peer-card").first()).toContainText("直线距离");
  await expectNoHorizontalScroll(page);
  const asked = host.counts.style;
  host.mode.style = "ok";
  await page.getByTestId("map-retry").click();
  await ready(page);
  expect(host.counts.style).toBeGreaterThan(asked);
  expect(host.strays).toEqual([]);
});

test("a style request that never reaches the host is an error too", async ({ page }) => {
  await openAirport(page, "HKG", (h) => (h.mode.style = "abort"));
  await expect(state(page)).toHaveAttribute("data-map-state", "error", { timeout: 30000 });
  await expect(page.getByTestId("map-notice")).toContainText("地图样式没有加载成功");
  await expect(page.getByTestId("map-retry")).toBeVisible();
});

test("a style that never answers is called slow after 15 seconds, with a retry, and still no other map", async ({ page, context }) => {
  const origin = new URL(test.info().project.use.baseURL!).origin;
  const host = await serveTiles(context, origin);
  host.mode.style = "hang";
  await page.clock.install();
  await page.goto("/?airport=HKG");
  await expect(page.getByTestId("airport-map-canvas")).toBeAttached();
  await expect.poll(() => host.counts.style).toBeGreaterThan(0);
  await expect(state(page)).toHaveAttribute("data-map-state", "loading");
  await page.clock.fastForward(14_000);
  await expect(state(page)).toHaveAttribute("data-map-state", "loading");
  await page.clock.fastForward(2_000);
  await expect(state(page)).toHaveAttribute("data-map-state", "slow");
  await expect(page.getByTestId("map-notice")).toContainText("地图加载得比较慢");
  await expect(page.getByTestId("map-retry")).toBeVisible();
  await expect(page.getByLabel("地图署名")).toBeVisible();
  await expect(page.getByTestId("fact-position")).toContainText("22.3080° 北纬");
  await expectNoHorizontalScroll(page);
  expect(host.strays).toEqual([]);
});

test("a TileJSON that fails shows the tile error with a retry", async ({ page }) => {
  const { host } = await openAirport(page, "HKG", (h) => (h.mode.tilejson = "fail"));
  await expect(state(page)).toHaveAttribute("data-map-state", "error", { timeout: 30000 });
  await expect(page.getByTestId("map-notice")).toContainText("地图瓦片没有加载成功");
  expect(host.counts.tiles).toBe(0);
  host.mode.tilejson = "ok";
  await page.getByTestId("map-retry").click();
  await ready(page);
});

test("tiles that all fail show the tile error with a retry, and the retry works", async ({ page }) => {
  const { host } = await openAirport(page, "HKG", (h) => (h.mode.tiles = "fail"));
  await expect(state(page)).toHaveAttribute("data-map-state", "error", { timeout: 30000 });
  await expect(page.getByTestId("map-notice")).toContainText("地图瓦片没有加载成功");
  await expect(page.getByTestId("map-notice")).toContainText("没有切换到任何其他地图");
  await expect(page.getByLabel("地图署名")).toBeVisible();
  await expectNoHorizontalScroll(page);
  host.mode.tiles = "ok";
  await page.getByTestId("map-retry").click();
  await ready(page);
  expect(host.strays).toEqual([]);
});

test("the page uses the design tokens: frame outline, marker colour, both colour schemes", async ({ page }) => {
  await page.emulateMedia({ colorScheme: "light" });
  await openAirport(page);
  await ready(page);
  const token = (name: string) => page.evaluate((n) => getComputedStyle(document.documentElement).getPropertyValue(n).trim(), name);
  const resolved = (name: string) =>
    page.evaluate((n) => {
      const probe = document.createElement("span");
      probe.style.color = `var(${n})`;
      document.body.append(probe);
      const value = getComputedStyle(probe).color;
      probe.remove();
      return value;
    }, name);

  const frame = page.getByTestId("airport-map-frame");
  expect(await frame.evaluate((el) => getComputedStyle(el).borderTopColor)).toBe(await resolved("--pm-outline"));
  expect(await frame.evaluate((el) => [getComputedStyle(el).borderTopWidth, getComputedStyle(el).borderTopLeftRadius, getComputedStyle(el).overflow])).toEqual(["1px", "18px", "hidden"]);
  expect(await frame.evaluate((el) => getComputedStyle(el).backgroundColor)).toBe(await resolved("--pm-tonal"));
  const marker = page.getByTestId("airport-map-canvas");
  await expect(marker).toHaveAttribute("data-marker-color", await token("--pm-slate"));

  // The marker follows the colour scheme through the same tokens.
  await page.emulateMedia({ colorScheme: "dark" });
  await expect(marker).toHaveAttribute("data-marker-color", await token("--pm-slate"));
  expect(await token("--pm-slate")).not.toBe("");
  const dark = await token("--pm-slate");
  await page.emulateMedia({ colorScheme: "light" });
  await expect(marker).not.toHaveAttribute("data-marker-color", dark);
});

test("no sideways scrolling with the map, loading or drawn, at this width", async ({ page }) => {
  await openAirport(page, "HKG", (h) => (h.mode.tiles = "ok"));
  await expect(state(page)).toBeVisible();
  await expectNoHorizontalScroll(page);
  await ready(page);
  await expectNoHorizontalScroll(page);
  const box = (await page.getByTestId("airport-map-frame").boundingBox())!;
  const viewport = page.viewportSize()!;
  expect(box.x).toBeGreaterThanOrEqual(0);
  expect(box.x + box.width).toBeLessThanOrEqual(viewport.width);
  // 320 inside the 1px outline.
  expect(box.height).toBeCloseTo(322, 0);
});

test("the search page and the airline pages never contact the tile host or load the map", async ({ page, context }) => {
  const origin = new URL(test.info().project.use.baseURL!).origin;
  const host = await serveTiles(context, origin);
  const session = await open(page, "/");
  await expect(page.getByTestId("directory-card").first()).toBeVisible();
  await page.goto("/?q=Synthetic");
  await expect(page.getByTestId("directory-card").first()).toBeVisible();
  await page.goto("/?view=airlines");
  await expect(page.getByTestId("airline-card")).toHaveCount(6);
  await page.goto("/?airline=ZL");
  await expect(page.getByTestId("airline-detail")).toBeVisible();
  await page.waitForTimeout(300);
  expect(host.counts).toEqual({ style: 0, tilejson: 0, tiles: 0, control: 0 });
  expect(session.requests.filter((url) => /AirportMap|maplibre/i.test(url) || new URL(url).host === TILE_HOST)).toEqual([]);
  await expect(page.getByTestId("airport-map")).toHaveCount(0);
});

test("the pilot entry on a directory record promises the map only in this build, and the page it opens draws it", async ({ page }) => {
  const { host } = await openAirport(page, "HKG");
  await ready(page);
  // The pilot page itself never shows the directory's own record, but the entry that leads here is worded for this
  // build (see directory.spec.ts: the same wording in a build without the map must not mention it).
  await page.goto("/?dir=26535");
  const entry = page.getByTestId("directory-pilot-entry");
  await expect(entry).toContainText("地图");
  await entry.getByTestId("pilot-detail-link").click();
  await expect(page).toHaveURL(/\?airport=HKG$/);
  await expect(page.getByTestId("airport-map")).toHaveAttribute("data-map-state", "ready", { timeout: 30000 });
  expect(host.counts.tiles).toBeGreaterThan(0);
  expect(host.strays).toEqual([]);
});
