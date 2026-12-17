import { expect, type BrowserContext, type Locator, type Page, type TestInfo } from "@playwright/test";
import { serve, type Net } from "./serve.ts";

export const isMobile = (info: TestInfo) => info.project.name === "mobile";

/**
 * A click on desktop, a tap on the phone project. `force` presses a control that says it is disabled (aria-disabled):
 * a skill that cannot be used stays pressable so the player is told why.
 */
export async function press(locator: Locator, info: TestInfo, force = false): Promise<void> {
  if (isMobile(info)) await locator.tap({ force });
  else await locator.click({ force });
}

/** Open the game against the local tile host and wait for the board. `query` is the page address's search string. */
export async function open(page: Page, context: BrowserContext, query = "", options: Parameters<typeof serve>[1] = {}): Promise<Net> {
  const net = await serve(context, options);
  await page.goto(`/?debug=1${query ? `&${query}` : ""}`);
  return net;
}

export async function openReady(page: Page, context: BrowserContext, query = "seed=7"): Promise<Net> {
  const net = await open(page, context, query);
  await expect(page.getByTestId("map")).toHaveAttribute("data-ready", "true");
  return net;
}

export async function startMatch(page: Page, info: TestInfo): Promise<void> {
  await press(page.getByTestId("start"), info);
  await expect(page.getByTestId("panel-start")).toHaveCount(0);
}

export type Box = { x: number; y: number; width: number; height: number };

export async function box(locator: Locator): Promise<Box> {
  const found = await locator.boundingBox();
  if (!found) throw new Error("element has no box");
  return found;
}

export const overlaps = (a: Box, b: Box, margin = 0.5) => a.x < b.x + b.width - margin && b.x < a.x + a.width - margin && a.y < b.y + b.height - margin && b.y < a.y + a.height - margin;

/** The score the HUD shows, as a number. */
export async function scoreOf(page: Page, side: "player" | "ai"): Promise<number> {
  return Number(await page.getByTestId(`total-${side}`).innerText());
}

export const ATTRIBUTION = [/OpenFreeMap/, /© OpenMapTiles/, /Data from OpenStreetMap \(ODbL\)/];

export async function expectAttribution(page: Page): Promise<void> {
  const attribution = page.getByTestId("attribution");
  await expect(attribution).toBeVisible();
  const text = (await attribution.innerText()).replace(/\s+/g, " ");
  for (const part of ATTRIBUTION) expect(text).toMatch(part);
  // Bottom left of the board, fully on screen.
  const rect = await box(attribution);
  const stage = await box(page.getByTestId("stage"));
  expect(rect.x).toBeLessThanOrEqual(stage.x + 1);
  expect(rect.y + rect.height).toBeGreaterThanOrEqual(stage.y + stage.height - 1);
  expect(rect.x + rect.width).toBeLessThanOrEqual(stage.x + stage.width + 1);
}

/** A node that is on the screen and well clear of every marker: where a click can only mean "this junction". */
export async function freeNode(page: Page): Promise<{ index: number; x: number; y: number }> {
  return page.evaluate(() => {
    const api = (window as unknown as { __pulsegrid: { graph: { nodes: { index: number }[]; poiAtNode: Map<number, number> }; nodeScreen: (i: number) => { x: number; y: number } } }).__pulsegrid;
    const map = document.querySelector('[data-testid="map"]')!.getBoundingClientRect();
    const markers = [...document.querySelectorAll(".pg-marker")].map((element) => element.getBoundingClientRect());
    const candidates = api.graph.nodes
      .map((node) => ({ index: node.index, ...api.nodeScreen(node.index) }))
      .filter((node) => node.x > 40 && node.x < map.width - 40 && node.y > 140 && node.y < map.height - 40)
      .filter((node) => !api.graph.poiAtNode.has(node.index))
      .filter((node) => markers.every((rect) => Math.hypot(rect.x + rect.width / 2 - (node.x + map.x), rect.y + rect.height / 2 - (node.y + map.y)) > 60))
      // No other node within 50 px, so the nearest-junction pick is unambiguous.
      .filter((node, _, all) => all.every((other) => other.index === node.index || Math.hypot(other.x - node.x, other.y - node.y) > 50));
    const centre = { x: map.width / 2, y: map.height / 2 };
    candidates.sort((a, b) => Math.hypot(a.x - centre.x, a.y - centre.y) - Math.hypot(b.x - centre.x, b.y - centre.y));
    return candidates[0];
  });
}

type Hook = { __pulsegrid: { area: string; game: { advance(s: number): number; state: { time: number } }; map: { getCenter(): { lng: number; lat: number }; getZoom(): number; jumpTo(o: { center: [number, number]; zoom: number }): void }; graph: { pack: { meta: { area: { bbox: { west: number; south: number; east: number; north: number } } } }; pois: { id: string }[] } } };

/** The map the page is showing, as the debug hook reports it. */
export const areaOf = (page: Page) => page.evaluate(() => (window as unknown as Hook).__pulsegrid.area);

/** Skip the running match to its last second; the page's own frame loop then ends it. */
export async function finishMatch(page: Page): Promise<void> {
  await page.evaluate(() => {
    const game = (window as unknown as Hook).__pulsegrid.game;
    for (let i = 0; i < 1190 && game.state.time < 299; i++) game.advance(0.25);
  });
  await expect(page.getByTestId("panel-end")).toBeVisible({ timeout: 30000 });
}

/** Where the camera is, and the area box of the map's road data. */
export function cameraOf(page: Page) {
  return page.evaluate(() => {
    const hook = (window as unknown as Hook).__pulsegrid;
    const centre = hook.map.getCenter();
    return { lng: centre.lng, lat: centre.lat, zoom: hook.map.getZoom(), bbox: hook.graph.pack.meta.area.bbox, pois: hook.graph.pois.map((poi) => poi.id) };
  });
}
