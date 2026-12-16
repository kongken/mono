import { expect, test, type Page } from "@playwright/test";
import { serve, type Buildings } from "./serve.ts";

// A view over a place the example tiles fill with buildings: zoom 15, where the tiles carry the building layer.
const CITY = "#map=15.00/31.23000/121.47000";

type Hash = { zoom: number; lat: number; lng: number };
const hashOf = async (page: Page): Promise<Hash> => {
  const [zoom, lat, lng] = (await page.evaluate(() => location.hash)).replace("#map=", "").split("&")[0]!.split("/").map(Number);
  return { zoom, lat, lng };
};
const ready = async (page: Page) => {
  await expect(page.locator(".maplibregl-canvas")).toBeVisible();
  await expect(page.getByText("地图加载中…")).toHaveCount(0);
};
const app = (page: Page) => page.locator(".app");
const camera = async (page: Page) => ({
  pitch: Number(await app(page).getAttribute("data-pitch")),
  bearing: Number(await app(page).getAttribute("data-bearing")),
});
const toggle = (page: Page) => page.getByRole("button", { name: "3D 建筑" });
const pad = (page: Page) => page.getByRole("group", { name: "视角控制" });
const noOverflow = (page: Page) => page.evaluate(() => document.documentElement.scrollWidth <= window.innerWidth);
const centre = async (page: Page) => {
  const box = (await page.locator(".map").boundingBox())!;
  return { x: box.x + box.width / 2, y: box.y + box.height / 2 };
};

async function open(page: Page, context: Parameters<typeof serve>[0], hash = CITY, buildings: Buildings = "tall") {
  const net = await serve(context, { buildings });
  await page.goto(`/${hash}`);
  await ready(page);
  return net;
}

/** 3D switched on and settled: tilted to the starting angle, buildings drawn (or the hint about why not shown). */
async function on(page: Page) {
  await toggle(page).click();
  await expect(pad(page)).toBeVisible();
  await expect.poll(async () => (await camera(page)).pitch).toBe(50);
  await expect(page.getByText("地图加载中…")).toHaveCount(0);
}

test("every visit starts flat: the 3D switch is off and nothing of its controls is shown", async ({ page, context }) => {
  const net = await open(page, context);
  await expect(toggle(page)).toBeVisible();
  await expect(toggle(page)).toHaveAttribute("aria-pressed", "false");
  await expect(app(page)).toHaveAttribute("data-view", "2d");
  await expect(pad(page)).toHaveCount(0);
  await expect(page.getByTestId("view-hint")).toHaveCount(0);
  expect(await camera(page)).toEqual({ pitch: 0, bearing: 0 });
  expect(await page.evaluate(() => location.hash)).toBe(CITY);
  // 3D is not remembered between visits (no storage, no address parameter): a reload is flat again.
  await toggle(page).click();
  await expect(pad(page)).toBeVisible();
  await page.reload();
  await ready(page);
  await expect(toggle(page)).toHaveAttribute("aria-pressed", "false");
  expect(await page.evaluate(() => location.hash)).toBe(CITY);
  expect(net.other.filter((path) => !path.startsWith("/sprites/"))).toEqual([]);
});

test("switching 3D on tilts the map and stands the buildings up without moving the centre or the zoom", async ({ page, context }) => {
  const net = await open(page, context);
  const before = await hashOf(page);
  await on(page);
  await expect(toggle(page)).toHaveAttribute("aria-pressed", "true");
  await expect(app(page)).toHaveAttribute("data-view", "3d");
  // The extruded buildings of the tile are drawn, so there is nothing to explain.
  await expect.poll(async () => Number(await pad(page).getAttribute("data-extruded"))).toBeGreaterThan(0);
  await expect(page.getByTestId("view-hint")).toHaveCount(0);
  const after = await hashOf(page);
  expect(after.zoom).toBeCloseTo(before.zoom, 2);
  expect(after.lat).toBeCloseTo(before.lat, 4);
  expect(after.lng).toBeCloseTo(before.lng, 4);
  // The address stays a plain view link: no tilt or rotation in it.
  expect(await page.evaluate(() => location.hash)).toBe(CITY);
  expect(net.other.filter((path) => !path.startsWith("/sprites/"))).toEqual([]);
  expect(await noOverflow(page)).toBe(true);
});

