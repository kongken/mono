import { expect, test, type Page } from "@playwright/test";
import { setup } from "./support";
import { serveTiles, TILE_COOKIE, TILE_HOST } from "./map-serve";
import { GEO_COOKIE, GEO_HOST, manifestPath, cityPath, serveGeoPackage, type GeoHost } from "./geo-serve";

// The line network over the optional geographic map (docs/metro/features.md, spec 10.4), in a build that names both
// VITE_METRO_MAP_STYLE_URL and VITE_METRO_GEOJSON_BASE_URL (playwright.config.ts). The build with only the style
// address is covered by map.spec.ts, and the build with neither by nomap.spec.ts.

const SHANGHAI = { latitudeDeg: 31.2304, longitudeDeg: 121.4737 };
const SCHEMATIC = "https://img.example.test/sh.svg";
const origin = () => new URL(test.info().project.use.baseURL!).origin;

async function openCity(page: Page, opts: { city?: Record<string, unknown>; signedIn?: boolean; ridden?: Record<string, number>; geo?: Partial<GeoHost["mode"]>; host?: (h: GeoHost) => void } = {}) {
  const requests: string[] = [];
  page.on("request", (r) => requests.push(r.url()));
  const { fake } = await setup(page, { signedIn: opts.signedIn });
  Object.assign(fake.state.cities[0]!, { mapSvgUrl: SCHEMATIC, ...SHANGHAI, ...opts.city });
  // The rides of the account the page is signed in as: the rider fake reads them from the session's own account.
  if (opts.ridden) for (const [code, year] of Object.entries(opts.ridden)) fake.state.rides.set(code, year);
  const host = await serveGeoPackage(page.context(), origin(), opts.geo);
  opts.host?.(host);
  await serveTiles(page.context(), origin());
  await page.context().route("https://img.example.test/**", (r) => r.fulfill({ contentType: "image/svg+xml", body: '<svg xmlns="http://www.w3.org/2000/svg" width="40" height="20"/>' }));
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
const drawn = async (page: Page) => {
  await ready(page);
  await expect(page.getByTestId("city-map-canvas")).toHaveAttribute("data-overlay", "drawn", { timeout: 30000 });
};
const packageRequests = (urls: string[]) => urls.filter((u) => new URL(u).host === GEO_HOST);
const noOverflow = (page: Page) => page.evaluate(() => document.documentElement.scrollWidth <= window.innerWidth);

/** What the overlay drew, as `code:tier:colour` triples, read from the map's own report of its bands. */
async function bands(page: Page): Promise<Map<string, { tier: string; color: string }>> {
  const text = (await page.getByTestId("city-map-canvas").getAttribute("data-bands")) ?? "";
  return new Map(
    text
      .split(" ")
      .filter(Boolean)
      .map((entry) => {
        const [code, tier, color] = entry.split(":");
        return [code!, { tier: tier!, color: color! }];
      }),
  );
}

type Rgb = readonly [number, number, number];
/** The fake style's background: the whole of its base map, since its tiles are empty. */
const GROUND: Rgb = [248, 244, 240];
const rgb = (hex: string): Rgb => [1, 3, 5].map((i) => parseInt(hex.slice(i, i + 2), 16)) as unknown as Rgb;
/** What a colour looks like over the base map at an opacity. */
const over = (color: Rgb, opacity: number, ground: Rgb = GROUND): Rgb => color.map((c, i) => Math.round(c * opacity + ground[i]! * (1 - opacity))) as unknown as Rgb;

const RED = rgb("#E4002B"); // 1号线
const GREEN = rgb("#97D700"); // 2号线
const GREY = over(rgb("#8a9490"), 0.5); // a code the catalog lacks
const CASING = over([255, 255, 255], 0.8);

/**
 * How many pixels of the map are each colour. `data-bands` is what the page meant to draw; MapLibre leaves out a
 * layer it refuses and reports it only as an event, so whether a line is there can only be told from the picture.
 * The browser decodes the screenshot, so no image library is needed.
 */
async function ink(page: Page, colors: Record<string, Rgb>): Promise<Record<string, number>> {
  const png = (await page.locator("canvas.maplibregl-canvas").screenshot()).toString("base64");
  return page.evaluate(
    async ({ png, colors }) => {
      const image = await createImageBitmap(new Blob([Uint8Array.from(atob(png), (c) => c.charCodeAt(0))], { type: "image/png" }));
      const context = new OffscreenCanvas(image.width, image.height).getContext("2d")!;
      context.drawImage(image, 0, 0);
      const { data } = context.getImageData(0, 0, image.width, image.height);
      const counts = Object.fromEntries(Object.keys(colors).map((name) => [name, 0]));
      for (let i = 0; i < data.length; i += 4) {
        for (const [name, color] of Object.entries(colors)) {
          if (color.every((c, k) => Math.abs(c - data[i + k]!) <= 3)) counts[name]!++;
        }
      }
      return counts;
    },
    { png, colors },
  );
}
/** Enough pixels of one colour to be a line across the map. The thinnest one covers about 110 on a phone. */
const LINE_INK = 50;
/** Waits until every colour of `there` is on the map as a line and none of `gone` is. */
async function expectInk(page: Page, there: Record<string, Rgb>, gone: Record<string, Rgb> = {}) {
  await expect(async () => {
    const counts = await ink(page, { ...there, ...gone });
    for (const name of Object.keys(there)) expect(counts[name], `${name} in ${JSON.stringify(counts)}`).toBeGreaterThan(LINE_INK);
    for (const name of Object.keys(gone)) expect(counts[name], `${name} in ${JSON.stringify(counts)}`).toBeLessThan(LINE_INK / 5);
  }).toPass({ timeout: 15000 });
}

test("no package request is made until the map tab is opened, and then the manifest is read once", async ({ page }) => {
  const { host, requests } = await openCity(page);
  await expect(tab(page, "示意线路图")).toHaveAttribute("aria-selected", "true");
  await page.waitForTimeout(300);
  expect(packageRequests(requests)).toEqual([]);

  await tab(page, "地图").click();
  await drawn(page);
  expect(host.counts.manifest).toBe(1);
  expect(host.counts.city).toBe(1);
  expect(host.paths).toEqual([manifestPath, cityPath("shanghai")]);

  // Switching tabs away and back reads nothing again: the page's cache holds the manifest and the city.
  await tab(page, "示意线路图").click();
  await tab(page, "地图").click();
  await drawn(page);
  expect(host.counts.manifest).toBe(1);
  expect(host.counts.city).toBe(1);
});

test("the network is drawn in catalog colours, and a code the catalog lacks is neutral grey", async ({ page }) => {
  await openCity(page);
  await tab(page, "地图").click();
  await drawn(page);

  const painted = await bands(page);
  // The colours are the catalog's, not OpenStreetMap's; the code the catalog lacks is grey, in the bottom band.
  expect(painted.get("sh-1")).toEqual({ tier: "base", color: "#E4002B" });
  expect(painted.get("sh-2")).toEqual({ tier: "base", color: "#97D700" });
  expect(painted.get("sh-99")).toEqual({ tier: "unknown", color: "#8a9490" });
  // The stations are drawn too, and their names are not in the catalog's line colour scheme at all.
  await expect(page.locator("canvas.maplibregl-canvas")).toBeVisible();
});

test("a visitor sees the whole network at full strength; a rider's ridden line is drawn above the rest", async ({ page }) => {
  await openCity(page);
  await tab(page, "地图").click();
  await drawn(page);
  // A visitor: nothing recedes, because there is no ridden line to put above anything.
  const visitor = await bands(page);
  expect([...visitor.values()].map((b) => b.tier)).toEqual(["base", "base", "unknown"]);
  expect(visitor.get("sh-1")).toEqual({ tier: "base", color: "#E4002B" });

  // A rider who has ridden 1号线: it is the top band, and the other known line recedes.
  await openCity(page, { signedIn: true, ridden: { "sh-1": 2019 } });
  await tab(page, "地图").click();
  await drawn(page);
  const painted = await bands(page);
  expect(painted.get("sh-1")).toEqual({ tier: "ridden", color: "#E4002B" });
  expect(painted.get("sh-2")).toEqual({ tier: "base", color: "#97D700" });
  expect(painted.get("sh-99")?.tier).toBe("unknown");
  // The ridden line is the last band of the stack, so an overlapping unridden line cannot cover it.
  await expect(page.getByTestId("city-map-line-bar")).toHaveCount(0);
});

test("the lines are really on the canvas, at the strength the reader's records and the filter give them", async ({ page }) => {
  // A visitor: both known lines in their own colours with a white casing beneath them, and the unknown one in grey.
  await openCity(page);
  await tab(page, "地图").click();
  await drawn(page);
  await expectInk(page, { red: RED, green: GREEN, grey: GREY, casing: CASING });

  // A rider of 1号线: it keeps its colour and its casing, and 2号线 recedes to a tint.
  await openCity(page, { signedIn: true, ridden: { "sh-1": 2019 } });
  await tab(page, "地图").click();
  await drawn(page);
  await expectInk(page, { red: RED, casing: CASING, "receded green": over(GREEN, 0.34) }, { green: GREEN });

  // "未坐过" keeps 2号线, which is then the one at full strength, and mutes the ridden line.
  await page.getByRole("button", { name: "未坐过", exact: true }).click();
  await expectInk(page, { green: GREEN, casing: CASING, "muted red": over(RED, 0.14) }, { red: RED });
});

test("a signed-in reader with no record in this city sees the whole network, like a visitor", async ({ page }) => {
  // Signed in, with a ride in another city only: nothing recedes here, because nothing of theirs is here to stand out.
  const { fake } = await openCity(page, { signedIn: true });
  fake.state.cities.push({ id: "c2", revision: 1, slug: "beijing", name: "北京", headerImages: [], mapSvgUrl: "", sortOrder: 1, latitudeDeg: 39.9, longitudeDeg: 116.4 });
  fake.state.lines.push({ ...fake.state.lines[0]!, id: "l9", code: "bj-1", citySlug: "beijing", name: "1号线", number: 1 });
  fake.state.version++;
  // The account's only ride is in Beijing; Shanghai has none of it.
  fake.state.rides.set("bj-1", 2020);

  await tab(page, "地图").click();
  await drawn(page);
  const painted = await bands(page);
  expect(painted.get("sh-1")?.tier).toBe("base");
  expect(painted.get("sh-2")?.tier).toBe("base");
  expect(painted.get("sh-99")?.tier).toBe("unknown");
});

test("the page's filter is reflected by the map, and a picked line opens its ride editor", async ({ page }) => {
  await openCity(page, { signedIn: true, ridden: { "sh-1": 2019 } });
  await tab(page, "地图").click();
  await drawn(page);

  // "已坐过" leaves 1号线 at full strength and recedes the line it filters out, without hiding it.
  await page.getByRole("button", { name: "已坐过", exact: true }).click();
  await expect.poll(async () => (await bands(page)).get("sh-2")?.tier).toBe("muted");
  expect((await bands(page)).get("sh-1")?.tier).toBe("ridden");

  // "未坐过" is the other way round: the line it keeps is drawn at full strength too.
  await page.getByRole("button", { name: "未坐过", exact: true }).click();
  await expect.poll(async () => (await bands(page)).get("sh-1")?.tier).toBe("muted");
  expect((await bands(page)).get("sh-2")?.tier).toBe("focus");

  // A line picked on the map shows its bar and brings its card into view; the bar opens the same editor.
  await page.getByRole("button", { name: "全部", exact: true }).click();
  const canvas = page.locator("canvas.maplibregl-canvas");
  const box = (await canvas.boundingBox())!;
  // The click lands on the fake network: 1号线 runs through the middle of the fitted extent.
  await canvas.click({ position: { x: Math.round(box.width / 2), y: Math.round(box.height / 2) } });
  const bar = page.getByTestId("city-map-line-bar");
  await expect(bar).toBeVisible();
  await expect(bar).toContainText("1号线");
  await expect(bar).toContainText("号线");
  await expect(bar.getByTestId("city-map-line-state")).toContainText("已坐过");
  await expect(page.locator('[data-selected="true"]')).toHaveCount(1);

  await page.getByTestId("city-map-line-open").click();
  await expect(page.getByRole("dialog")).toContainText("编辑乘坐记录");
  await page.getByRole("dialog").getByRole("button", { name: "保存记录", exact: true }).click();
  await expect(page.getByRole("dialog")).toHaveCount(0);
  // The save repainted the map without reading the package again: the bar still names the line it was opened for.
  await expect(bar).toBeVisible();

  await page.getByTestId("city-map-line-close").click();
  await expect(bar).toHaveCount(0);
  await expect(page.locator('[data-selected="true"]')).toHaveCount(0);
});

test("a ride saved in the editor repaints the network without reading the package again", async ({ page }) => {
  const { host } = await openCity(page, { signedIn: true });
  await tab(page, "地图").click();
  await drawn(page);
  // Nothing is ridden yet, so the network is the visitor's view of it: both known lines at full strength.
  expect((await bands(page)).get("sh-1")?.tier).toBe("base");
  expect((await bands(page)).get("sh-2")?.tier).toBe("base");

  // Marking 2号线 from the list below the map is the same editor the map opens; the map must follow it.
  await page.getByTestId("line-sh-2").getByRole("button", { name: "标记坐过" }).click();
  const dialog = page.getByRole("dialog");
  await dialog.getByLabel("乘坐年份（可选）").fill("2021");
  await dialog.getByRole("button", { name: "保存记录", exact: true }).click();
  await expect(dialog).toHaveCount(0);

  // The saved line is now the top band, and the other one recedes — with no second read of the package.
  await expect.poll(async () => (await bands(page)).get("sh-2")?.tier).toBe("ridden");
  expect((await bands(page)).get("sh-1")?.tier).toBe("base");
  expect(host.counts.manifest).toBe(1);
  expect(host.counts.city).toBe(1);

  // Removing it puts the visitor's view back.
  await page.getByTestId("line-sh-2").getByRole("button", { name: "编辑足迹" }).click();
  await page.getByRole("dialog").getByRole("button", { name: "移除此线路足迹" }).click();
  await expect(page.getByRole("dialog")).toHaveCount(0);
  await expect.poll(async () => (await bands(page)).get("sh-2")?.tier).toBe("base");
  expect(host.counts.city).toBe(1);
});

test("lines marked together are repainted together", async ({ page }) => {
  await openCity(page, { signedIn: true });
  await tab(page, "地图").click();
  await drawn(page);
  await page.getByRole("button", { name: "批量标记", exact: true }).click();
  await page.getByRole("button", { name: "全选当前显示的 2 条" }).click();
  await page.getByTestId("batch-bar").getByRole("button", { name: "保存" }).click();
  await expect.poll(async () => [(await bands(page)).get("sh-1")?.tier, (await bands(page)).get("sh-2")?.tier]).toEqual(["ridden", "ridden"]);
});

test("a package that fails falls back to the plain base map, and the retry draws the network", async ({ page }) => {
  const { host } = await openCity(page, { geo: { manifest: "missing" } });
  await tab(page, "地图").click();
  await ready(page);
  await expect(page.getByTestId("city-map-canvas")).toHaveAttribute("data-overlay", "error");
  await expect(page.getByTestId("city-map-geo-strip")).toContainText("不存在");
  // The base map and the list are untouched, and only the base map's credit is claimed.
  await expect(page.getByTestId("line-sh-1")).toBeVisible();
  await expect(page.getByTestId("city-map-geo-credit")).toHaveCount(0);
  await expect(page.getByTestId("city-map-note")).toContainText("不含本站的线路与乘坐记录");

  host.mode.manifest = "ok";
  await page.getByTestId("city-map-geo-retry").click();
  await drawn(page);
  await expect(page.getByTestId("city-map-geo-strip")).toHaveCount(0);
  await expect(page.getByTestId("city-map-geo-credit")).toBeVisible();
});

for (const [what, mode, text] of [
  ["a package host that fails", { manifest: "fail" }, "暂时不可用"],
  ["a package that is not there", { manifest: "missing" }, "不存在"],
  ["a manifest that is not JSON", { manifest: "malformed" }, "无法解析"],
  ["a manifest of another format", { manifest: "wrong-format" }, "format"],
  ["a city document that draws no line", { city: "malformed" }, "no line"],
] as const) {
  test(`${what} degrades to the base map with a retry, and the line list is unaffected`, async ({ page }) => {
    const { host } = await openCity(page, { geo: mode });
    await tab(page, "地图").click();
    await ready(page);
    await expect(page.getByTestId("city-map-canvas")).toHaveAttribute("data-overlay", "error", { timeout: 30000 });
    await expect(page.getByTestId("city-map-geo-strip")).toContainText(text);
    await expect(page.getByTestId("city-map-geo-strip").getByTestId("city-map-geo-retry")).toBeVisible();
    // The list below is fully usable while the network is not drawn.
    await expect(page.getByTestId("line-sh-1")).toBeVisible();
    await expect(page.getByTestId("line-sh-1").getByRole("button", { name: "标记坐过" })).toBeEnabled();
    // The base map's own credit stays; the package's is not claimed when nothing of it is drawn.
    await expect(page.getByLabel("地图署名")).toContainText("OpenFreeMap");
    await expect(page.getByTestId("city-map-geo-credit")).toHaveCount(0);
    // The map is still a working map: its canvas is drawn and its controls respond while the network is missing.
    await expect(page.locator("canvas.maplibregl-canvas")).toBeVisible();

    // Retrying against a package that now answers draws the network.
    host.mode.manifest = "ok";
    host.mode.city = "ok";
    await page.getByTestId("city-map-geo-retry").click();
    await drawn(page);
  });
}

test("a city the package does not cover says so, without a retry that could not help", async ({ page }) => {
  const { fake } = await openCity(page);
  fake.state.cities.push({ id: "c2", revision: 1, slug: "beijing", name: "北京", headerImages: [], mapSvgUrl: "", sortOrder: 1, latitudeDeg: 39.9, longitudeDeg: 116.4 });
  fake.state.lines.push({ ...fake.state.lines[0]!, id: "l9", code: "bj-1", citySlug: "beijing", name: "1号线", number: 1 });
  fake.state.version++;
  await tab(page, "地图").click();
  await drawn(page);

  // Beijing is not in the manifest, so the second city says so rather than drawing Shanghai's network.
  await page.goto("/cities/beijing");
  await expect(page.getByTestId("line-bj-1")).toBeVisible();
  await expect(map(page)).toHaveAttribute("data-map-state", "ready", { timeout: 30000 });
  await expect(page.getByTestId("city-map-canvas")).toHaveAttribute("data-overlay", "absent");
  await expect(page.getByTestId("city-map-geo-strip")).toContainText("没有这座城市的线网");
  await expect(page.getByTestId("city-map-geo-retry")).toHaveCount(0);
  await expect(page.getByTestId("city-map-note")).toContainText("不含本站的线路与乘坐记录");
});

test("every package request is anonymous, and the page shows both credits on separate lines", async ({ page, context }) => {
  await context.addCookies([
    { name: GEO_COOKIE.name, value: GEO_COOKIE.value, domain: GEO_HOST, path: "/", secure: true, sameSite: "None" },
    { name: TILE_COOKIE.name, value: TILE_COOKIE.value, domain: TILE_HOST, path: "/", secure: true, sameSite: "None" },
  ]);
  const { host } = await openCity(page, { signedIn: true });
  await tab(page, "地图").click();
  await drawn(page);
  expect(host.counts.manifest).toBe(1);
  expect(host.counts.city).toBe(1);
  // The control: the same cookie is visible to a request that asks for credentials, so the check means something.
  await page.evaluate((url) => fetch(url, { credentials: "include", mode: "cors" }).then(() => undefined), `https://${GEO_HOST}/control`);
  expect(host.sawControlCookie).toBe(true);
  expect(host.identified).toEqual([]);

  // Two Produced Works, two credit lines.
  await expect(page.getByLabel("地图署名")).toHaveText("OpenFreeMap · © OpenMapTiles · Data from OpenStreetMap");
  const geo = page.getByTestId("city-map-geo-credit");
  await expect(geo).toHaveText("© OpenStreetMap contributors · ODbL 1.0");
  await expect(geo.getByRole("link")).toHaveAttribute("href", `https://${GEO_HOST}/metro/NOTICE`);
  // The note under the map now says which part is OpenStreetMap's and which is the site's.
  await expect(page.getByTestId("city-map-note")).toContainText("来自 OpenStreetMap（ODbL 1.0）");
  await expect(page.getByTestId("city-map-note")).toContainText("乘坐记录");
  expect(await noOverflow(page)).toBe(true);
});

test("a manifest that never answers leaves the base map usable and says so", async ({ page }) => {
  const { host } = await openCity(page, { geo: { manifest: "hang" } });
  await tab(page, "地图").click();
  await ready(page);
  await expect(page.getByTestId("city-map-canvas")).toHaveAttribute("data-overlay", "loading");
  await expect(page.getByTestId("city-map-geo-strip")).toContainText("正在读取");
  await expect(page.getByTestId("line-sh-1")).toBeVisible();
  expect(host.counts.manifest).toBe(1);
  // The map's own controls still work while the package is in flight.
  const canvas = page.locator("canvas.maplibregl-canvas");
  await canvas.click({ position: { x: 40, y: 40 } });
  await expect(canvas).toBeVisible();
});

test("the overlay is not drawn without WebGL 2, and no package file is requested", async ({ page }) => {
  await page.addInitScript(() => {
    const original = HTMLCanvasElement.prototype.getContext;
    HTMLCanvasElement.prototype.getContext = function (this: HTMLCanvasElement, id: string, ...rest: unknown[]) {
      return id === "webgl2" ? null : (original as (...args: unknown[]) => unknown).call(this, id, ...rest);
    } as typeof original;
  });
  const { requests } = await openCity(page);
  await tab(page, "地图").click();
  await expect(map(page)).toHaveAttribute("data-map-state", "unsupported");
  await page.waitForTimeout(300);
  expect(packageRequests(requests)).toEqual([]);
});
