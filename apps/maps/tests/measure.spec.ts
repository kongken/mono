import { expect, test, type Locator, type Page } from "@playwright/test";
import { serve } from "./serve.ts";

// Distance measuring. Every test runs on the desktop project and on the phone project.
// The view is at zoom 6 on the equator, where one pixel is 78271.517 / 2^6 * cos(lat) metres (MapLibre's 512 px tiles),
// so points tapped a known number of pixels apart have a known distance.
const VIEW = "#map=6/0/105";
const METRES_PER_PIXEL = 78271.517 / 2 ** 6;

const ready = async (page: Page) => {
  await expect(page.locator(".maplibregl-canvas")).toBeVisible();
  await expect(page.getByText("地图加载中…")).toHaveCount(0);
};
const hash = (page: Page) => page.evaluate(() => location.hash);
const noOverflow = (page: Page) => page.evaluate(() => document.documentElement.scrollWidth <= window.innerWidth);
const press = (button: Locator) => (test.info().project.name === "mobile" ? button.tap() : button.click());
const measureButton = (page: Page) => page.getByRole("button", { name: "测距", exact: true });
const panel = (page: Page) => page.getByRole("region", { name: "测距", exact: true });
const total = (page: Page) => page.getByTestId("measure-total");
const legs = (page: Page) => page.getByTestId("measure-leg");
const points = (page: Page) => page.locator(".measure-point");

/** A point of the map at an offset from its top-left corner, in CSS pixels: the same spot on both screen sizes. */
async function tapAt(page: Page, x: number, y: number) {
  const box = (await page.locator(".map").boundingBox())!;
  await page.mouse.click(box.x + x, box.y + y);
}
/** The horizontal middle of the map: the longitude of the view. */
const middle = async (page: Page) => ((await page.locator(".map").boundingBox())!.width) / 2;

/** The number in a "12.35 公里" or "850 米" text, in metres. */
function metres(text: string): number {
  const match = /([\d.]+) (公里|米)/.exec(text);
  if (!match) throw new Error(`no distance in ${text}`);
  return Number(match[1]) * (match[2] === "公里" ? 1000 : 1);
}
const near = (actual: number, expected: number, fraction: number) => expect(Math.abs(actual - expected)).toBeLessThanOrEqual(expected * fraction);

async function startMeasuring(page: Page) {
  await press(measureButton(page));
  await expect(panel(page)).toBeVisible();
}

/**
 * Columns of the page, in the band of rows around `y`, that hold the colour of the measured line: found in a
 * screenshot, so what is counted is what a visitor sees (the map is drawn in a canvas, which the DOM cannot be asked).
 */
async function lineColumns(page: Page, y: number): Promise<number[]> {
  const shot = (await page.screenshot()).toString("base64");
  return page.evaluate(
    async ({ shot, y }) => {
      const image = new Image();
      image.src = `data:image/png;base64,${shot}`;
      await image.decode();
      const scale = image.width / window.innerWidth;
      const canvas = document.createElement("canvas");
      canvas.width = image.width;
      canvas.height = image.height;
      const context = canvas.getContext("2d")!;
      context.drawImage(image, 0, 0);
      const columns: number[] = [];
      for (let x = 0; x < window.innerWidth; x++) {
        for (let dy = -2; dy <= 2; dy++) {
          const [r, g, b] = context.getImageData(Math.round(x * scale), Math.round((y + dy) * scale), 1, 1).data;
          if (Math.abs(r! - 217) < 25 && Math.abs(g! - 72) < 25 && Math.abs(b! - 15) < 25) {
            columns.push(x);
            break;
          }
        }
      }
      return columns;
    },
    { shot, y },
  );
}