test("one press restores the flat 2D map, keeping the centre and the zoom", async ({ page, context }) => {
  await open(page, context);
  const before = await hashOf(page);
  await on(page);
  await pad(page).getByRole("button", { name: "顺时针旋转地图" }).click();
  await expect.poll(async () => (await camera(page)).bearing).not.toBe(0);
  await pad(page).getByRole("button", { name: "恢复 2D" }).click();
  await expect(pad(page)).toHaveCount(0);
  await expect(app(page)).toHaveAttribute("data-view", "2d");
  await expect(toggle(page)).toHaveAttribute("aria-pressed", "false");
  await expect.poll(() => camera(page)).toEqual({ pitch: 0, bearing: 0 });
  const after = await hashOf(page);
  expect(after.zoom).toBeCloseTo(before.zoom, 2);
  expect(after.lat).toBeCloseTo(before.lat, 4);
  expect(after.lng).toBeCloseTo(before.lng, 4);
  expect(await page.evaluate(() => location.hash)).toBe(CITY);
  // Flat means flat: the tilt is locked again, so turning 3D back on starts from the same place as the first time.
  await on(page);
  expect((await camera(page)).bearing).toBe(0);
});

test("the 3D switch itself also turns 3D off", async ({ page, context }) => {
  await open(page, context);
  await on(page);
  await toggle(page).click();
  await expect(pad(page)).toHaveCount(0);
  await expect.poll(() => camera(page)).toEqual({ pitch: 0, bearing: 0 });
});

test("the compass turns north up again and keeps the tilt", async ({ page, context }) => {
  await open(page, context);
  await on(page);
  const compass = pad(page).getByRole("button", { name: /^指南针/ });
  await expect(compass).toHaveAccessibleName("指南针：正北朝上");
  await pad(page).getByRole("button", { name: "逆时针旋转地图" }).click();
  await pad(page).getByRole("button", { name: "逆时针旋转地图" }).click();
  await expect.poll(async () => (await camera(page)).bearing).toBe(30);
  await expect(compass).toHaveAccessibleName("指南针：地图已旋转 30°，点按恢复正北朝上");
  await compass.click();
  await expect.poll(async () => (await camera(page)).bearing).toBe(0);
  await expect(compass).toHaveAccessibleName("指南针：正北朝上");
  expect((await camera(page)).pitch).toBe(50);
});

test("the tilt buttons stay between flat and the steepest angle", async ({ page, context }) => {
  await open(page, context);
  await on(page);
  const steeper = pad(page).getByRole("button", { name: /更斜/ });
  const flatter = pad(page).getByRole("button", { name: /更平/ });
  await steeper.click();
  await expect.poll(async () => (await camera(page)).pitch).toBe(60);
  await expect(steeper).toBeDisabled();
  for (let i = 0; i < 6; i++) {
    await flatter.click();
    await expect.poll(async () => (await camera(page)).pitch).toBe(Math.max(0, 60 - 10 * (i + 1)));
  }
  await expect(flatter).toBeDisabled();
  // Still 3D at a tilt of zero: only "恢复 2D" or the switch leaves it.
  await expect(app(page)).toHaveAttribute("data-view", "3d");
});

test("the 3D controls are big enough to touch and sit inside the screen, apart from the other buttons", async ({ page, context }) => {
  await open(page, context);
  await on(page);
  const viewport = page.viewportSize()!;
  const boxes = [];
  for (const button of await page.locator(".controls button").all()) {
    if (!(await button.isVisible())) continue;
    const box = (await button.boundingBox())!;
    expect(box.width, await button.getAttribute("aria-label") ?? "").toBeGreaterThanOrEqual(44);
    expect(box.height).toBeGreaterThanOrEqual(44);
    expect(box.x).toBeGreaterThanOrEqual(0);
    expect(box.x + box.width).toBeLessThanOrEqual(viewport.width);
    expect(box.y + box.height).toBeLessThanOrEqual(viewport.height);
    boxes.push(box);
  }
  for (const [i, a] of boxes.entries()) {
    for (const b of boxes.slice(i + 1)) {
      const apart = a.x + a.width <= b.x || b.x + b.width <= a.x || a.y + a.height <= b.y || b.y + b.height <= a.y;
      expect(apart).toBe(true);
    }
  }
  // The switch is in the toolbar, level with the theme buttons, inside the screen and away from the column and the search box.
  const switchBox = (await toggle(page).boundingBox())!;
  expect(switchBox.height).toBeGreaterThanOrEqual(36);
  expect(switchBox.x + switchBox.width).toBeLessThanOrEqual(viewport.width);
  const toolbar = (await page.locator(".toolbar").boundingBox())!;
  expect(switchBox.x).toBeGreaterThanOrEqual(toolbar.x);
  expect(switchBox.x + switchBox.width).toBeLessThanOrEqual(toolbar.x + toolbar.width);
  for (const box of [...boxes, (await page.getByRole("combobox").boundingBox())!]) {
    expect(box.x + box.width <= switchBox.x || switchBox.x + switchBox.width <= box.x || box.y + box.height <= switchBox.y || switchBox.y + switchBox.height <= box.y).toBe(true);
  }
  // The credits are never covered.
  const credits = (await page.getByLabel("地图署名").boundingBox())!;
  for (const box of boxes) expect(box.y + box.height).toBeLessThanOrEqual(credits.y);
  expect(await noOverflow(page)).toBe(true);
});

