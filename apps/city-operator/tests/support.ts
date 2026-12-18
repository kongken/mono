import { expect, type Locator, type Page } from "@playwright/test";
import { cityEntry, loadCity } from "../src/data/cities.ts";
import { createGame } from "../src/engine/game.ts";
import type { City } from "../src/engine/types.ts";

/** A playable city by its id. */
export const cityById = (id: string): City => loadCity(cityEntry(id)!);

/** Shanghai, the default city: the one every spec of the original game plays in. */
export const city = cityById("shanghai-core");

/** The cell the specs open shops in: the district's best cell for coffee that the computer companies did not take at the start. */
export function sampleCellOf(c: City, district: string, skipTaken = true): string {
  const game = createGame(c);
  const taken = new Set(game.shops.map((s) => s.cell));
  let best = -1;
  c.cells.forEach((cell, i) => {
    if (c.districts[cell.district] !== district || (skipTaken && taken.has(i))) return;
    if (best < 0 || c.appeal.coffee[i] > c.appeal.coffee[best]) best = i;
  });
  if (best < 0) throw new Error(`no free cell in ${district}`);
  return c.cells[best].h3;
}

/** People's Square's best free cell for coffee in Shanghai. */
export const sampleCell = (district = "人民广场", skipTaken = true): string => sampleCellOf(city, district, skipTaken);

/** The page with its map drawn: the canvas is there and the "loading" notice has gone. */
export async function ready(page: Page, c: City = city) {
  await expect(page.locator(".maplibregl-canvas")).toBeVisible();
  await expect(page.getByText("地图加载中…")).toHaveCount(0);
  await expect(page.getByTestId("map")).toHaveAttribute("data-hex-count", String(c.cells.length));
}

export const noOverflow = (page: Page) => page.evaluate(() => document.documentElement.scrollWidth <= window.innerWidth && document.documentElement.scrollHeight <= window.innerHeight + 1);

/** Requests to a host other than the tile host's own style, TileJSON and tiles. */
export const strays = (net: { other: string[] }) => net.other.filter((path) => !path.startsWith("/sprites/"));

export const cash = (page: Page) => page.getByTestId("hud-cash").locator("strong");

/** The yen amount in a text such as "¥82,000" or "-¥1,200". */
export function yenIn(text: string | null): number {
  const match = /(-?)[+]?(-?)¥([\d,]+)/.exec(text ?? "");
  if (!match) throw new Error(`no amount in ${JSON.stringify(text)}`);
  return (match[1] || match[2] ? -1 : 1) * Number(match[3].replace(/,/g, ""));
}

export async function openSample(page: Page, district = "人民广场") {
  const h3 = sampleCell(district);
  await page.goto(`/#cell=${h3}`);
  await ready(page);
  await expect(page.getByTestId("drawer")).toBeVisible();
  return h3;
}

export async function box(locator: Locator) {
  const b = await locator.boundingBox();
  if (!b) throw new Error("not visible");
  return b;
}

export function intersects(a: { x: number; y: number; width: number; height: number }, b: { x: number; y: number; width: number; height: number }) {
  return a.x < b.x + b.width && b.x < a.x + a.width && a.y < b.y + b.height && b.y < a.y + a.height;
}