test("two points give their straight-line distance in metres or kilometres, and exiting restores the plain map", async ({ page, context }) => {
  await serve(context);
  await page.goto(`/${VIEW}`);
  await ready(page);
  const half = await middle(page);

  await expect(panel(page)).toHaveCount(0);
  await expect(measureButton(page)).toHaveAttribute("aria-pressed", "false");
  await startMeasuring(page);
  await expect(measureButton(page)).toHaveAttribute("aria-pressed", "true");
  await expect(panel(page)).toContainText("点地图添加起点");
  await expect(panel(page)).toContainText("不是导航路程");
  await expect(total(page)).toContainText("0 米");

  // Two points 100 px apart: 100 * 1223 m, within the little that latitude changes it.
  await tapAt(page, half - 50, 300);
  await expect(points(page)).toHaveCount(1);
  await expect(total(page)).toContainText("0 米");
  await expect(legs(page)).toHaveCount(0);
  await tapAt(page, half + 50, 300);
  await expect(points(page)).toHaveCount(2);
  await expect(legs(page)).toHaveCount(1);
  const expected = 100 * METRES_PER_PIXEL;
  near(metres((await total(page).textContent())!), expected, 0.01);
  near(metres((await legs(page).first().locator(".measure-leg-length").textContent())!), expected, 0.01);
  await expect(legs(page).first().locator(".measure-leg-total")).toContainText("累计");
  await expect(total(page)).toContainText("公里");

  // While measuring a tap is a point, not a pin, and the address is not touched by it.
  await expect(page.locator(".pin")).toHaveCount(0);
  expect(await hash(page)).not.toContain("pin=");

  // The line is drawn between the two points and only there.
  await expect.poll(async () => (await lineColumns(page, 300)).length, { timeout: 10000 }).toBeGreaterThan(60);
  const drawn = await lineColumns(page, 300);
  expect(Math.min(...drawn)).toBeGreaterThanOrEqual(half - 50 - 16);
  expect(Math.max(...drawn)).toBeLessThanOrEqual(half + 50 + 16);

  // Exit: the panel and the points go, a tap places a pin again, and sharing carries it.
  await press(page.getByRole("button", { name: "退出测距" }));
  await expect(panel(page)).toHaveCount(0);
  await expect(points(page)).toHaveCount(0);
  await expect(measureButton(page)).toHaveAttribute("aria-pressed", "false");
  await tapAt(page, half, 300);
  await expect(page.locator(".pin")).toBeVisible();
  await expect(page.getByTestId("picked-coords")).toBeVisible();
  await expect.poll(() => hash(page)).toContain("&pin=");
  await press(page.getByRole("button", { name: "分享当前视角" }));
  await expect(page.getByLabel("分享视角")).toContainText("分享当前视角和图钉");
  expect(await page.getByLabel("分享链接").inputValue()).toBe(page.url());
  expect(await noOverflow(page)).toBe(true);
});

test("several points give each segment and the running total; undo and clear take them back", async ({ page, context }) => {
  await serve(context);
  await page.goto(`/${VIEW}`);
  await ready(page);
  const half = await middle(page);
  await startMeasuring(page);

  // 100 px east, then 100 px south, then 80 px west: 100 + 100 + 80 px of path. (The right-hand 130 px of a phone
  // screen belong to the column of buttons, so every tap stays left of that.)
  await tapAt(page, half - 60, 280);
  await tapAt(page, half + 40, 280);
  await tapAt(page, half + 40, 380);
  await tapAt(page, half - 40, 380);
  await expect(points(page)).toHaveCount(4);
  await expect(legs(page)).toHaveCount(3);
  const lengths: number[] = [];
  const cumulative: number[] = [];
  for (let i = 0; i < 3; i++) {
    lengths.push(metres((await legs(page).nth(i).locator(".measure-leg-length").textContent())!));
    cumulative.push(metres((await legs(page).nth(i).locator(".measure-leg-total").textContent())!));
  }
  near(lengths[0]!, 100 * METRES_PER_PIXEL, 0.01);
  near(lengths[1]!, 100 * METRES_PER_PIXEL, 0.01);
  near(lengths[2]!, 80 * METRES_PER_PIXEL, 0.01);
  // The running total is the sum so far, to the rounding of what is shown (0.01 km).
  expect(Math.abs(cumulative[0]! - lengths[0]!)).toBeLessThanOrEqual(10);
  expect(Math.abs(cumulative[1]! - (lengths[0]! + lengths[1]!))).toBeLessThanOrEqual(20);
  expect(Math.abs(cumulative[2]! - (lengths[0]! + lengths[1]! + lengths[2]!))).toBeLessThanOrEqual(30);
  expect(metres((await total(page).textContent())!)).toBeCloseTo(cumulative[2]!, -1);
  const full = metres((await total(page).textContent())!);

  // Undo takes the last point back, one at a time, down to none; the buttons are off when there is nothing to undo.
  await press(page.getByRole("button", { name: "撤销" }));
  await expect(points(page)).toHaveCount(3);
  await expect(legs(page)).toHaveCount(2);
  expect(metres((await total(page).textContent())!)).toBeLessThan(full);
  await press(page.getByRole("button", { name: "撤销" }));
  await press(page.getByRole("button", { name: "撤销" }));
  await expect(points(page)).toHaveCount(1);
  await press(page.getByRole("button", { name: "撤销" }));
  await expect(points(page)).toHaveCount(0);
  await expect(page.getByRole("button", { name: "撤销" })).toBeDisabled();
  await expect(page.getByRole("button", { name: "清空" })).toBeDisabled();
  await expect(total(page)).toContainText("0 米");
  await expect.poll(async () => (await lineColumns(page, 280)).length).toBe(0);

  // Clear forgets everything at once and stays in the mode, so the next tap is a new first point.
  await tapAt(page, half - 60, 280);
  await tapAt(page, half + 40, 280);
  await tapAt(page, half + 40, 380);
  await expect(points(page)).toHaveCount(3);
  await press(page.getByRole("button", { name: "清空" }));
  await expect(points(page)).toHaveCount(0);
  await expect(panel(page)).toBeVisible();
  await tapAt(page, half, 300);
  await expect(points(page)).toHaveCount(1);
  await expect(page.locator(".pin")).toHaveCount(0);

  // A second tap on the very same spot adds nothing: a zero-length segment is no segment.
  await tapAt(page, half, 300);
  await expect(points(page)).toHaveCount(1);
  expect(await noOverflow(page)).toBe(true);
});