test("with 3D on the other panels still fit: the pad stays clear of the coordinates panel, and steps aside on a phone while the share panel is open", async ({ page, context }) => {
  await open(page, context);
  await on(page);
  const { x, y } = await centre(page);
  // Away from the buttons on the right: a tap on the map picks a point.
  const spot = { x: x - 100, y: y - 100 };
  if (test.info().project.name === "mobile") await page.touchscreen.tap(spot.x, spot.y);
  else await page.mouse.click(spot.x, spot.y);
  await expect(page.getByTestId("picked-coords")).toBeVisible();
  const apartFrom = async (name: string) => {
    const padBox = (await pad(page).boundingBox())!;
    const panel = (await page.getByRole("region", { name }).boundingBox())!;
    return panel.x + panel.width <= padBox.x || padBox.x + padBox.width <= panel.x || panel.y + panel.height <= padBox.y || padBox.y + padBox.height <= panel.y;
  };
  expect(await apartFrom("所选位置")).toBe(true);
  await page.getByRole("button", { name: "分享当前视角" }).click();
  await expect(page.getByLabel("分享视角")).toBeVisible();
  if (test.info().project.name === "mobile") {
    await expect(pad(page)).toBeHidden();
    // Closing the share panel brings the pad back, and the view is as it was.
    await page.getByRole("button", { name: "关闭分享" }).click();
    await expect(pad(page)).toBeVisible();
    expect((await camera(page)).pitch).toBe(50);
  } else {
    expect(await apartFrom("所选位置")).toBe(true);
    expect(await apartFrom("分享视角")).toBe(true);
  }
  if (test.info().project.name === "mobile") {
    // Measuring has a tall panel at the bottom: the pad steps aside while it is open, and 3D stays.
    await page.getByRole("button", { name: "测距", exact: true }).click();
    await expect(pad(page)).toBeHidden();
    await page.getByRole("button", { name: "测距", exact: true }).click();
    await expect(pad(page)).toBeVisible();
    expect(await camera(page)).toEqual({ pitch: 50, bearing: 0 });
  }
  // The category panel under the search box is never reached by the pad.
  await page.getByRole("button", { name: "探索周边", exact: true }).click();
  const poi = (await page.locator(".poi-panel").boundingBox())!;
  const padNow = (await pad(page).boundingBox())!;
  expect(poi.x + poi.width <= padNow.x || padNow.y + padNow.height <= poi.y || poi.y + poi.height <= padNow.y).toBe(true);
  expect(await noOverflow(page)).toBe(true);
});

test("a theme switch keeps 3D, the tilt and the view, and the game theme stands its buildings up too", async ({ page, context }) => {
  await open(page, context);
  await on(page);
  await pad(page).getByRole("button", { name: "顺时针旋转地图" }).click();
  await expect.poll(async () => (await camera(page)).bearing).toBe(-15);
  const before = await hashOf(page);
  await page.getByRole("button", { name: "游戏地图" }).click();
  await expect(app(page)).toHaveAttribute("data-theme", "game");
  await ready(page);
  await expect(app(page)).toHaveAttribute("data-view", "3d");
  expect(await camera(page)).toEqual({ pitch: 50, bearing: -15 });
  await expect.poll(async () => Number(await pad(page).getAttribute("data-extruded"))).toBeGreaterThan(0);
  expect(await hashOf(page)).toEqual(before);
  await page.getByRole("button", { name: "标准地图" }).click();
  await expect(app(page)).toHaveAttribute("data-theme", "standard");
  await ready(page);
  await expect.poll(async () => Number(await pad(page).getAttribute("data-extruded"))).toBeGreaterThan(0);
  expect(await camera(page)).toEqual({ pitch: 50, bearing: -15 });
  // Back to flat in the other theme, and the game map is flat too.
  await page.getByRole("button", { name: "游戏地图" }).click();
  await ready(page);
  await pad(page).getByRole("button", { name: "恢复 2D" }).click();
  await expect.poll(() => camera(page)).toEqual({ pitch: 0, bearing: 0 });
  await expect(page.getByTestId("view-hint")).toHaveCount(0);
});

