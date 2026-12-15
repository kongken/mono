import { expect, test } from "@playwright/test";
import { expectNoHorizontalScroll, open } from "./support";

// The build without VITE_FLIGHT_MAP_STYLE_URL (the default, and the one that ships): the page is exactly what it
// was before the optional map existed. There is no map block, the map's code is not in the build, and the browser
// only ever asks for the page's own static files (the BFF is not used by this synthetic build).

test("an airport page has no map block and makes no request beyond its own static files", async ({ page }) => {
  const session = await open(page, "/?airport=HKG");
  await expect(page.getByTestId("airport-detail")).toBeVisible();
  await expect(page.getByTestId("fact-position")).toContainText("22.3080° 北纬");
  await expect(page.getByTestId("airport-map")).toHaveCount(0);
  await expect(page.getByLabel("地图署名")).toHaveCount(0);
  await expect(page.locator("canvas")).toHaveCount(0);
  await expectNoHorizontalScroll(page);
  await page.waitForTimeout(300);
  const origin = new URL(page.url()).origin;
  expect(session.requests.filter((url) => !url.startsWith(origin))).toEqual([]);
  // No MapLibre chunk, worker or stylesheet was fetched.
  expect(session.requests.filter((url) => /AirportMap|maplibre/i.test(url))).toEqual([]);
});

test("the built files hold no map code and no style address", async ({ request }) => {
  const html = await (await request.get("/")).text();
  const assets = [...html.matchAll(/(?:src|href)="(\/assets\/[^"]+)"/g)].map((m) => m[1]!);
  expect(assets.length).toBeGreaterThan(0);
  for (const asset of assets) {
    const body = await (await request.get(asset)).text();
    expect(body, asset).not.toMatch(/maplibre|openfreemap|openmaptiles|tiles\.example\.test/i);
  }
});
