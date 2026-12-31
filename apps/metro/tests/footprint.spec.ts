import { expect, test, type Page } from "@playwright/test";
import { setup } from "./support";
import { serveTiles, TILE_COOKIE, TILE_HOST } from "./map-serve";

// The map of a rider's cities on /me and on the public page (docs/metro/features.md), in the build with
// VITE_METRO_MAP_STYLE_URL set to the reserved example host. The build without it is covered by nomap.spec.ts.

const origin = () => new URL(test.info().project.use.baseURL!).origin;

/** Shanghai and Beijing ridden in, Guangzhou not; with `profile`, the same records on a public page. */
async function open(page: Page, opts: { path?: "/me" | "/u/rider"; shanghai?: Record<string, unknown>; delta?: boolean } = {}) {
  const path = opts.path ?? "/me";
  const requests: string[] = [];
  page.on("request", (r) => requests.push(r.url()));
  const { fake, account } = await setup(page, { signedIn: path === "/me" });
  Object.assign(fake.state.cities[0]!, { latitudeDeg: 31.2304, longitudeDeg: 121.4737, ...opts.shanghai });
  const city = (id: string, slug: string, name: string, latitudeDeg: number, longitudeDeg: number) => ({ id, revision: 1, slug, name, headerImages: [], mapSvgUrl: "", sortOrder: 1, latitudeDeg, longitudeDeg });
  fake.state.cities.push(city("c2", "beijing", "北京", 39.9042, 116.4074), city("c3", "guangzhou", "广州", 23.1291, 113.2644));
  fake.state.lines.push({ ...fake.state.lines[0]!, id: "l9", code: "bj-1", citySlug: "beijing", name: "北京1号线", lengthKm: 31 });
  // The fake reads the records of whoever the session belongs to; a visitor's page shows those of "nobody".
  fake.state.ridesBy.set(path === "/me" ? account.id : "-", new Map([["sh-1", 2019], ["sh-2", 0], ["bj-1", 2021]]));
  if (opts.delta) {
    // Foshan is 20 km from Guangzhou: under one marker's width in any view that also holds Beijing.
    fake.state.cities.push(city("c4", "foshan", "佛山", 23.0215, 113.1214));
    for (const [code, citySlug] of [["gz-1", "guangzhou"], ["gz-2", "guangzhou"], ["fs-1", "foshan"]] as const) {
      fake.state.lines.push({ ...fake.state.lines[0]!, id: code, code, citySlug, name: code });
      fake.state.ridesBy.get(account.id)!.set(code, 0);
    }
  }
  if (path === "/u/rider") Object.assign(fake.state.profile, { handle: "rider", displayName: "小山", isPublic: true });
  const host = await serveTiles(page.context(), origin());
  await page.goto(path);
  await expect(page.getByRole("region", { name: "上海" })).toBeVisible();
  return { host, fake, requests };
}

const map = (page: Page) => page.getByTestId("footprint-map");
const tab = (page: Page, name: string) => page.getByRole("tab", { name, exact: true });
const marker = (page: Page, slug: string) => page.getByTestId(`footprint-city-${slug}`);
const ready = (page: Page) => expect(map(page)).toHaveAttribute("data-map-state", "ready", { timeout: 30000 });
const noOverflow = (page: Page) => page.evaluate(() => document.documentElement.scrollWidth <= window.innerWidth);
const mapRequests = (urls: string[]) => urls.filter((u) => new URL(u).host === TILE_HOST || /FootprintMap|BaseMap|maplibre|ListCities/i.test(u));

