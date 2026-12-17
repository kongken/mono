import { expect, test, type Page, type TestInfo } from "@playwright/test";
import { areaOf, cameraOf, expectAttribution, finishMatch, isMobile, openReady, press, scoreOf, startMatch } from "./helpers.ts";

const SHANGHAI = { id: "shanghai-bund", pois: 20, hub: "hub-peoples-square", aiHub: "hub-yuyuan", gone: "hub-huangsha" };
const GUANGZHOU = { id: "guangzhou-liwan", pois: 19, hub: "hub-huangsha", aiHub: "hub-hualin", gone: "hub-peoples-square" };
type Area = typeof SHANGHAI;

/** Pick a map on the panel that is showing and wait until the page is on it with a board ready to start. */
async function pick(page: Page, info: TestInfo, area: Area) {
  await press(page.getByTestId(`map-${area.id}`), info);
  await expect.poll(() => areaOf(page)).toBe(area.id);
  await expect(page.getByTestId("map")).toHaveAttribute("data-ready", "true");
  await expect(page.getByTestId("panel-start")).toBeVisible();
}

test("Shanghai is the default map and the picker offers both", async ({ page, context }) => {
  await openReady(page, context);
  expect(await areaOf(page)).toBe(SHANGHAI.id);
  const picker = page.getByTestId("map-picker");
  await expect(picker).toBeVisible();
  await expect(picker.getByRole("radio")).toHaveCount(2);
  await expect(page.getByTestId(`map-${SHANGHAI.id}`)).toHaveAttribute("aria-checked", "true");
  await expect(page.getByTestId(`map-${GUANGZHOU.id}`)).toHaveAttribute("aria-checked", "false");
  await expect(page.locator(".app")).toHaveAttribute("data-area", SHANGHAI.id);
  await expect(page.getByTestId("start-lead")).toContainText("外滩");
  await expect(page.locator(".poi")).toHaveCount(SHANGHAI.pois);
  expect(new URL(page.url()).searchParams.has("map")).toBe(false);
});

test("?map= opens the other map; an unknown id falls back to Shanghai", async ({ page, context }) => {
  await openReady(page, context, "seed=7&map=guangzhou-liwan");
  expect(await areaOf(page)).toBe(GUANGZHOU.id);
  await expect(page.locator(".poi")).toHaveCount(GUANGZHOU.pois);
  await expect(page.getByTestId("start-lead")).toContainText("荔湾");
  await expect(page.getByTestId(`map-${GUANGZHOU.id}`)).toHaveAttribute("aria-checked", "true");
  await expectAttribution(page);
  const other = await context.newPage();
  await other.goto("/?debug=1&seed=7&map=nowhere");
  await expect(other.getByTestId("map")).toHaveAttribute("data-ready", "true");
  expect(await areaOf(other)).toBe(SHANGHAI.id);
  await other.close();
});

test("switching maps shows the other city: board, camera, rules text and the address", async ({ page, context }, info) => {
  await openReady(page, context);
  const shanghai = await cameraOf(page);
  // Move the camera somewhere else first: it must not travel with the player to the other map.
  await page.evaluate(() => {
    const hook = (window as unknown as { __pulsegrid: { map: { jumpTo(o: { center: [number, number]; zoom: number }): void } } }).__pulsegrid;
    hook.map.jumpTo({ center: [121.5, 31.2], zoom: 16.5 });
  });
  await pick(page, info, GUANGZHOU);
  const gz = await cameraOf(page);
  expect(gz.bbox).not.toEqual(shanghai.bbox);
  expect(gz.lng).toBeGreaterThan(gz.bbox.west);
  expect(gz.lng).toBeLessThan(gz.bbox.east);
  expect(gz.lat).toBeGreaterThan(gz.bbox.south);
  expect(gz.lat).toBeLessThan(gz.bbox.north);
  expect(gz.pois).toContain(GUANGZHOU.hub);
  expect(gz.pois).not.toContain(SHANGHAI.hub);
  // The camera is exactly where a page that was opened on this map puts it.
  const fresh = await context.newPage();
  await fresh.goto("/?debug=1&seed=7&map=guangzhou-liwan");
  await expect(fresh.getByTestId("map")).toHaveAttribute("data-ready", "true");
  const reference = await cameraOf(fresh);
  await fresh.close();
  expect(gz.lng).toBeCloseTo(reference.lng, 5);
  expect(gz.lat).toBeCloseTo(reference.lat, 5);
  expect(gz.zoom).toBeCloseTo(reference.zoom, 5);
  await expect(page.locator(".poi")).toHaveCount(GUANGZHOU.pois);
  await expect(page.getByTestId(`poi-${SHANGHAI.hub}`)).toHaveCount(0);
  await expect(page.getByTestId(`poi-${GUANGZHOU.hub}`)).toHaveAttribute("data-owner", "neutral");
  await expect(page.locator(".app")).toHaveAttribute("data-area", GUANGZHOU.id);
  await expect(page.getByTestId("start-lead")).toContainText("荔湾");
  await expect(page.getByTestId("panel-start")).toContainText("荔湾水系桥梁");
  expect(new URL(page.url()).searchParams.get("map")).toBe(GUANGZHOU.id);
  // And back: the address drops the parameter, the board is Shanghai's again.
  await pick(page, info, SHANGHAI);
  expect(new URL(page.url()).searchParams.has("map")).toBe(false);
  await expect(page.locator(".poi")).toHaveCount(SHANGHAI.pois);
  await expect(page.getByTestId("panel-start")).toContainText("苏州河桥梁");
  await expect(page.getByTestId("map")).toHaveAttribute("data-ready", "true");
  expect((await cameraOf(page)).bbox).toEqual(shanghai.bbox);
});