test("below zoom 14 the tiles have no buildings, and the page says so", async ({ page, context }) => {
  await open(page, context, "#map=9.00/31.23000/121.47000");
  await on(page);
  const hint = page.getByTestId("view-hint");
  await expect(hint).toContainText("放大到 14 级以上");
  await expect(hint).toHaveAttribute("data-kind", "zoom");
  // Zooming in on the tilted map brings the buildings and takes the note away.
  await page.evaluate(() => (location.hash = "#map=15.00/31.23000/121.47000"));
  await expect(hint).toHaveCount(0);
  await expect.poll(async () => Number(await pad(page).getAttribute("data-extruded"))).toBeGreaterThan(0);
});

for (const kind of ["none", "hidden", "flat"] as const) {
  test(`with ${kind === "none" ? "no building data" : kind === "hidden" ? "only footprints hidden for 3D" : "buildings without heights"} the map stays flat, usable, and says why`, async ({ page, context }) => {
    await open(page, context, CITY, kind);
    await on(page);
    const hint = page.getByTestId("view-hint");
    await expect(hint).toContainText("没有带高度数据的建筑");
    await expect(hint).toHaveAttribute("data-kind", "no-buildings");
    await expect(pad(page)).toHaveAttribute("data-extruded", "0");
    // Nothing is broken: the map can still be turned and put back.
    await pad(page).getByRole("button", { name: "顺时针旋转地图" }).click();
    await expect.poll(async () => (await camera(page)).bearing).toBe(-15);
    await pad(page).getByRole("button", { name: "恢复 2D" }).click();
    await expect.poll(() => camera(page)).toEqual({ pitch: 0, bearing: 0 });
    await expect(hint).toHaveCount(0);
  });
}

test("a tile failure with 3D on leaves the controls working and the page's usual tile warning", async ({ page, context }) => {
  await serve(context, { tiles: "fail" });
  await page.goto(`/${CITY}`);
  await expect(page.getByRole("alert").filter({ hasText: "地图瓦片加载失败" })).toBeVisible();
  await toggle(page).click();
  await expect(pad(page)).toBeVisible();
  await pad(page).getByRole("button", { name: "恢复 2D" }).click();
  await expect(pad(page)).toHaveCount(0);
});

test("places, pins and the coordinates panel work on the tilted map", async ({ page, context }) => {
  await open(page, context);
  await on(page);
  const { x, y } = await centre(page);
  await page.mouse.click(x, y);
  const coords = page.getByTestId("picked-coords");
  await expect(coords).toBeVisible();
  const [lat, lng] = (await coords.innerText()).split(",").map(Number);
  expect(Math.abs(lat - 31.23)).toBeLessThan(0.002);
  expect(Math.abs(lng - 121.47)).toBeLessThan(0.002);
  await expect(page).toHaveURL(/&pin=31\.2\d+\/121\.4\d+$/);
  // The search box still jumps (and keeps the tilt).
  await page.getByRole("combobox").fill("PVG");
  await page.getByRole("option").first().click();
  await expect(page.getByTestId("picked-place")).toContainText("PVG");
  expect((await camera(page)).pitch).toBe(50);
});

