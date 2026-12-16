import { expect, test, type Page } from "@playwright/test";
import { expectedCount, instanceCount, ORIGIN_HASH, servePoi, tileCenter, ORIGIN } from "./poiTiles.ts";
import { serve } from "./serve.ts";

const CATEGORIES = [
  { id: "restaurant", label: "餐厅", noun: "餐厅" },
  { id: "cafe", label: "咖啡", noun: "咖啡馆" },
  { id: "hotel", label: "酒店", noun: "酒店" },
  { id: "convenience", label: "便利店", noun: "便利店" },
  { id: "metro", label: "地铁站", noun: "地铁站" },
  { id: "toilets", label: "卫生间", noun: "卫生间" },
] as const;

const isMobile = () => test.info().project.name === "mobile";
const ready = async (page: Page) => {
  await expect(page.locator(".maplibregl-canvas")).toBeVisible();
  await expect(page.getByText("地图加载中…")).toHaveCount(0);
};
const status = (page: Page) => page.getByTestId("poi-status");
const openPanel = (page: Page) => page.getByRole("button", { name: "探索周边", exact: true }).click();
const chip = (page: Page, label: string) => page.getByRole("button", { name: label, exact: true });
const mapCenter = async (page: Page) => {
  const box = (await page.locator(".map").boundingBox())!;
  return { x: box.x + box.width / 2, y: box.y + box.height / 2 };
};
/** A tap on the map at a pixel offset from the middle of the view: a finger on a phone, the pointer on a desktop. */
const tapAt = async (page: Page, dx: number, dy: number) => {
  const { x, y } = await mapCenter(page);
  if (isMobile()) await page.touchscreen.tap(x + dx, y + dy);
  else await page.mouse.click(x + dx, y + dy);
};
const viewport = (page: Page) => page.viewportSize()!;
const countText = (n: number, noun: string) => new RegExp(`当前视野内有 ${n} 个${noun}。`);
/** A picture of the map around the two places the specs tap (right of the panel on a phone), to tell markers drawn from none. */
const swatch = async (page: Page) => {
  const { x, y } = await mapCenter(page);
  return page.screenshot({ clip: { x: x + 70, y: y + 20, width: 60, height: 120 } });
};