test("a measurement across the date line is the short way round and is drawn between its points", async ({ page, context }) => {
  await serve(context);
  await page.goto("/#map=6/0/180");
  await ready(page);
  const half = await middle(page);
  await startMeasuring(page);
  // One point 40 px west of the 180th meridian, one 40 px east of it (the longitude of the second is about -179.7).
  await tapAt(page, half - 40, 300);
  await tapAt(page, half + 40, 300);
  await expect(legs(page)).toHaveCount(1);
  const length = metres((await legs(page).first().locator(".measure-leg-length").textContent())!);
  near(length, 80 * METRES_PER_PIXEL, 0.01);
  expect(length).toBeLessThan(200_000);
  near(metres((await total(page).textContent())!), 80 * METRES_PER_PIXEL, 0.01);
  await expect.poll(async () => (await lineColumns(page, 300)).length, { timeout: 10000 }).toBeGreaterThan(60);
  const drawn = await lineColumns(page, 300);
  // Between the points, not across the whole map.
  expect(Math.min(...drawn)).toBeGreaterThanOrEqual(half - 40 - 16);
  expect(Math.max(...drawn)).toBeLessThanOrEqual(half + 40 + 16);
});

test("the position is asked for only by the button, becomes the start, and a refusal changes nothing else", async ({ page, context }) => {
  await serve(context);
  let asked = 0;
  await page.exposeFunction("__asked", () => asked++);
  await page.addInitScript(() => {
    const original = navigator.geolocation.getCurrentPosition.bind(navigator.geolocation);
    navigator.geolocation.getCurrentPosition = (...args) => {
      void (window as unknown as { __asked: () => void }).__asked();
      return original(...args);
    };
  });
  await context.clearPermissions();
  await page.goto(`/${VIEW}`);
  await ready(page);
  const half = await middle(page);
  await startMeasuring(page);
  await tapAt(page, half, 300);
  await tapAt(page, half + 40, 300);
  await page.waitForTimeout(300);
  // Entering the mode and tapping points never ask for the position.
  expect(asked).toBe(0);
  // The start can only be chosen while there is none.
  await expect(page.getByRole("button", { name: "用当前位置作起点" })).toHaveCount(0);
  await press(page.getByRole("button", { name: "清空" }));

  // Refused: said so, no point, mode and map as they were, and a tap still adds the first point.
  const before = await hash(page);
  await press(page.getByRole("button", { name: "用当前位置作起点" }));
  await expect(page.getByRole("alert").filter({ hasText: "定位被拒绝" })).toBeVisible();
  expect(asked).toBe(1);
  await expect(points(page)).toHaveCount(0);
  await expect(panel(page)).toBeVisible();
  await expect(page.locator(".me")).toHaveCount(0);
  expect(await hash(page)).toBe(before);
  await tapAt(page, half, 300);
  await expect(points(page)).toHaveCount(1);
  await press(page.getByRole("button", { name: "清空" }));

  // Allowed: the position is the first point, the map goes there, and the pin and the link are not involved.
  await context.grantPermissions(["geolocation"]);
  await context.setGeolocation({ latitude: 31.2304, longitude: 121.4737, accuracy: 25 });
  await press(page.getByRole("button", { name: "用当前位置作起点" }));
  await expect(page.getByText(/已把你的位置设为起点/)).toBeVisible();
  expect(asked).toBe(2);
  await expect(points(page)).toHaveCount(1);
  await expect(points(page).first()).toHaveClass(/start/);
  await expect(page.getByRole("button", { name: "用当前位置作起点" })).toHaveCount(0);
  await expect.poll(async () => Number((await hash(page)).replace("#map=", "").split("/")[1]), { timeout: 15000 }).toBeCloseTo(31.23, 1);
  expect(await hash(page)).not.toContain("pin=");
  await expect(page.locator(".pin")).toHaveCount(0);
  // The next tap adds the second point, which has a distance from the position.
  await tapAt(page, half + 40, 300);
  await expect(legs(page)).toHaveCount(1);
  expect(asked).toBe(2);
});