test("the picker is not offered while a match runs or is paused", async ({ page, context }, info) => {
  await openReady(page, context, "seed=7&speed=4");
  await startMatch(page, info);
  await expect(page.getByTestId("map-picker")).toHaveCount(0);
  await press(page.getByTestId("pause"), info);
  await expect(page.getByTestId("panel-paused")).toBeVisible();
  await expect(page.getByTestId("map-picker")).toHaveCount(0);
});

for (const [first, second] of [
  [SHANGHAI, GUANGZHOU],
  [GUANGZHOU, SHANGHAI],
] as const) {
  test(`${first.id} then ${second.id}: a whole match on each, restart, and nothing carried over`, async ({ page, context }, info) => {
    await openReady(page, context, `seed=7&map=${first.id}`);
    for (const [turn, area] of [first, second, first].entries()) {
      if (turn > 0) await pick(page, info, area);
      // A fresh board: nothing owned, no score, a full clock, no orders, the four units on this map's starts.
      await expect(page.getByTestId("clock")).toHaveText("5:00");
      await expect(page.getByTestId("total-player")).toHaveText("0");
      await expect(page.getByTestId("total-ai")).toHaveText("0");
      await expect(page.locator(".poi")).toHaveCount(area.pois);
      await expect(page.locator('.poi:not([data-owner="neutral"])')).toHaveCount(0);
      await expect(page.locator(".unit")).toHaveCount(4);
      expect(await page.evaluate(() => document.querySelectorAll('[data-testid="order"]').length)).toBe(0);
      await startMatch(page, info);
      await expect(page.getByTestId(`poi-${area.hub}`)).toHaveAttribute("data-owner", "player", { timeout: 30000 });
      await expect(page.getByTestId(`poi-${area.aiHub}`)).toHaveAttribute("data-owner", "ai", { timeout: 30000 });
      await expect(page.getByTestId(`poi-${area.gone}`)).toHaveCount(0);
      // Play a while on this map, then restart in the middle: back to the start panel, the same map.
      if (turn === 0) {
        await expect.poll(() => scoreOf(page, "player"), { timeout: 30000 }).toBeGreaterThan(0);
        await press(page.getByTestId("restart"), info);
        await expect(page.getByTestId("panel-start")).toBeVisible();
        expect(await areaOf(page)).toBe(area.id);
        await expect(page.getByTestId("total-player")).toHaveText("0");
        await expect(page.getByTestId(`poi-${area.hub}`)).toHaveAttribute("data-owner", "neutral");
        await startMatch(page, info);
      }
      // The full five minutes.
      await finishMatch(page);
      await expect(page.getByTestId("clock")).toHaveText("0:00");
      const total = await scoreOf(page, "player");
      expect(total).toBeGreaterThan(0);
      await expect(page.getByTestId("end-total-player")).toHaveText(String(total));
      expect(await scoreOf(page, "ai")).toBeGreaterThan(0);
      await expect(page.getByTestId("end-headline")).toHaveText(/你赢了|对手获胜|平局/);
      await expectAttribution(page);
      expect(await areaOf(page)).toBe(area.id);
      // "再来一局" stays on this map with a clean slate.
      if (turn === 1) {
        await press(page.getByTestId("again"), info);
        await expect(page.getByTestId("panel-end")).toHaveCount(0);
        await expect(page.getByTestId("total-player")).toHaveText("0");
        expect(await areaOf(page)).toBe(area.id);
        await expect(page.getByTestId("clock")).not.toHaveText("5:00");
        await finishMatch(page);
      }
    }
    // The last map was picked on the end panel and played to the end; the picker is still there to go on.
    await expect(page.getByTestId("map-picker")).toBeVisible();
    if (isMobile(info)) await expect(page.getByTestId(`map-${second.id}`)).toBeVisible();
  });
}
