import { expect, test } from "@playwright/test";
import { setup } from "./support";

// The build without VITE_METRO_MAP_STYLE_URL (the default): the city page is what it was before the optional map
// existed, even for a city with a position, and the map's code is not in the build.

test("a city page has only the schematic map and asks no other host", async ({ page }) => {
  const requests: string[] = [];
  page.on("request", (r) => requests.push(r.url()));
  const { fake } = await setup(page);
  Object.assign(fake.state.cities[0]!, { mapSvgUrl: "https://img.example.test/sh.svg", latitudeDeg: 31.2304, longitudeDeg: 121.4737 });
  await page.route("https://img.example.test/**", (r) => r.fulfill({ contentType: "image/svg+xml", body: '<svg xmlns="http://www.w3.org/2000/svg" width="40" height="20"/>' }));
  await page.goto("/cities/shanghai");
  await expect(page.getByRole("img", { name: "上海线路图" })).toBeVisible();
  await expect(page.getByRole("tablist")).toHaveCount(0);
  await expect(page.getByTestId("city-map")).toHaveCount(0);
  await page.waitForTimeout(300);
  const own = new URL(page.url()).origin;
  expect(requests.filter((u) => !u.startsWith(own) && !u.startsWith("https://img.example.test/"))).toEqual([]);
});

test("a rider's records are the list alone, with no tab for a map", async ({ page }) => {
  const { fake, account } = await setup(page, { signedIn: true });
  fake.state.ridesBy.set(account.id, new Map([["sh-1", 2019]]));
  Object.assign(fake.state.cities[0]!, { latitudeDeg: 31.2304, longitudeDeg: 121.4737 });
  await page.goto("/me");
  await expect(page.getByRole("region", { name: "上海" })).toContainText("2019 年");
  await expect(page.getByRole("tablist")).toHaveCount(0);
  await expect(page.getByTestId("footprint-map")).toHaveCount(0);
});

test("the built files hold no map code and no style address", async ({ request }) => {
  const html = await (await request.get("/")).text();
  const assets = [...html.matchAll(/(?:src|href)="(\/assets\/[^"]+)"/g)].map((m) => m[1]!);
  expect(assets.length).toBeGreaterThan(0);
  for (const asset of assets) expect(await (await request.get(asset)).text(), asset).not.toMatch(/maplibre|openfreemap|openmaptiles|tiles\.example\.test/i);
});

// The build also carries no geographic package address (VITE_METRO_GEOJSON_BASE_URL), so there is no host it could
// ask for a manifest even if the map code were there. The overlay's address lives in the map chunk, which this build
// does not have; this asserts the fact rather than the mechanism.
test("a build without a package address holds no package address", async ({ request }) => {
  const html = await (await request.get("/")).text();
  const assets = [...html.matchAll(/(?:src|href)="(\/assets\/[^"]+)"/g)].map((m) => m[1]!);
  for (const asset of assets) {
    const body = await (await request.get(asset)).text();
    expect(body, asset).not.toMatch(/geo\.example\.test|manifest\.json|metro-osm-geo/i);
  }
});