for (const path of ["/me", "/u/rider"] as const) {
  test(`${path} opens as the list, and the map shows the cities ridden in once its tab is opened`, async ({ page }) => {
    const { requests } = await open(page, { path });
    await expect(tab(page, "列表")).toHaveAttribute("aria-selected", "true");
    await page.waitForTimeout(300);
    expect(mapRequests(requests)).toEqual([]);

    await tab(page, "足迹地图").click();
    // Still under the pointer: the selected tab's own colours win over the hover.
    await expect(tab(page, "足迹地图")).toHaveCSS("color", "rgb(255, 255, 255)");
    await ready(page);
    // The number on a marker is the lines ridden; its name says the same to a screen reader.
    await expect(marker(page, "shanghai")).toHaveText("2");
    await expect(page.getByRole("button", { name: "上海，坐过 2 条线路" })).toBeVisible();
    await expect(page.getByRole("button", { name: "北京，坐过 1 条线路" })).toBeVisible();
    await expect(page.getByTestId("footprint-other")).toHaveCount(1);
    await expect(page.getByTestId("footprint-unplaced")).toHaveCount(0);
    // The view opens on the cities ridden in, whole markers inside the frame and large enough to press.
    const frame = (await page.getByTestId("footprint-map-frame").boundingBox())!;
    for (const slug of ["shanghai", "beijing"]) {
      const box = (await marker(page, slug).boundingBox())!;
      expect(Math.min(box.width, box.height)).toBeGreaterThanOrEqual(24);
      expect(box.x).toBeGreaterThanOrEqual(frame.x);
      expect(box.y).toBeGreaterThanOrEqual(frame.y);
      expect(box.x + box.width).toBeLessThanOrEqual(frame.x + frame.width);
      expect(box.y + box.height).toBeLessThanOrEqual(frame.y + frame.height);
    }
    await expect(page.getByTestId("footprint-map-note")).toContainText("绿色圆点是坐过的城市");
    await expect(page.getByLabel("地图署名")).toHaveText("OpenFreeMap · © OpenMapTiles · Data from OpenStreetMap");
    expect(await noOverflow(page)).toBe(true);

    await tab(page, "列表").click();
    await expect(page.getByRole("region", { name: "上海" })).toBeVisible();
    await expect(page.locator("canvas")).toHaveCount(0);
  });
}

test("a city is pressed by pointer or keyboard, says what was ridden there, and leads to its page", async ({ page }) => {
  await open(page);
  await tab(page, "足迹地图").click();
  await ready(page);
  const bar = page.getByTestId("footprint-city-bar");
  await marker(page, "beijing").click();
  await expect(bar).toContainText("北京");
  await expect(bar).toContainText("坐过 1 条线路 · 31");
  await expect(marker(page, "beijing")).toHaveAttribute("aria-pressed", "true");
  // Beijing is the northernmost city, so the nearest to the bar, which must not cover it.
  const under = (await bar.boundingBox())!;
  expect((await marker(page, "beijing").boundingBox())!.y).toBeGreaterThanOrEqual(under.y + under.height);

  await marker(page, "shanghai").focus();
  await page.keyboard.press("Enter");
  await expect(bar).toContainText("上海");
  await expect(marker(page, "beijing")).toHaveAttribute("aria-pressed", "false");
  // Pressing it again lets it go.
  await page.keyboard.press("Enter");
  await expect(bar).toHaveCount(0);

  // Closing it from the bar puts the focus back on the city it was about.
  await page.keyboard.press("Enter");
  await expect(bar.getByRole("status")).toContainText("上海");
  await bar.getByRole("button", { name: "关闭城市信息" }).click();
  await expect(bar).toHaveCount(0);
  await expect(marker(page, "shanghai")).toBeFocused();
  // The status outlives the bar, so the next city's text is a change to it and is read out.
  await expect(map(page).getByRole("status")).toHaveCount(1);

  await marker(page, "shanghai").click();
  await bar.getByRole("link", { name: "查看上海" }).click();
  await expect(page).toHaveURL(/\/cities\/shanghai$/);
  await expect(page.getByTestId("line-sh-1")).toBeVisible();
});

test("cities too close to draw apart are one marker, and pressing it opens them up without losing the focus", async ({ page }) => {
  await open(page, { delta: true });
  await tab(page, "足迹地图").click();
  await ready(page);
  const group = page.getByRole("button", { name: "广州等 2 座城市，坐过 3 条线路，放大查看" });
  await expect(group).toHaveText("3");
  await expect(marker(page, "guangzhou")).toHaveCount(0);
  await group.focus();
  await page.keyboard.press("Enter");
  await expect(marker(page, "guangzhou")).toHaveText("2");
  await expect(marker(page, "foshan")).toHaveText("1");
  await expect(group).toHaveCount(0);
  await expect(marker(page, "guangzhou")).toBeFocused();
  // Apart now, so each can be pressed.
  await marker(page, "foshan").click();
  await expect(page.getByTestId("footprint-city-bar")).toContainText("佛山");
});

test("forced colours leave the selected tab, a group and a pressed city recognisable", async ({ page }) => {
  await page.emulateMedia({ forcedColors: "active" });
  await open(page, { delta: true });
  const underline = (name: string) => tab(page, name).evaluate((el) => getComputedStyle(el, "::after").borderBottomWidth);
  expect(await underline("列表")).toBe("2px");
  await tab(page, "足迹地图").click();
  await ready(page);
  expect(await underline("足迹地图")).toBe("2px");
  expect(await underline("列表")).toBe("0px");
  await expect(page.getByTestId("footprint-group-guangzhou")).toHaveCSS("border-top-style", "double");
  await expect(marker(page, "beijing")).toHaveCSS("border-top-width", "2px");
  await marker(page, "beijing").click();
  await expect(marker(page, "beijing")).toHaveCSS("border-top-width", "4px");
});

