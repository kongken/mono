import { expect, test, type Locator, type Page } from "@playwright/test";
import { serve, TILE_HOST, tilesSettled } from "./serve.ts";

const EXAMPLE = "#map=3.53/26.35/119.96";

type Hash = { zoom: number; lat: number; lng: number };
const hashOf = async (page: Page): Promise<Hash> => {
  // The view only: a pin may follow it as another parameter.
  const [zoom, lat, lng] = (await page.evaluate(() => location.hash)).replace("#map=", "").split("&")[0]!.split("/").map(Number);
  return { zoom, lat, lng };
};
const ready = async (page: Page) => {
  await expect(page.locator(".maplibregl-canvas")).toBeVisible();
  await expect(page.getByText("地图加载中…")).toHaveCount(0);
};
const centre = async (page: Page) => {
  const box = (await page.locator(".map").boundingBox())!;
  return { x: box.x + box.width / 2, y: box.y + box.height / 2 };
};
const noOverflow = (page: Page) => page.evaluate(() => document.documentElement.scrollWidth <= window.innerWidth);
const tiles = (page: Page) => page.locator("canvas.maplibregl-canvas");
/** Requests to a host other than the tile host's own style, TileJSON and tiles; the standard style's sprite is the style's own. */
const strays = (net: { other: string[] }) => net.other.filter((path) => !path.startsWith("/sprites/"));