test.describe("category exploration", () => {
  test("the fixture tiles repeat places across tile edges, so counting needs de-duplication", async ({ page }) => {
    // Guards the fixture itself: a straddling cafe is in two tiles, so a naive count is larger than the truth.
    expect(instanceCount("cafe", viewport(page))).toBeGreaterThan(expectedCount("cafe", viewport(page)));
    expect(expectedCount("restaurant", viewport(page))).toBeGreaterThan(0);
  });

  test("each category shows exactly the places of the current view, each once, and nothing else", async ({ page, context }) => {
    const net = await serve(context);
    await servePoi(context);
    await page.goto(`/${ORIGIN_HASH}`);
    await ready(page);
    await openPanel(page);
    await expect(status(page)).toContainText("选择一个类别");
    for (const category of CATEGORIES) {
      await chip(page, category.label).click();
      await expect(chip(page, category.label)).toHaveAttribute("aria-pressed", "true");
      const expected = expectedCount(category.id, viewport(page));
      expect(expected, category.id).toBeGreaterThan(0);
      await expect(status(page)).toHaveText(countText(expected, category.noun));
      // Only one category at a time.
      for (const other of CATEGORIES) if (other.id !== category.id) await expect(chip(page, other.label)).toHaveAttribute("aria-pressed", "false");
    }
    // Nothing but the tile host was asked for places: the data is the map's own tiles.
    expect(net.other.filter((path) => !path.startsWith("/sprites/"))).toEqual([]);
  });

  test("the same place in two tiles is counted once, and a station mapped twice next to itself is one", async ({ page, context }) => {
    await serve(context);
    await servePoi(context);
    await page.goto(`/${ORIGIN_HASH}`);
    await ready(page);
    await openPanel(page);
    await chip(page, "咖啡").click();
    const cafes = expectedCount("cafe", viewport(page));
    expect(instanceCount("cafe", viewport(page))).toBeGreaterThan(cafes);
    await expect(status(page)).toHaveText(countText(cafes, "咖啡馆"));
    await chip(page, "地铁站").click();
    const stations = expectedCount("metro", viewport(page));
    await expect(status(page)).toHaveText(countText(stations, "地铁站"));
    // The twin node is in the tiles and is not a place of its own.
    expect(instanceCount("metro", viewport(page))).toBeGreaterThan(stations);
  });

  test("zoomed out it says so and offers the zoom; zooming in shows the places", async ({ page, context }) => {
    await serve(context);
    const log = await servePoi(context);
    const { lat, lng } = tileCenter(ORIGIN);
    await page.goto(`/#map=11.00/${lat.toFixed(5)}/${lng.toFixed(5)}`);
    await ready(page);
    await openPanel(page);
    await chip(page, "餐厅").click();
    await expect(status(page)).toHaveAttribute("data-state", "far");
    await expect(status(page)).toContainText("放大到 14 级");
    await expect(status(page)).toContainText("当前约 11.0 级");
    // No markers and no count are claimed at a zoom whose tiles are incomplete.
    await expect(status(page)).not.toContainText("个餐厅");
    await status(page).getByRole("button", { name: "放大到 14 级" }).click();
    await expect.poll(() => page.evaluate(() => location.hash)).toMatch(/^#map=14\.00\//);
    await expect(status(page)).toHaveText(countText(expectedCount("restaurant", viewport(page)), "餐厅"));
    expect(log.requests.some((request) => request.z === 14)).toBe(true);
  });

  test("a view with none of the category says so without claiming there are none nearby", async ({ page, context }) => {
    await serve(context);
    await servePoi(context, { places: false });
    await page.goto(`/${ORIGIN_HASH}`);
    await ready(page);
    await openPanel(page);
    await chip(page, "卫生间").click();
    await expect(status(page)).toHaveAttribute("data-state", "empty");
    await expect(status(page)).toContainText("当前视野内没有找到卫生间");
    await expect(status(page)).toContainText("不表示附近真的没有");
    // The standing caveat is always there.
    await expect(page.getByText("不代表完整覆盖")).toBeVisible();
    // A tap on the empty map is an ordinary pin, not a place.
    await tapAt(page, 95, 40);
    await expect(page.getByTestId("picked-coords")).toBeVisible();
    await expect(page.getByTestId("picked-poi")).toHaveCount(0);
  });

  test("tapping a marker names the place and its kind, and puts the pin on it", async ({ page, context }) => {
    await serve(context);
    await servePoi(context);
    await page.goto(`/${ORIGIN_HASH}`);
    await ready(page);
    await openPanel(page);
    await chip(page, "餐厅").click();
    await expect(status(page)).toHaveText(countText(expectedCount("restaurant", viewport(page)), "餐厅"));
    await tapAt(page, 95, 40);
    const place = page.getByTestId("picked-poi");
    await expect(place).toBeVisible();
    await expect(place).toContainText("餐厅");
    await expect(place).toContainText("中心餐厅");
    await expect(place).toContainText("当地名称：Center Diner");
    await expect(place).toContainText("数据来自 OpenStreetMap");
    // The pin is on the place: the address names it, and a link to it restores the pin.
    const pin = await page.evaluate(() => location.hash.split("&pin=")[1]);
    expect(pin).toBeTruthy();
    const [lat, lng] = pin!.split("/").map(Number);
    const center = tileCenter(ORIGIN);
    expect(lng).toBeGreaterThan(center.lng);
    expect(lat).toBeLessThan(center.lat);
    await expect(page.getByTestId("picked-coords")).toBeVisible();
    // Another tap elsewhere is an ordinary pin again and the place is gone from the panel.
    await tapAt(page, 95, 80);
    await expect(page.getByTestId("picked-poi")).toHaveCount(0);
  });

  test("a place with no name in the data is shown as unnamed, with its kind", async ({ page, context }) => {
    await serve(context);
    await servePoi(context);
    await page.goto(`/${ORIGIN_HASH}`);
    await ready(page);
    await openPanel(page);
    await chip(page, "卫生间").click();
    await expect(status(page)).toHaveText(countText(expectedCount("toilets", viewport(page)), "卫生间"));
    await tapAt(page, 95, 120);
    const place = page.getByTestId("picked-poi");
    await expect(place).toContainText("公共卫生间");
    await expect(place).toContainText("未命名");
    await expect(place).toContainText("数据里没有这个地点的名称");
  });

  test("the markers stay through a theme change, in both directions", async ({ page, context }) => {
    await serve(context);
    await servePoi(context);
    await page.goto(`/${ORIGIN_HASH}`);
    await ready(page);
    await openPanel(page);
    await chip(page, "酒店").click();
    const expected = expectedCount("hotel", viewport(page));
    await expect(status(page)).toHaveText(countText(expected, "酒店"));
    for (const theme of ["游戏地图", "标准地图"]) {
      await page.getByRole("button", { name: theme }).click();
      await ready(page);
      await expect(page.getByRole("button", { name: theme })).toHaveAttribute("aria-pressed", "true");
      await expect(status(page)).toHaveText(countText(expected, "酒店"));
      await expect(chip(page, "酒店")).toHaveAttribute("aria-pressed", "true");
    }
    // And a marker is still a place after the style was replaced twice.
    await chip(page, "餐厅").click();
    await expect(status(page)).toHaveText(countText(expectedCount("restaurant", viewport(page)), "餐厅"));
    await tapAt(page, 95, 40);
    await expect(page.getByTestId("picked-poi")).toContainText("中心餐厅");
  });

  test("choosing the same category again, or closing the panel, takes the markers off the map and leaves nothing to tap", async ({ page, context }) => {
    await serve(context);
    await servePoi(context);
    await page.goto(`/${ORIGIN_HASH}`);
    await ready(page);
    const bare = await swatch(page);
    await openPanel(page);
    await chip(page, "餐厅").click();
    await expect(status(page)).toHaveText(countText(expectedCount("restaurant", viewport(page)), "餐厅"));
    await expect.poll(async () => (await swatch(page)).equals(bare)).toBe(false);

    // Same button again: no category, no markers.
    await chip(page, "餐厅").click();
    await expect(chip(page, "餐厅")).toHaveAttribute("aria-pressed", "false");
    await expect(status(page)).toContainText("选择一个类别");
    await expect.poll(async () => (await swatch(page)).equals(bare)).toBe(true);

    // The close button does the same, and gives the focus back to the button that opened the panel.
    await chip(page, "便利店").click();
    await chip(page, "餐厅").click();
    await expect.poll(async () => (await swatch(page)).equals(bare)).toBe(false);
    await page.getByRole("button", { name: "关闭探索周边" }).click();
    await expect(page.getByRole("region", { name: "探索周边" })).toHaveCount(0);
    await expect(page.getByRole("button", { name: "探索周边", exact: true })).toBeFocused();
    await expect.poll(async () => (await swatch(page)).equals(bare)).toBe(true);
    // Where a marker was, a tap is now an ordinary pin.
    await tapAt(page, 95, 40);
    await expect(page.getByTestId("picked-coords")).toBeVisible();
    await expect(page.getByTestId("picked-poi")).toHaveCount(0);

    // Reopening starts from no category.
    await openPanel(page);
    await expect(status(page)).toContainText("选择一个类别");
    await expect(chip(page, "餐厅")).toHaveAttribute("aria-pressed", "false");
  });

  test("moving the map re-reads the view: the count follows what is on screen", async ({ page, context }) => {
    await serve(context);
    await servePoi(context);
    await page.goto(`/${ORIGIN_HASH}`);
    await ready(page);
    await openPanel(page);
    await chip(page, "餐厅").click();
    const here = expectedCount("restaurant", viewport(page));
    await expect(status(page)).toHaveText(countText(here, "餐厅"));
    // Jump a tile away, to a view whose count differs (the origin tile has places the others do not): the count is that of the new view.
    const shift = [
      { x: 1, y: 0 },
      { x: 0, y: 1 },
      { x: -1, y: 0 },
      { x: 0, y: -1 },
    ].find((candidate) => expectedCount("restaurant", viewport(page), candidate) !== here)!;
    expect(shift).toBeTruthy();
    const there = expectedCount("restaurant", viewport(page), shift);
    const moved = tileCenter({ x: ORIGIN.x + shift.x, y: ORIGIN.y + shift.y });
    await page.evaluate((hash) => (location.hash = hash), `#map=14.00/${moved.lat.toFixed(5)}/${moved.lng.toFixed(5)}`);
    await expect(status(page)).toHaveText(countText(there, "餐厅"));
    // Zoomed out past the data's zoom, the markers are withdrawn and the page says so.
    await page.evaluate(() => (location.hash = "#map=12.00/31.00/121.00"));
    await expect(status(page)).toHaveAttribute("data-state", "far");
    await expect(status(page)).not.toContainText("个餐厅");
  });

  test("a map whose tiles all fail never claims a count", async ({ page, context }) => {
    await serve(context);
    await servePoi(context, { failTiles: true });
    await page.goto(`/${ORIGIN_HASH}`);
    await expect(page.locator(".maplibregl-canvas")).toBeVisible();
    await openPanel(page);
    await chip(page, "餐厅").click();
    await expect(status(page)).not.toHaveAttribute("data-state", "found");
    await expect(status(page)).not.toContainText("当前视野内有");
  });

  test("the panel, its buttons and the other panels fit the screen without covering each other", async ({ page, context }) => {
    await serve(context);
    await servePoi(context);
    await page.goto(`/${ORIGIN_HASH}`);
    await ready(page);
    await openPanel(page);
    await chip(page, "咖啡").click();
    await expect(status(page)).toHaveText(countText(expectedCount("cafe", viewport(page)), "咖啡馆"));
    expect(await page.evaluate(() => document.documentElement.scrollWidth <= window.innerWidth)).toBe(true);
    const panel = (await page.getByRole("region", { name: "探索周边" }).boundingBox())!;
    const { width, height } = viewport(page);
    expect(panel.x).toBeGreaterThanOrEqual(0);
    expect(panel.x + panel.width).toBeLessThanOrEqual(width);
    expect(panel.y + panel.height).toBeLessThanOrEqual(height);
    // It leaves the column of map buttons (the locate button above all) on the right free.
    const locate = (await page.getByRole("button", { name: /当前位置/ }).boundingBox())!;
    expect(panel.x + panel.width).toBeLessThanOrEqual(locate.x + 0.5);
    // Every category button is a comfortable touch target.
    for (const category of CATEGORIES) {
      const box = (await chip(page, category.label).boundingBox())!;
      expect(box.height, category.label).toBeGreaterThanOrEqual(44);
      expect(box.x + box.width).toBeLessThanOrEqual(panel.x + panel.width);
    }
    // The place panel sits below it without touching it.
    await chip(page, "餐厅").click();
    await tapAt(page, 95, 40);
    const picked = (await page.getByRole("region", { name: "所选位置" }).boundingBox())!;
    expect(picked.y).toBeGreaterThanOrEqual(panel.y + panel.height);
  });
});

type Box = { x: number; y: number; width: number; height: number };
/** Boxes that overlap by more than a pixel: edges that meet (the panel ends where the locate button starts) are not covering. */
const overlaps = (a: Box, b: Box) => a.x < b.x + b.width - 1 && b.x < a.x + a.width - 1 && a.y < b.y + b.height - 1 && b.y < a.y + a.height - 1;

test.describe("with measuring and favourites", () => {
  test("while measuring, a tap on a marker is a measuring point, not a place; afterwards the marker is a place again", async ({ page, context }) => {
    await serve(context);
    await servePoi(context);
    await page.goto(`/${ORIGIN_HASH}`);
    await ready(page);
    await openPanel(page);
    await chip(page, "餐厅").click();
    await expect(status(page)).toHaveText(countText(expectedCount("restaurant", viewport(page)), "餐厅"));
    await page.getByRole("button", { name: "测距", exact: true }).click();
    const panel = page.getByRole("region", { name: "测距", exact: true });
    await expect(panel).toBeVisible();
    const hashBefore = await page.evaluate(() => location.hash);
    await tapAt(page, 95, 40);
    await expect(page.getByTestId("measure-total")).toContainText("已选 1 个点");
    // Two touch taps in quick succession are a double tap (a zoom); a person measuring pauses between points.
    await page.waitForTimeout(700);
    await tapAt(page, 95, 80);
    await expect(page.getByTestId("measure-total")).toContainText("已选 2 个点");
    await expect(page.getByTestId("picked-poi")).toHaveCount(0);
    await expect(page.getByRole("region", { name: "所选位置" })).toHaveCount(0);
    expect(await page.evaluate(() => location.hash)).toBe(hashBefore);
    // The explorer's own state is untouched by measuring.
    await expect(status(page)).toHaveText(countText(expectedCount("restaurant", viewport(page)), "餐厅"));
    await page.getByRole("button", { name: "退出测距" }).click();
    await tapAt(page, 95, 40);
    await expect(page.getByTestId("picked-poi")).toContainText("中心餐厅");
  });

  test("the explorer's panel, the measuring panel, the favourites panel and the button column never cover each other", async ({ page, context }) => {
    await serve(context);
    await servePoi(context);
    await page.goto(`/${ORIGIN_HASH}`);
    await ready(page);
    await openPanel(page);
    await chip(page, "咖啡").click();
    await expect(status(page)).toHaveText(countText(expectedCount("cafe", viewport(page)), "咖啡馆"));
    const poiPanel = async () => (await page.getByRole("region", { name: "探索周边" }).boundingBox())!;
    const buttons = async () => {
      const boxes: Box[] = [];
      for (const button of await page.locator(".controls").getByRole("button").all()) boxes.push((await button.boundingBox())!);
      return boxes;
    };
    const { height } = viewport(page);
    // Every button of the right-hand column is on screen and clear of the explorer panel and of the others.
    const column = await buttons();
    expect(column.length).toBeGreaterThanOrEqual(8);
    for (const box of column) expect(box.y + box.height).toBeLessThanOrEqual(height);
    for (let i = 0; i < column.length; i++) {
      expect(overlaps(column[i]!, await poiPanel()), `button ${i} against the explorer`).toBe(false);
      for (let j = i + 1; j < column.length; j++) expect(overlaps(column[i]!, column[j]!), `buttons ${i} and ${j}`).toBe(false);
    }
    // Measuring: its panel is clear of the explorer and of the column.
    await page.getByRole("button", { name: "测距", exact: true }).click();
    const measure = (await page.getByRole("region", { name: "测距", exact: true }).boundingBox())!;
    expect(overlaps(measure, await poiPanel())).toBe(false);
    for (const box of await buttons()) expect(overlaps(measure, box)).toBe(false);
    await page.getByRole("button", { name: "退出测距" }).click();
    // Favourites: the list is clear of the explorer and of the column.
    await page.getByRole("button", { name: "收藏夹", exact: true }).click();
    const favourites = (await page.getByRole("region", { name: "收藏的地点" }).boundingBox())!;
    expect(overlaps(favourites, await poiPanel())).toBe(false);
    for (const box of await buttons()) expect(overlaps(favourites, box)).toBe(false);
    expect(await page.evaluate(() => document.documentElement.scrollWidth <= window.innerWidth)).toBe(true);
  });
});
