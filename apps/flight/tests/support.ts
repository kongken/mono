import { expect, type Page } from "@playwright/test";

/** What the synthetic service (src/test-support/synthetic-query.ts) can be told to do before the page loads. */
export interface Fake {
  failNext?: number;
  down?: boolean;
  delayMs?: number;
  maxResults?: number;
  withoutSource?: boolean;
  /** Also serve MFM, PEK, PKX, PVG, SHA, NRT, HND, ICN, GMP (the same-city / regional groups). */
  moreAirports?: boolean;
  /** IATA codes whose latitude is answered out of range. */
  badCoordinates?: string[];
  /** IATA codes the catalogue does not hold. */
  hideCodes?: string[];
  /** GetAirport for these IATA codes fails as unavailable. */
  failCodes?: string[];
  /** Every airline call answers "not configured": the service has no airline catalogue. */
  airlinesNotConfigured?: boolean;
  /** What the global airport directory reports (only in the build with VITE_FLIGHT_DIRECTORY=1); `ready` when unset. */
  directory?: "ready" | "not_configured" | "unavailable";
  /** The next directory call that carries a page token is answered as "expired token", once. */
  directoryExpireToken?: boolean;
  /** Changes the directory's snapshot id, so page tokens issued before no longer match. */
  directorySnapshot?: string;
}

/** 2026-12-10 08:00 UTC: 16:00 in Hong Kong, 05:00 in Buenos Aires. */
export const NOW = new Date("2026-12-10T08:00:00Z");

/**
 * Opens the app with the synthetic airport service steered by `fake`, the clock held at `NOW`, and records
 * every request so a spec can show the page only ever fetched its own static files.
 */
export async function open(page: Page, path = "/", fake: Fake = {}) {
  const requests: string[] = [];
  page.on("request", (request) => requests.push(request.url()));
  await page.addInitScript((controls) => {
    window.__flightFake = { ...controls, calls: [] };
  }, fake);
  await page.clock.setFixedTime(NOW);
  await page.goto(path);
  return {
    requests,
    calls: () => page.evaluate(() => window.__flightFake?.calls ?? []),
    fake: (patch: Fake) => page.evaluate((p) => Object.assign((window.__flightFake ??= {}), p), patch),
  };
}

export async function search(page: Page, text: string) {
  await page.getByLabel("搜索机场").fill(text);
  await page.getByRole("button", { name: "查找" }).click();
}

/** No sideways scrolling at this viewport: nothing in the layout is wider than the screen. */
export async function expectNoHorizontalScroll(page: Page) {
  const overflow = await page.evaluate(() => document.documentElement.scrollWidth - window.innerWidth);
  expect(overflow).toBeLessThanOrEqual(0);
}

export async function searchAirlines(page: Page, text: string) {
  await page.getByLabel("搜索航司").fill(text);
  await page.getByRole("button", { name: "查找" }).click();
}