test("a missing hash opens the default view and writes it to the address; the credits are visible links", async ({ page, context }) => {
  const net = await serve(context);
  await page.goto("/");
  await ready(page);
  await expect(page).toHaveURL(/#map=3\.50\/30\.00\/105\.00$/);
  const credits = page.getByLabel("地图署名");
  await expect(credits).toBeVisible();
  await expect(credits.getByRole("link", { name: "OpenFreeMap" })).toHaveAttribute("href", "https://openfreemap.org");
  await expect(credits.getByRole("link", { name: "© OpenMapTiles" })).toHaveAttribute("href", "https://www.openmaptiles.org/");
  await expect(credits.getByRole("link", { name: "OpenStreetMap" })).toHaveAttribute("href", "https://www.openstreetmap.org/copyright");
  // Only the configured tile host is asked, and the style's own TileJSON gives the tile path.
  expect(net.style).toBeGreaterThan(0);
  expect(net.tilejson).toBeGreaterThan(0);
  await expect.poll(() => net.tiles).toBeGreaterThan(0);
  expect(strays(net)).toEqual([]);
  expect(await noOverflow(page)).toBe(true);
});

test("the example link opens its view and survives a reload", async ({ page, context }) => {
  await serve(context);
  await page.goto(`/${EXAMPLE}`);
  await ready(page);
  await expect(page).toHaveURL(new RegExp(`${EXAMPLE.replace(/\./g, "\\.")}$`));
  await page.getByRole("button", { name: "放大地图" }).click();
  await expect.poll(async () => (await hashOf(page)).zoom).toBeCloseTo(4.53, 1);
  const before = await hashOf(page);
  await page.reload();
  await ready(page);
  const after = await hashOf(page);
  expect(after.zoom).toBeCloseTo(before.zoom, 2);
  expect(after.lat).toBeCloseTo(before.lat, 2);
  expect(after.lng).toBeCloseTo(before.lng, 2);
});

test("missing, malformed and out-of-range values fall back to the default view", async ({ page, context }) => {
  await serve(context);
  for (const bad of ["#map=", "#map=nope", "#map=3/95/10", "#map=3/10/200", "#map=30/10/10", "#map=1/2", "#map=1e1/2/3"]) {
    await page.goto(`/${bad}`);
    await ready(page);
    await expect(page, bad).toHaveURL(/#map=3\.50\/30\.00\/105\.00$/);
  }
});

test("editing the address to another view moves the map, and to a bad one returns to the default", async ({ page, context }) => {
  await serve(context);
  await page.goto("/");
  await ready(page);
  await page.evaluate(() => (location.hash = "#map=6/48.85/2.35"));
  await expect.poll(() => page.evaluate(() => location.hash)).toBe("#map=6.00/48.85/2.35");
  await page.evaluate(() => (location.hash = "#map=bad"));
  await expect.poll(() => page.evaluate(() => location.hash)).toBe("#map=3.50/30.00/105.00");
});

test("dragging pans the map and the address follows", async ({ page, context }) => {
  await serve(context);
  await page.goto(`/${EXAMPLE}`);
  await ready(page);
  const before = await hashOf(page);
  const { x, y } = await centre(page);
  await page.mouse.move(x, y);
  await page.mouse.down();
  await page.mouse.move(x - 150, y + 60, { steps: 8 });
  await page.mouse.up();
  await expect.poll(async () => (await hashOf(page)).lng).toBeGreaterThan(before.lng + 1);
  expect((await hashOf(page)).lat).toBeGreaterThan(before.lat);
  expect((await hashOf(page)).zoom).toBeCloseTo(before.zoom, 2);
});

test("a new visitor gets the standard map, and the game map is one tap away", async ({ page, context }) => {
  await serve(context);
  await page.goto(`/${EXAMPLE}`);
  await ready(page);
  await expect(page.locator(".app")).toHaveAttribute("data-theme", "standard");
  await expect(page.getByRole("button", { name: "标准地图" })).toHaveAttribute("aria-pressed", "true");
  await expect(page.getByRole("button", { name: "游戏地图" })).toHaveAttribute("aria-pressed", "false");
  // Looking is not choosing: nothing is saved until the visitor picks a theme.
  expect(await page.evaluate(() => localStorage.getItem("oz-maps-theme-v1"))).toBeNull();
});

test("the theme switch keeps the view and each theme draws its own style", async ({ page, context }) => {
  const net = await serve(context);
  await page.goto("/#map=7/31.23/121.47");
  await ready(page);
  const game = page.getByRole("button", { name: "游戏地图" });
  const standard = page.getByRole("button", { name: "标准地图" });
  await expect(standard).toHaveAttribute("aria-pressed", "true");
  const styleRequests = net.style;
  await game.click();
  await expect(game).toHaveAttribute("aria-pressed", "true");
  await ready(page);
  await expect(page.locator(".app")).toHaveAttribute("data-theme", "game");
  expect(await page.evaluate(() => location.hash)).toBe("#map=7.00/31.23/121.47");
  // The game theme is derived from the standard style's JSON, which is fetched by the page itself.
  expect(net.style).toBeGreaterThanOrEqual(styleRequests);
  await standard.click();
  await ready(page);
  await expect(page.locator(".app")).toHaveAttribute("data-theme", "standard");
  expect(await page.evaluate(() => location.hash)).toBe("#map=7.00/31.23/121.47");
  // Only the standard style asks for its sprite; every other request went to the configured tile host.
  expect(strays(net)).toEqual([]);
});

test("a chosen theme is remembered for the next visit, standard or game", async ({ page, context }) => {
  await serve(context);
  await page.goto(`/${EXAMPLE}`);
  await ready(page);
  await page.getByRole("button", { name: "游戏地图" }).click();
  await ready(page);
  await page.reload();
  await ready(page);
  await expect(page.getByRole("button", { name: "游戏地图" })).toHaveAttribute("aria-pressed", "true");
  await expect(page.locator(".app")).toHaveAttribute("data-theme", "game");
  expect(await page.evaluate(() => location.hash)).toBe(EXAMPLE);
  await page.getByRole("button", { name: "标准地图" }).click();
  await ready(page);
  await page.reload();
  await ready(page);
  await expect(page.getByRole("button", { name: "标准地图" })).toHaveAttribute("aria-pressed", "true");
});

test("an invalid saved theme falls back to the standard map", async ({ page, context }) => {
  await serve(context);
  await page.goto(`/${EXAMPLE}`);
  await ready(page);
  await page.evaluate(() => localStorage.setItem("oz-maps-theme-v1", "sepia"));
  await page.reload();
  await ready(page);
  await expect(page.locator(".app")).toHaveAttribute("data-theme", "standard");
});

test("unusable storage still opens the standard map and both themes work", async ({ page, context }) => {
  await serve(context);
  await page.addInitScript(() => {
    Object.defineProperty(window, "localStorage", {
      get() {
        throw new DOMException("denied", "SecurityError");
      },
    });
  });
  await page.goto(`/${EXAMPLE}`);
  await ready(page);
  await expect(page.locator(".app")).toHaveAttribute("data-theme", "standard");
  await page.getByRole("button", { name: "游戏地图" }).click();
  await ready(page);
  await expect(page.locator(".app")).toHaveAttribute("data-theme", "game");
  expect(await page.evaluate(() => location.hash)).toBe(EXAMPLE);
});

test("tapping the map shows the coordinates of that point and can copy them", async ({ page, context }) => {
  await serve(context);
  await context.grantPermissions(["clipboard-read", "clipboard-write"]);
  await page.goto(`/${EXAMPLE}`);
  await ready(page);
  const { x, y } = await centre(page);
  await page.mouse.click(x, y);
  const coords = page.getByTestId("picked-coords");
  await expect(coords).toBeVisible();
  const [lat, lng] = (await coords.innerText()).split(",").map(Number);
  const view = await hashOf(page);
  // The tapped point is the middle of the map, which is the view's centre.
  expect(Math.abs(lat - view.lat)).toBeLessThan(0.5);
  expect(Math.abs(lng - view.lng)).toBeLessThan(0.5);
  await page.getByRole("button", { name: "复制坐标" }).click();
  await expect(page.getByRole("button", { name: "已复制" })).toBeVisible();
  expect(await page.evaluate(() => navigator.clipboard.readText())).toBe(await coords.innerText());
  await page.getByRole("button", { name: "关闭坐标" }).click();
  await expect(coords).toHaveCount(0);
});

test("the current-position button is visible with a text label and a comfortable tap size", async ({ page, context }) => {
  await serve(context);
  await page.goto(`/${EXAMPLE}`);
  await ready(page);
  const button = page.getByRole("button", { name: "当前位置" });
  await expect(button).toBeVisible();
  await expect(button).toHaveText("当前位置");
  await expect(button).toBeEnabled();
  const box = (await button.boundingBox())!;
  expect(box.width).toBeGreaterThanOrEqual(44);
  expect(box.height).toBeGreaterThanOrEqual(44);
  const viewport = page.viewportSize()!;
  expect(box.x).toBeGreaterThanOrEqual(0);
  expect(box.x + box.width).toBeLessThanOrEqual(viewport.width);
  // It does not sit on top of the theme switch.
  const toolbar = (await page.locator(".toolbar").boundingBox())!;
  expect(toolbar.x + toolbar.width <= box.x || box.y + box.height <= toolbar.y || toolbar.y + toolbar.height <= box.y).toBe(true);
  expect(await noOverflow(page)).toBe(true);
});

test("locating is only done on request and moves the map to the position", async ({ page, context }) => {
  await serve(context);
  await context.grantPermissions(["geolocation"]);
  await context.setGeolocation({ latitude: 31.2304, longitude: 121.4737, accuracy: 25 });
  let asked = 0;
  await page.exposeFunction("__asked", () => asked++);
  await page.addInitScript(() => {
    const original = navigator.geolocation.getCurrentPosition.bind(navigator.geolocation);
    navigator.geolocation.getCurrentPosition = (...args) => {
      void (window as unknown as { __asked: () => void }).__asked();
      return original(...args);
    };
  });
  await page.goto(`/${EXAMPLE}`);
  await ready(page);
  await page.waitForTimeout(500);
  expect(asked).toBe(0);
  await expect(page.locator(".me")).toHaveCount(0);
  await page.getByRole("button", { name: "当前位置" }).click();
  await expect(page.getByText(/已定位到你的位置/)).toBeVisible();
  expect(asked).toBe(1);
  await expect.poll(async () => (await hashOf(page)).lat, { timeout: 15000 }).toBeCloseTo(31.23, 1);
  const view = await hashOf(page);
  expect(view.lng).toBeCloseTo(121.47, 1);
  expect(view.zoom).toBeGreaterThanOrEqual(12);
  await expect(page.locator(".me")).toBeVisible();
  // The marker is where the map was centred: the middle of the map.
  const me = (await page.locator(".me").boundingBox())!;
  const middle = await centre(page);
  expect(Math.abs(me.x + me.width / 2 - middle.x)).toBeLessThan(8);
  expect(Math.abs(me.y + me.height / 2 - middle.y)).toBeLessThan(8);
  // Still asked only because of the tap.
  expect(asked).toBe(1);
});

test("while the browser is deciding the button says so and cannot be pressed twice", async ({ page, context }) => {
  await serve(context);
  await page.addInitScript(() => {
    (window as unknown as { __calls: number }).__calls = 0;
    navigator.geolocation.getCurrentPosition = () => {
      (window as unknown as { __calls: number }).__calls++;
    };
  });
  await page.goto(`/${EXAMPLE}`);
  await ready(page);
  const button = page.getByRole("button", { name: /当前位置/ });
  await button.click();
  await expect(button).toBeDisabled();
  await expect(button).toHaveAttribute("aria-busy", "true");
  await expect(button).toHaveText("定位中…");
  expect(await page.evaluate(() => (window as unknown as { __calls: number }).__calls)).toBe(1);
});

test("a refused location permission is explained, leaves the map where it was, and can be retried", async ({ page, context }) => {
  await serve(context);
  await context.clearPermissions();
  await page.goto(`/${EXAMPLE}`);
  await ready(page);
  await page.getByRole("button", { name: "当前位置" }).click();
  const alert = page.getByRole("alert").filter({ hasText: "定位被拒绝" });
  await expect(alert).toBeVisible();
  expect(await page.evaluate(() => location.hash)).toBe(EXAMPLE);
  await expect(page.locator(".me")).toHaveCount(0);
  // The button is usable again, and so is the retry in the message.
  await expect(page.getByRole("button", { name: "当前位置" })).toBeEnabled();
  await context.grantPermissions(["geolocation"]);
  await context.setGeolocation({ latitude: 31.2304, longitude: 121.4737, accuracy: 25 });
  await alert.getByRole("button", { name: "重试" }).click();
  await expect(page.getByText(/已定位到你的位置/)).toBeVisible();
  await expect(page.locator(".me")).toBeVisible();
});

test("a location timeout is explained and the next try can succeed", async ({ page, context }) => {
  await serve(context);
  await context.grantPermissions(["geolocation"]);
  await context.setGeolocation({ latitude: 31.2304, longitude: 121.4737, accuracy: 25 });
  await page.addInitScript(() => {
    const original = navigator.geolocation.getCurrentPosition.bind(navigator.geolocation);
    let calls = 0;
    navigator.geolocation.getCurrentPosition = (success, failure, options) => {
      if (calls++ === 0) {
        setTimeout(() => failure?.({ code: 3, message: "timeout", PERMISSION_DENIED: 1, POSITION_UNAVAILABLE: 2, TIMEOUT: 3 }), 50);
        return;
      }
      original(success, failure, options);
    };
  });
  await page.goto(`/${EXAMPLE}`);
  await ready(page);
  await page.getByRole("button", { name: "当前位置" }).click();
  const alert = page.getByRole("alert").filter({ hasText: "定位超时" });
  await expect(alert).toBeVisible();
  expect(await page.evaluate(() => location.hash)).toBe(EXAMPLE);
  await expect(page.locator(".me")).toHaveCount(0);
  await page.getByRole("button", { name: "当前位置" }).click();
  await expect(page.getByText(/已定位到你的位置/)).toBeVisible();
  await expect(alert).toHaveCount(0);
  await expect(page.locator(".me")).toBeVisible();
});

test("sharing copies the link, and opening it in a new page restores the view", async ({ page, context }) => {
  await serve(context);
  await context.grantPermissions(["clipboard-read", "clipboard-write"]);
  await page.goto("/#map=9.5/39.9/116.4");
  await ready(page);
  await page.getByRole("button", { name: "分享当前视角" }).click();
  await expect(page.getByText("链接已复制")).toBeVisible();
  const link = await page.getByLabel("分享链接").inputValue();
  expect(link).toBe(page.url());
  expect(await page.evaluate(() => navigator.clipboard.readText())).toBe(link);
  expect(link).toMatch(/#map=9\.50\/39\.900\/116\.400$/);
  const other = await context.newPage();
  await other.goto(link);
  await ready(other);
  expect(await other.evaluate(() => location.hash)).toBe("#map=9.50/39.900/116.400");
});

test("when the clipboard is refused the link is shown to copy by hand", async ({ page, context }) => {
  await serve(context);
  await page.addInitScript(() => {
    Object.defineProperty(navigator, "clipboard", { value: { writeText: () => Promise.reject(new Error("denied")) } });
  });
  await page.goto(`/${EXAMPLE}`);
  await ready(page);
  await page.getByRole("button", { name: "分享当前视角" }).click();
  await expect(page.getByText("无法自动复制")).toBeVisible();
  await expect(page.getByLabel("分享链接")).toHaveValue(page.url());
});

test("a style that cannot be loaded is reported, and retrying works once it is back", async ({ page, context }) => {
  let failing = true;
  const net = await serve(context);
  await context.route(`https://${TILE_HOST}/styles/liberty`, (route) => {
    if (failing) return route.fulfill({ status: 503, headers: { "access-control-allow-origin": "*" }, body: "down" });
    return route.fallback();
  });
  await page.goto(`/${EXAMPLE}`);
  const alert = page.getByRole("alert").filter({ hasText: "地图样式加载失败" });
  await expect(alert).toBeVisible();
  // No other map service is asked in its place.
  expect(strays(net)).toEqual([]);
  expect(net.tiles).toBe(0);
  expect(await page.evaluate(() => location.hash)).toBe(EXAMPLE);
  failing = false;
  await alert.getByRole("button", { name: "重试" }).click();
  await expect(alert).toHaveCount(0);
  await ready(page);
  await expect.poll(() => net.tiles).toBeGreaterThan(0);
});

test("the standard theme reports a style that cannot be loaded too", async ({ page, context }) => {
  let failing = false;
  const net = await serve(context);
  // Start on the game theme, so the standard one is the one switched to.
  await page.addInitScript(() => localStorage.setItem("oz-maps-theme-v1", "game"));
  await context.route(`https://${TILE_HOST}/styles/liberty`, (route) => {
    if (failing) return route.fulfill({ status: 503, headers: { "access-control-allow-origin": "*" }, body: "down" });
    return route.fallback();
  });
  await page.goto(`/${EXAMPLE}`);
  await ready(page);
  failing = true;
  await page.getByRole("button", { name: "标准地图" }).click();
  await expect(page.getByRole("alert").filter({ hasText: "地图样式加载失败" })).toBeVisible();
  // The view is untouched, and going back to the other theme works without a reload.
  expect(await page.evaluate(() => location.hash)).toBe(EXAMPLE);
  failing = false;
  const tilesBefore = net.tiles;
  await page.getByRole("button", { name: "游戏地图" }).click();
  // The game theme is drawn again from the restored style: its tiles are asked for and the map settles ...
  await expect.poll(() => net.tiles).toBeGreaterThan(tilesBefore);
  await expect(page.getByText("地图加载中…")).toHaveCount(0);
  // ... and nothing is left over from the failed attempt: no error, no warning (a late answer to the failed
  // standard-style request must not be shown against the game theme).
  await expect(page.getByRole("alert")).toHaveCount(0);
  await page.waitForTimeout(1000);
  await expect(page.getByRole("alert")).toHaveCount(0);
  expect(await page.evaluate(() => location.hash)).toBe(EXAMPLE);
});

test("the game theme reports a style that cannot be loaded, and retrying works once it is back", async ({ page, context }) => {
  let failing = true;
  const net = await serve(context);
  await page.addInitScript(() => localStorage.setItem("oz-maps-theme-v1", "game"));
  await context.route(`https://${TILE_HOST}/styles/liberty`, (route) => {
    if (failing) return route.fulfill({ status: 503, headers: { "access-control-allow-origin": "*" }, body: "down" });
    return route.fallback();
  });
  await page.goto(`/${EXAMPLE}`);
  const alert = page.getByRole("alert").filter({ hasText: "地图样式加载失败" });
  await expect(alert).toBeVisible();
  expect(net.other).toEqual([]);
  failing = false;
  await alert.getByRole("button", { name: "重试" }).click();
  await expect(alert).toHaveCount(0);
  await ready(page);
  await expect.poll(() => net.tiles).toBeGreaterThan(0);
});

test("tiles that all fail are reported without switching to another service", async ({ page, context }) => {
  const net = await serve(context, { tiles: "fail" });
  await page.goto(`/${EXAMPLE}`);
  await expect(page.getByRole("alert").filter({ hasText: "地图瓦片加载失败" })).toBeVisible();
  await expect(page.getByRole("alert").getByRole("button", { name: "重试" })).toBeVisible();
  expect(strays(net)).toEqual([]);
  // The credits stay on screen in the error state.
  await expect(page.getByLabel("地图署名")).toBeVisible();
});

test("without WebGL the page says so and asks no map server", async ({ page, context }) => {
  const net = await serve(context);
  await page.addInitScript(() => {
    const original = HTMLCanvasElement.prototype.getContext;
    HTMLCanvasElement.prototype.getContext = function (this: HTMLCanvasElement, type: string, ...rest: unknown[]) {
      if (/webgl/i.test(type)) return null;
      return (original as (...args: unknown[]) => unknown).call(this, type, ...rest) as never;
    } as typeof original;
  });
  await page.goto(`/${EXAMPLE}`);
  await expect(page.getByRole("alert").filter({ hasText: "WebGL" })).toBeVisible();
  await expect(tiles(page)).toHaveCount(0);
  await expect(page.getByLabel("地图署名")).toBeVisible();
  expect(net.style + net.tilejson + net.tiles).toBe(0);
  expect(net.other).toEqual([]);
});

test("the layout fits the screen with every panel open", async ({ page, context }) => {
  await serve(context);
  await context.grantPermissions(["clipboard-read", "clipboard-write"]);
  await page.goto(`/${EXAMPLE}`);
  await ready(page);
  const { x, y } = await centre(page);
  await page.mouse.click(x, y);
  await page.getByRole("button", { name: "分享当前视角" }).click();
  await expect(page.getByTestId("picked-coords")).toBeVisible();
  await expect(page.getByLabel("分享链接")).toBeVisible();
  expect(await noOverflow(page)).toBe(true);
  const viewport = page.viewportSize()!;
  for (const name of ["所选位置", "分享视角"]) {
    const box = (await page.getByLabel(name).boundingBox())!;
    expect(box.x).toBeGreaterThanOrEqual(0);
    expect(box.x + box.width).toBeLessThanOrEqual(viewport.width);
    expect(box.y).toBeGreaterThanOrEqual(0);
    expect(box.y + box.height).toBeLessThanOrEqual(viewport.height);
  }
  // The two panels do not cover each other.
  const a = (await page.getByLabel("所选位置").boundingBox())!;
  const b = (await page.getByLabel("分享视角").boundingBox())!;
  expect(a.y + a.height <= b.y + 1 || b.y + b.height <= a.y + 1).toBe(true);
});

// ---- Place search: a catalogue of cities and airports bundled with the page ----

const search = (page: Page) => page.getByRole("combobox", { name: "搜索城市或机场" });
const options = (page: Page) => page.getByRole("listbox", { name: "搜索结果" }).getByRole("option");
/** The result row of an airport, found by its code chip (a plain text match would find "SHA" inside "Shanghai"). */
const airportRow = (page: Page, code: string) => options(page).filter({ has: page.locator(".result-code", { hasText: new RegExp(`^${code}$`) }) });
const press = (button: Locator) => (test.info().project.name === "mobile" ? button.tap() : button.click());
const pickOption = async (page: Page, name: string | RegExp) => {
  const option = options(page).filter({ hasText: name }).first();
  // Phones tap, desktops click: the same row either way.
  if (test.info().project.name === "mobile") await option.tap();
  else await option.click();
};
/** Count the page's requests and geolocation calls from now on. */
const watch = async (page: Page) => {
  const seen: string[] = [];
  page.on("request", (request) => {
    if (!/^(data|blob):/.test(request.url())) seen.push(request.url());
  });
  return seen;
};

test("typing never sends the text or a position anywhere, and choosing a Chinese city name centres and marks it", async ({ page, context }) => {
  const net = await serve(context);
  let asked = false;
  await page.exposeFunction("__asked", () => (asked = true));
  await page.addInitScript(() => {
    const original = navigator.geolocation.getCurrentPosition.bind(navigator.geolocation);
    navigator.geolocation.getCurrentPosition = (...args) => {
      void (window as unknown as { __asked: () => void }).__asked();
      return original(...args);
    };
  });
  await page.goto(`/${EXAMPLE}`);
  await ready(page);
  await tilesSettled(page, net);
  const requests = await watch(page);
  await search(page).click();
  // The scope is written on the box before anything is typed.
  await expect(page.getByText(/搜索范围：\d+ 个常用城市和 \d+ 个主要机场/)).toBeVisible();
  await search(page).pressSequentially("上海", { delay: 30 });
  await expect(options(page).first()).toContainText("上海");
  await expect(options(page).first()).toContainText("城市");
  await expect(airportRow(page, "PVG")).toHaveCount(1);
  await expect(airportRow(page, "SHA")).toHaveCount(1);
  // Nothing was asked of anyone while typing.
  expect(requests).toEqual([]);
  await search(page).press("Enter");
  await expect.poll(async () => (await hashOf(page)).lat, { timeout: 15000 }).toBeCloseTo(31.22, 1);
  const view = await hashOf(page);
  expect(view.lng).toBeCloseTo(121.46, 1);
  expect(view.zoom).toBeCloseTo(10, 1);
  await expect(page.locator(".pin")).toBeVisible();
  await expect(page.getByTestId("picked-place")).toContainText("上海");
  const [lat, lng] = (await page.getByTestId("picked-coords").innerText()).split(",").map(Number);
  expect(lat).toBeCloseTo(31.2222, 3);
  expect(lng).toBeCloseTo(121.4581, 3);
  await expect(options(page)).toHaveCount(0);
  expect(asked).toBe(false);
  // Only the configured map host was asked (for the tiles of the new view); no third party saw the search.
  // (The standard style, the default, also asks its own sprite.)
  expect(net.other.filter((path) => !path.startsWith("/sprites/"))).toEqual([]);
  expect(requests.every((url) => new URL(url).host === TILE_HOST || new URL(url).hostname === "127.0.0.1")).toBe(true);
  expect(requests.some((url) => /上海|%E4%B8%8A|shanghai/i.test(decodeURIComponent(url)))).toBe(false);
});

test("an English name and an IATA code both work, and an airport is its own kind of result", async ({ page, context }) => {
  await serve(context);
  await page.goto(`/${EXAMPLE}`);
  await ready(page);
  await search(page).fill("TOKYO");
  await expect(options(page).first()).toContainText("城市");
  await expect(options(page).first()).toContainText("东京");
  await expect(airportRow(page, "NRT")).toHaveCount(1);
  await expect(airportRow(page, "HND")).toHaveCount(1);
  await search(page).fill("pvg");
  const top = options(page).first();
  await expect(top).toContainText("机场");
  await expect(top).toContainText("上海浦东国际机场");
  await expect(top).toContainText("PVG");
  await pickOption(page, "上海浦东");
  await expect.poll(async () => (await hashOf(page)).lat, { timeout: 15000 }).toBeCloseTo(31.14, 1);
  const view = await hashOf(page);
  expect(view.lng).toBeCloseTo(121.8, 1);
  expect(view.zoom).toBeCloseTo(13, 1);
  await expect(page.getByTestId("picked-place")).toContainText("机场");
  await expect(page.getByTestId("picked-place")).toContainText("PVG");
  await expect(page.locator(".pin")).toBeVisible();
});

test("places with one name are listed apart, and the arrow keys choose between them", async ({ page, context }) => {
  await serve(context);
  await page.goto(`/${EXAMPLE}`);
  await ready(page);
  await search(page).fill("伦敦");
  const cities = options(page).filter({ hasText: "城市" });
  await expect(cities).toHaveCount(2);
  const first = await cities.nth(0).innerText();
  const second = await cities.nth(1).innerText();
  expect(first).not.toBe(second);
  expect(first).toContain("英国");
  expect(second).toContain("加拿大");
  await expect(search(page)).toHaveAttribute("aria-expanded", "true");
  // The first result is active; Down moves to the next, Up goes back.
  const activeOf = async () => (await search(page).getAttribute("aria-activedescendant")) ?? "";
  const start = await activeOf();
  await search(page).press("ArrowDown");
  expect(await activeOf()).not.toBe(start);
  await expect(options(page).nth(1)).toHaveAttribute("aria-selected", "true");
  await search(page).press("ArrowUp");
  expect(await activeOf()).toBe(start);
  await search(page).press("ArrowDown");
  await search(page).press("Enter");
  await expect.poll(async () => (await hashOf(page)).lat, { timeout: 15000 }).toBeCloseTo(42.98, 1);
  expect((await hashOf(page)).lng).toBeCloseTo(-81.25, 1);
  await expect(page.getByTestId("picked-place")).toContainText("加拿大");
});

test("a query the catalogue cannot answer says so and the scope, and Enter does nothing", async ({ page, context }) => {
  await serve(context);
  await page.goto(`/${EXAMPLE}`);
  await ready(page);
  await search(page).fill("火星基地");
  await expect(options(page)).toHaveCount(0);
  await expect(page.getByText("没有找到“火星基地”")).toBeVisible();
  await expect(page.getByText(/不能搜索地址、酒店或景点/)).toBeVisible();
  await search(page).press("Enter");
  await page.waitForTimeout(300);
  expect(await page.evaluate(() => location.hash)).toBe(EXAMPLE);
  await expect(page.locator(".pin")).toHaveCount(0);
  await expect(page.getByTestId("picked-coords")).toHaveCount(0);
  // A street address is not a place of the catalogue either.
  await search(page).fill("北京市朝阳区建国路88号");
  await expect(page.getByText(/没有找到/)).toBeVisible();
});

test("Escape closes the list, then clears the text; the clear button empties the box", async ({ page, context }) => {
  await serve(context);
  await page.goto(`/${EXAMPLE}`);
  await ready(page);
  await search(page).fill("paris");
  await expect(options(page).first()).toContainText("巴黎");
  await search(page).press("Escape");
  await expect(options(page)).toHaveCount(0);
  await expect(search(page)).toHaveValue("paris");
  await search(page).press("Escape");
  await expect(search(page)).toHaveValue("");
  await search(page).fill("paris");
  await page.getByRole("button", { name: "清除搜索" }).click();
  await expect(search(page)).toHaveValue("");
  await expect(search(page)).toBeFocused();
  expect(await page.evaluate(() => location.hash)).toBe(EXAMPLE);
});

test("search sits alongside the theme, locate, share and tap-to-pick without breaking them", async ({ page, context }) => {
  await serve(context);
  await context.grantPermissions(["clipboard-read", "clipboard-write", "geolocation"]);
  await context.setGeolocation({ latitude: 48.8566, longitude: 2.3522, accuracy: 25 });
  await page.goto(`/${EXAMPLE}`);
  await ready(page);
  await search(page).fill("Kyoto");
  await pickOption(page, "京都");
  await expect.poll(async () => (await hashOf(page)).lat, { timeout: 15000 }).toBeCloseTo(35.01, 1);
  await expect(page.getByTestId("picked-place")).toContainText("京都");
  // The theme switch keeps the view and the marked place.
  const searched = await hashOf(page);
  await page.getByRole("button", { name: "游戏地图" }).click();
  await ready(page);
  await expect(page.locator(".app")).toHaveAttribute("data-theme", "game");
  await expect(page.locator(".pin")).toBeVisible();
  const afterTheme = await hashOf(page);
  expect(afterTheme.lat).toBeCloseTo(searched.lat, 2);
  expect(afterTheme.lng).toBeCloseTo(searched.lng, 2);
  // Sharing names the searched view.
  await page.getByRole("button", { name: "分享当前视角" }).click();
  await expect(page.getByLabel("分享链接")).toHaveValue(new RegExp(`#map=10\\.00/35\\.0\\d*/135\\.7`));
  // Tapping the map takes over the marker: the place name goes, the coordinates stay.
  const { x, y } = await centre(page);
  await page.mouse.click(x, y - 100);
  await expect(page.getByTestId("picked-place")).toHaveCount(0);
  await expect(page.getByTestId("picked-coords")).toBeVisible();
  await expect(page.locator(".pin")).toHaveCount(1);
  // Locating still works and the search text is untouched.
  await page.getByRole("button", { name: "当前位置" }).click();
  await expect.poll(async () => (await hashOf(page)).lat, { timeout: 15000 }).toBeCloseTo(48.86, 1);
  await expect(page.locator(".me")).toBeVisible();
  await expect(search(page)).toHaveValue("京都");
  // The blue dot is not a pick: the link still carries the tapped pin, not the location.
  expect(await page.evaluate(() => location.hash)).toMatch(/&pin=\d+\.\d{6}\/\d+\.\d{6}$/);
});

test("the search results fit the screen and the controls stay reachable", async ({ page, context }) => {
  await serve(context);
  await page.goto(`/${EXAMPLE}`);
  await ready(page);
  await search(page).fill("international");
  await expect(options(page)).toHaveCount(8);
  expect(await noOverflow(page)).toBe(true);
  const viewport = page.viewportSize()!;
  const box = (await page.locator(".search").boundingBox())!;
  expect(box.x).toBeGreaterThanOrEqual(0);
  expect(box.x + box.width).toBeLessThanOrEqual(viewport.width);
  expect(box.y + box.height).toBeLessThanOrEqual(viewport.height);
  const controls = (await page.locator(".controls").boundingBox())!;
  expect(box.x + box.width).toBeLessThanOrEqual(controls.x);
  // Every row is a comfortable touch target.
  for (const row of await options(page).all()) expect((await row.boundingBox())!.height).toBeGreaterThanOrEqual(44);
  await expect(page.getByText(/共 \d+ 个结果，只显示前 8 个/)).toBeVisible();
  // The credits for the catalogue are on screen.
  await expect(page.getByLabel("地图署名").getByRole("link", { name: "GeoNames" })).toHaveAttribute("href", "https://www.geonames.org/");
  await expect(page.getByLabel("地图署名").getByRole("link", { name: "OurAirports" })).toBeVisible();
});

test("with a picked place and the share panel open the layout still fits", async ({ page, context }) => {
  await serve(context);
  await context.grantPermissions(["clipboard-read", "clipboard-write"]);
  await page.goto(`/${EXAMPLE}`);
  await ready(page);
  await search(page).fill("LHR");
  await options(page).first().click();
  await page.getByRole("button", { name: "分享当前视角" }).click();
  await expect(page.getByTestId("picked-place")).toBeVisible();
  await expect(page.getByLabel("分享链接")).toBeVisible();
  expect(await noOverflow(page)).toBe(true);
  const viewport = page.viewportSize()!;
  for (const name of ["所选位置", "分享视角"]) {
    const box = (await page.getByLabel(name).boundingBox())!;
    expect(box.x).toBeGreaterThanOrEqual(0);
    expect(box.x + box.width).toBeLessThanOrEqual(viewport.width);
    expect(box.y).toBeGreaterThanOrEqual(0);
    expect(box.y + box.height).toBeLessThanOrEqual(viewport.height);
  }
  const a = (await page.getByLabel("所选位置").boundingBox())!;
  const b = (await page.getByLabel("分享视角").boundingBox())!;
  expect(a.y + a.height <= b.y + 1 || b.y + b.height <= a.y + 1).toBe(true);
});

const intersects = (a: { x: number; y: number; width: number; height: number }, b: { x: number; y: number; width: number; height: number }) =>
  a.x < b.x + b.width && b.x < a.x + a.width && a.y < b.y + b.height && b.y < a.y + a.height;

test("a searched place becomes the pin of the link: it survives a reload and a new page, and typed coordinates replace it", async ({ page, context }) => {
  await serve(context);
  await context.grantPermissions(["clipboard-read", "clipboard-write"]);
  await page.goto(`/${EXAMPLE}`);
  await ready(page);
  await search(page).fill("pvg");
  await pickOption(page, "上海浦东");
  const link = /^#map=13\.00\/31\.1\d+\/121\.8\d*&pin=31\.143400\/121\.805000$/;
  await expect.poll(() => page.evaluate(() => location.hash)).toMatch(link);
  await expect(page.locator(".pin")).toHaveCount(1);
  await expect(page.getByTestId("picked-place")).toContainText("PVG");
  await expect(page.getByTestId("picked-coords")).toHaveText("31.14340, 121.80500");
  // Said once to a screen reader.
  await expect(page.getByRole("status").filter({ hasText: "已跳转到机场上海浦东国际机场，并放置了图钉。" })).toHaveCount(1);

  // The share link is the address, pin included.
  await page.getByRole("button", { name: "分享当前视角" }).click();
  await expect(page.getByText("分享当前视角和图钉")).toBeVisible();
  const shared = await page.getByLabel("分享链接").inputValue();
  expect(shared).toBe(page.url());
  expect(new URL(shared).hash).toMatch(link);

  // A reload and a fresh page bring back the view and the pin (the place's name is not part of the link).
  await page.reload();
  await ready(page);
  await expect(page.getByTestId("picked-coords")).toHaveText("31.14340, 121.80500");
  await expect(page.getByTestId("picked-place")).toHaveCount(0);
  await expect(page.locator(".pin")).toHaveCount(1);
  const other = await context.newPage();
  await other.goto(shared);
  await ready(other);
  await expect(other.getByTestId("picked-coords")).toHaveText("31.14340, 121.80500");
  expect(await other.evaluate(() => location.hash)).toMatch(link);

  // A pin link opened on this page and then a new search: one pin, the newest.
  await search(page).fill("heathrow");
  await pickOption(page, "LHR");
  await expect(page.getByTestId("picked-place")).toContainText("LHR");
  await expect(page.locator(".pin")).toHaveCount(1);
  await expect.poll(() => page.evaluate(() => location.hash)).toMatch(/&pin=51\.470700\/-0\.459900$/);

  // Typed coordinates take over from the searched place; the name goes, the address follows.
  await press(page.getByRole("button", { name: "输入坐标跳转" }));
  await page.getByLabel("纬度, 经度").fill("39.9042, 116.4074");
  await press(page.getByRole("button", { name: "前往" }));
  await expect(page.getByTestId("picked-place")).toHaveCount(0);
  await expect(page.getByTestId("picked-coords")).toHaveText("39.90420, 116.40740");
  expect(await page.evaluate(() => location.hash)).toBe("#map=14.00/39.90420/116.40740&pin=39.904200/116.407400");
  // Closing the pin removes it from the address, as before.
  await page.getByRole("button", { name: "关闭坐标" }).click();
  expect(await page.evaluate(() => location.hash)).toBe("#map=14.00/39.90420/116.40740");
});

test("an old link with a pin opens as before, and searching from it moves the pin", async ({ page, context }) => {
  await serve(context);
  await page.goto("/#map=14.00/39.90420/116.40740&pin=39.904200/116.407400");
  await ready(page);
  await expect(page.getByTestId("picked-coords")).toHaveText("39.90420, 116.40740");
  await search(page).fill("东京");
  await pickOption(page, "东京");
  await expect.poll(() => page.evaluate(() => location.hash)).toMatch(/&pin=35\.689500\/139\.691700$/);
  await expect(page.locator(".pin")).toHaveCount(1);
  await expect(page.getByTestId("picked-place")).toContainText("东京");
});

test("the search box, its results, the coordinate form and the panels never cover the locate button or each other", async ({ page, context }) => {
  await serve(context);
  await page.goto(`/${EXAMPLE}`);
  await ready(page);
  const locate = page.getByRole("button", { name: "当前位置" });
  await expect(locate).toBeVisible();
  const buttons = async () => {
    const boxes = [];
    for (const name of ["当前位置", "放大地图", "缩小地图", "分享当前视角", "输入坐标跳转"]) boxes.push((await page.getByRole("button", { name }).boundingBox())!);
    return boxes;
  };
  // Results open (a full list), the coordinate form open under the search box.
  await search(page).fill("international");
  await expect(options(page)).toHaveCount(8);
  for (const box of await buttons()) {
    expect(intersects((await page.locator(".search").boundingBox())!, box)).toBe(false);
  }
  await search(page).press("Escape");
  await press(page.getByRole("button", { name: "输入坐标跳转" }));
  await expect(page.getByRole("form", { name: "坐标跳转" })).toBeVisible();
  // One tool at a time in the corner: the form takes the search box's place, clear of the buttons.
  await expect(page.locator(".search")).toBeHidden();
  const formBox = (await page.getByRole("form", { name: "坐标跳转" }).boundingBox())!;
  for (const box of await buttons()) expect(intersects(formBox, box)).toBe(false);
  expect(await noOverflow(page)).toBe(true);
  // Closing the form brings the search box back with what was typed.
  await page.getByRole("button", { name: "关闭跳转面板" }).click();
  await expect(page.locator(".search")).toBeVisible();
  await expect(search(page)).toHaveValue("international");
  // With a picked place and the share panel open, the search field still sits clear of everything.
  await search(page).fill("LHR");
  await options(page).first().click();
  await page.getByRole("button", { name: "分享当前视角" }).click();
  const field = (await page.locator(".search-field").boundingBox())!;
  for (const name of ["所选位置", "分享视角"]) expect(intersects(field, (await page.getByLabel(name).boundingBox())!)).toBe(false);
});