test("the plain locate button never makes a point, and Escape leaves the mode", async ({ page, context }) => {
  await serve(context);
  await context.grantPermissions(["geolocation"]);
  await context.setGeolocation({ latitude: 48.8566, longitude: 2.3522, accuracy: 25 });
  await page.goto(`/${VIEW}`);
  await ready(page);
  await startMeasuring(page);
  await press(page.getByRole("button", { name: "当前位置：定位到我的位置" }));
  await expect(page.getByText(/已定位到你的位置/)).toBeVisible();
  await expect(page.locator(".me")).toBeVisible();
  await expect(points(page)).toHaveCount(0);

  await tapAt(page, await middle(page), 300);
  await expect(points(page)).toHaveCount(1);
  if (test.info().project.name === "desktop") {
    await page.keyboard.press("Escape");
    await expect(panel(page)).toHaveCount(0);
    await expect(points(page)).toHaveCount(0);
  }
});

test("the line stays when the theme is switched, and the other tools keep working beside the measurement", async ({ page, context }) => {
  await serve(context);
  await page.goto(`/${VIEW}`);
  await ready(page);
  const half = await middle(page);
  await startMeasuring(page);
  await tapAt(page, half - 50, 300);
  await tapAt(page, half + 50, 300);
  await expect.poll(async () => (await lineColumns(page, 300)).length, { timeout: 10000 }).toBeGreaterThan(60);
  const before = await hash(page);

  await press(page.getByRole("button", { name: "游戏地图" }));
  await ready(page);
  await expect.poll(async () => (await lineColumns(page, 300)).length, { timeout: 15000 }).toBeGreaterThan(60);
  await expect(legs(page)).toHaveCount(1);
  expect((await hash(page)).split("&")[0]).toBe(before.split("&")[0]);
  await press(page.getByRole("button", { name: "标准地图" }));
  await ready(page);
  await expect.poll(async () => (await lineColumns(page, 300)).length, { timeout: 15000 }).toBeGreaterThan(60);

  // Sharing while measuring copies the view (the measurement is not in the link) and the measurement is back after.
  await context.grantPermissions(["clipboard-read", "clipboard-write"]);
  await press(page.getByRole("button", { name: "分享当前视角" }));
  await expect(page.getByLabel("分享视角")).toBeVisible();
  expect(await page.getByLabel("分享链接").inputValue()).not.toMatch(/measure|dist/);
  await press(page.getByRole("button", { name: "关闭分享" }));
  await expect(panel(page)).toBeVisible();
  await expect(legs(page)).toHaveCount(1);
});