test.describe("mouse", () => {
  test.skip(({ isMobile }) => isMobile, "mouse gestures are for the desktop project");

  test("a right-button drag turns and tilts the map in 3D, and does nothing on the flat map", async ({ page, context }) => {
    await open(page, context);
    const { x, y } = await centre(page);
    const drag = async (dx: number, dy: number) => {
      await page.mouse.move(x, y);
      await page.mouse.down({ button: "right" });
      await page.mouse.move(x + dx / 2, y + dy / 2, { steps: 5 });
      await page.mouse.move(x + dx, y + dy, { steps: 5 });
      await page.mouse.up({ button: "right" });
    };
    await drag(120, 0);
    expect(await camera(page)).toEqual({ pitch: 0, bearing: 0 });
    await on(page);
    await drag(120, 0);
    await expect.poll(async () => (await camera(page)).bearing).not.toBe(0);
    const turned = await camera(page);
    await drag(0, -80);
    await expect.poll(async () => (await camera(page)).pitch).not.toBe(turned.pitch);
    // The compass brings north back; the keyboard turns too (Shift with an arrow key).
    await pad(page).getByRole("button", { name: /^指南针/ }).click();
    await expect.poll(async () => (await camera(page)).bearing).toBe(0);
    await page.locator("canvas.maplibregl-canvas").focus();
    await page.keyboard.press("Shift+ArrowRight");
    await expect.poll(async () => (await camera(page)).bearing).not.toBe(0);
  });

  test("Ctrl with a left-button drag also turns the map, and an ordinary drag still pans it", async ({ page, context }) => {
    await open(page, context);
    await on(page);
    const { x, y } = await centre(page);
    const before = await hashOf(page);
    await page.mouse.move(x, y);
    await page.mouse.down();
    await page.mouse.move(x - 120, y + 40, { steps: 8 });
    await page.mouse.up();
    await expect.poll(async () => (await hashOf(page)).lng).toBeGreaterThan(before.lng);
    expect((await camera(page)).bearing).toBe(0);
    await page.keyboard.down("Control");
    await page.mouse.move(x, y);
    await page.mouse.down();
    await page.mouse.move(x + 100, y, { steps: 8 });
    await page.mouse.up();
    await page.keyboard.up("Control");
    await expect.poll(async () => (await camera(page)).bearing).not.toBe(0);
  });
});

test.describe("touch", () => {
  test.skip(({ isMobile }) => !isMobile, "touch gestures are for the mobile project");

  /** Two fingers through Chromium's own touch input, since a page cannot make a real multi-touch gesture. */
  async function twoFingers(page: Page, path: (t: number) => [{ x: number; y: number }, { x: number; y: number }], steps = 12) {
    const cdp = await page.context().newCDPSession(page);
    const send = (type: string, points: { x: number; y: number }[]) =>
      cdp.send("Input.dispatchTouchEvent", { type, touchPoints: points.map((point, id) => ({ x: point.x, y: point.y, id })) });
    await send("touchStart", path(0));
    for (let i = 1; i <= steps; i++) await send("touchMove", path(i / steps));
    await send("touchEnd", []);
    await cdp.detach();
  }

  test("a two-finger twist turns the map and a two-finger drag tilts it, in 3D only", async ({ page, context }) => {
    await open(page, context);
    // Both fingers stay left of the column of buttons on the right, so that every touch lands on the map.
    const { y } = await centre(page);
    const x = 120;
    const twist = (t: number): [{ x: number; y: number }, { x: number; y: number }] => {
      const angle = (t * Math.PI) / 3;
      const r = 60;
      return [
        { x: x + r * Math.cos(angle), y: y + r * Math.sin(angle) },
        { x: x - r * Math.cos(angle), y: y - r * Math.sin(angle) },
      ];
    };
    const slide = (t: number): [{ x: number; y: number }, { x: number; y: number }] => [
      { x: x - 50, y: y - 120 * t },
      { x: x + 50, y: y - 120 * t },
    ];
    // Flat map: a twist or a slide changes nothing.
    await twoFingers(page, twist);
    await twoFingers(page, slide);
    expect(await camera(page)).toEqual({ pitch: 0, bearing: 0 });
    await on(page);
    await twoFingers(page, twist);
    await expect.poll(async () => (await camera(page)).bearing).not.toBe(0);
    const turned = await camera(page);
    await twoFingers(page, slide);
    await expect.poll(async () => (await camera(page)).pitch).not.toBe(turned.pitch);
    // Gestures do not move the view away from where it was, beyond what the fingers did.
    expect((await hashOf(page)).zoom).toBeGreaterThan(14.5);
    await pad(page).getByRole("button", { name: "恢复 2D" }).click();
    await expect.poll(() => camera(page)).toEqual({ pitch: 0, bearing: 0 });
  });
});
