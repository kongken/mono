import { expect, test } from "@playwright/test";
import { open } from "./support";

// The build without VITE_FLIGHT_DIRECTORY (the default, and the one that ships): the page is exactly what it was
// before the global airport directory existed. No tab, no request for it, a directory address reads as the airport
// home, and the directory's components, client and wording are not in the built files.

test("there is no directory entry and no directory request", async ({ page }) => {
  const session = await open(page, "/");
  await expect(page.getByTestId("airport-card")).toHaveCount(6);
  await expect(page.getByTestId("nav-directory")).toHaveCount(0);
  await expect(page.getByRole("navigation", { name: "查询类型" })).not.toContainText("全部机场");
  expect((await session.calls()).filter((c) => /Directory/.test(c))).toEqual([]);
});

test("a directory address opens the airport home, as it always did", async ({ page }) => {
  const session = await open(page, "/?view=directory&scope=all");
  await expect(page.getByTestId("airport-card")).toHaveCount(6);
  await expect(page.getByTestId("nav-airports")).toHaveAttribute("aria-current", "page");
  await page.goto("/?dir=3");
  await expect(page.getByTestId("airport-card")).toHaveCount(6);
  expect((await session.calls()).filter((c) => /Directory/.test(c))).toEqual([]);
});

test("the built files hold none of the directory's components, client or wording", async ({ request }) => {
  const html = await (await request.get("/")).text();
  const assets = [...html.matchAll(/(?:src|href)="(\/assets\/[^"]+)"/g)].map((m) => m[1]!);
  expect(assets.length).toBeGreaterThan(0);
  for (const asset of assets.filter((a) => a.endsWith(".js"))) {
    const body = await (await request.get(asset)).text();
    expect(body, asset).not.toMatch(/AirportDirectoryService|SearchDirectoryAirports|directory-card|全部机场|全部类型|Synthetic Gamma Closed|synthetic-snapshot/);
  }
});