test("the panel and the buttons do not cover each other and nothing overflows", async ({ page, context }) => {
  await serve(context);
  await page.goto(`/${VIEW}`);
  await ready(page);
  const half = await middle(page);
  await startMeasuring(page);
  for (let i = 0; i < 6; i++) await tapAt(page, half - 100 + i * 28, 280 + (i % 2) * 40);
  await expect(legs(page)).toHaveCount(5);

  const box = (await panel(page).boundingBox())!;
  const viewport = page.viewportSize()!;
  expect(box.x).toBeGreaterThanOrEqual(0);
  expect(box.x + box.width).toBeLessThanOrEqual(viewport.width);
  expect(box.y + box.height).toBeLessThanOrEqual(viewport.height);
  const overlaps = (a: { x: number; y: number; width: number; height: number }, b: typeof a) =>
    a.x < b.x + b.width && b.x < a.x + a.width && a.y < b.y + b.height && b.y < a.y + a.height;
  for (const button of await page.locator(".controls button").all()) expect(overlaps(box, (await button.boundingBox())!)).toBe(false);
  expect(overlaps(box, (await page.locator(".toolbar").boundingBox())!)).toBe(false);
  expect(overlaps(box, (await page.locator(".search").boundingBox())!)).toBe(false);
  // Every button of the panel is a finger-sized target.
  for (const button of await panel(page).getByRole("button").all()) expect((await button.boundingBox())!.height).toBeGreaterThanOrEqual(44);
  expect(await noOverflow(page)).toBe(true);

  if (process.env.E2E_SHOTS) await page.screenshot({ path: `${process.env.E2E_SHOTS}/measure-${test.info().project.name}.png` });
});

test("saved places and measuring live side by side: the list takes the corner while open, and neither loses its state", async ({ page, context }) => {
  await serve(context);
  await page.goto(`/${VIEW}`);
  await ready(page);
  // A saved place first, from the search box.
  await page.getByRole("combobox", { name: "搜索城市或机场" }).fill("上海");
  await page.getByRole("combobox", { name: "搜索城市或机场" }).press("Enter");
  await expect(page.getByTestId("picked-place")).toContainText("上海");
  await press(page.getByRole("button", { name: "收藏此地点" }));
  await expect(page.getByTestId("picked-favorite")).toContainText("已收藏：上海");

  // Measuring: the pin and its panel stay (the panel is only hidden), the measurement takes the corner.
  const half = await middle(page);
  await startMeasuring(page);
  await expect(page.getByLabel("所选位置")).toBeHidden();
  await expect(page.locator(".pin")).toBeVisible();
  await tapAt(page, half - 60, 300);
  await tapAt(page, half + 40, 300);
  await expect(legs(page)).toHaveCount(1);
  expect(await hash(page)).toContain("&pin=");

  // The list opens over it and, closed with Escape, leaves the mode and the points alone.
  await press(page.getByRole("button", { name: "收藏夹", exact: true }));
  await expect(page.getByRole("region", { name: "收藏的地点" })).toBeVisible();
  await expect(panel(page)).toBeHidden();
  const list = (await page.getByRole("region", { name: "收藏的地点" }).boundingBox())!;
  for (const button of await page.locator(".controls button").all()) {
    const b = (await button.boundingBox())!;
    expect(list.x < b.x + b.width && b.x < list.x + list.width && list.y < b.y + b.height && b.y < list.y + list.height).toBe(false);
  }
  if (test.info().project.name === "desktop") {
    await page.getByRole("region", { name: "收藏的地点" }).focus();
    await page.keyboard.press("Escape");
    await expect(page.getByRole("region", { name: "收藏的地点" })).toHaveCount(0);
    await expect(panel(page)).toBeVisible();
    await expect(legs(page)).toHaveCount(1);
    await press(page.getByRole("button", { name: "收藏夹", exact: true }));
  } else {
    await press(page.getByRole("button", { name: "关闭收藏夹" }));
    await expect(panel(page)).toBeVisible();
    await press(page.getByRole("button", { name: "收藏夹", exact: true }));
  }

  // Going back to the saved place puts the pin there and keeps measuring.
  await press(page.getByRole("button", { name: "回到地图：上海" }));
  await expect(panel(page)).toBeVisible();
  await expect(points(page)).toHaveCount(2);
  await expect(page.locator(".pin")).toBeVisible();

  // Out of the mode, the ordinary pin panel is back with its saved state; a tapped point is a pin again.
  await press(page.getByRole("button", { name: "退出测距" }));
  await expect(page.getByTestId("picked-favorite")).toContainText("已收藏：上海");
  await tapAt(page, half - 60, 300);
  await expect(points(page)).toHaveCount(0);
  await expect(page.getByRole("button", { name: "收藏此地点" })).toBeVisible();
  expect(await noOverflow(page)).toBe(true);
});