test("a city without a position is named under the map instead of vanishing", async ({ page }) => {
  await open(page, { shanghai: { latitudeDeg: undefined, longitudeDeg: undefined } });
  await tab(page, "足迹地图").click();
  await ready(page);
  await expect(marker(page, "beijing")).toBeVisible();
  await expect(marker(page, "shanghai")).toHaveCount(0);
  await expect(page.getByTestId("footprint-unplaced")).toContainText("有 1 座坐过的城市还没有坐标，没有画在地图上：上海。");
});

test("a record removed from the list is gone from the map", async ({ page }) => {
  await open(page);
  await page.getByRole("button", { name: "编辑 2号线 乘坐年份" }).click();
  await page.getByRole("dialog").getByRole("button", { name: "移除此线路足迹" }).click();
  await expect(page.getByRole("dialog")).toHaveCount(0);
  await expect(page.getByRole("region", { name: "上海" })).not.toContainText("2号线");
  await tab(page, "足迹地图").click();
  await ready(page);
  await expect(marker(page, "shanghai")).toHaveText("1");
});

test("positions that cannot be read leave the base map and the list, and the retry draws the cities", async ({ page }) => {
  await open(page);
  let down = true;
  await page.route("**/bff.metro.v1.CatalogService/ListCities", (r) => (down ? r.fulfill({ status: 503, contentType: "application/json", body: '{"code":"unavailable","message":"down"}' }) : r.fallback()));
  await tab(page, "足迹地图").click();
  await ready(page);
  const strip = page.getByTestId("footprint-strip");
  await expect(strip).toContainText("城市坐标没有加载成功");
  down = false;
  await strip.getByRole("button", { name: "重试" }).click();
  await expect(marker(page, "shanghai")).toBeVisible();
  await expect(strip).toHaveCount(0);
});

test("a base map that fails says so, and its retry brings the cities back", async ({ page }) => {
  const { host } = await open(page);
  host.mode.style = "fail";
  await tab(page, "足迹地图").click();
  await expect(map(page)).toHaveAttribute("data-map-state", "error", { timeout: 30000 });
  await expect(page.getByTestId("map-notice")).toContainText("地图样式没有加载成功");
  host.mode.style = "ok";
  await page.getByTestId("map-retry").click();
  await ready(page);
  await expect(marker(page, "shanghai")).toBeVisible();
  await expect(marker(page, "beijing")).toBeVisible();
});

test("without WebGL 2 nothing is fetched and the list still works", async ({ page }) => {
  await page.addInitScript(() => {
    const original = HTMLCanvasElement.prototype.getContext;
    HTMLCanvasElement.prototype.getContext = function (this: HTMLCanvasElement, id: string, ...rest: unknown[]) {
      return id === "webgl2" ? null : (original as (...args: unknown[]) => unknown).call(this, id, ...rest);
    } as typeof original;
  });
  const { requests } = await open(page);
  await tab(page, "足迹地图").click();
  await expect(map(page)).toHaveAttribute("data-map-state", "unsupported");
  await expect(page.getByTestId("map-notice")).toContainText("乘坐记录列表不受影响");
  await page.waitForTimeout(300);
  expect(mapRequests(requests)).toEqual([]);
  await tab(page, "列表").click();
  await expect(page.getByRole("region", { name: "上海" })).toBeVisible();
});

test("the tile host is asked anonymously and is not told whose page it is", async ({ page, context }) => {
  await context.addCookies([{ name: TILE_COOKIE.name, value: TILE_COOKIE.value, domain: TILE_HOST, path: "/", secure: true, sameSite: "None" }]);
  const referers: (string | undefined)[] = [];
  page.on("request", (r) => void (new URL(r.url()).host === TILE_HOST && referers.push(r.headers()["referer"])));
  const { host } = await open(page, { path: "/u/rider" });
  await tab(page, "足迹地图").click();
  await ready(page);
  expect(host.counts.tiles).toBeGreaterThan(0);
  // The control: the same cookie is visible to a request that asks for credentials, so the check means something.
  await page.evaluate((url) => fetch(url, { credentials: "include", mode: "cors" }).then(() => undefined), `https://${TILE_HOST}/control`);
  expect(host.sawControlCookie).toBe(true);
  expect(host.identified).toEqual([]);
  expect(referers.filter((r) => r?.includes("rider"))).toEqual([]);
});
