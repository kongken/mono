import { expect, test, type Page } from "@playwright/test";
import { expectNoHorizontalScroll, open } from "./support";

// Same-city / regional alternative airports on the airport page (KON-254, A3 first stage): a hand-kept group
// (src/lib/peer-airports.ts) filtered to what the catalogue holds, with straight-line distances. It is text and
// links only, so it runs in the build without a map. The synthetic service has six airports; `moreAirports` adds the
// other group members so every group can be seen. The data is synthetic: only the rules are under test.

const peerCodes = (page: Page) => page.getByTestId("peer-card").evaluateAll((cards) => cards.map((c) => c.getAttribute("data-peer-iata")));
const detail = (page: Page, iata: string) => expect(page.getByTestId("airport-detail")).toHaveAttribute("data-iata", iata);

test.describe("groups", () => {
  test("HKG with the six-airport catalogue shows only the members it holds, nearest first, and does not invent MFM", async ({ page }) => {
    const session = await open(page, "/?airport=HKG");
    await detail(page, "HKG");
    const block = page.getByTestId("peer-airports");
    await expect(block).toContainText("同城 / 区域机场");
    await expect(page.getByTestId("peer-group-name")).toHaveText("粤港澳大湾区");
    await expect(page.getByTestId("peer-card")).toHaveCount(2);
    expect(await peerCodes(page)).toEqual(["SZX", "CAN"]);
    // Straight-line (haversine) distances from the catalogue coordinates.
    await expect(page.getByTestId("peer-card").nth(0).getByTestId("peer-distance")).toHaveAttribute("data-km", "38.5");
    await expect(page.getByTestId("peer-card").nth(0)).toContainText("直线距离 38 km");
    await expect(page.getByTestId("peer-card").nth(1)).toContainText("直线距离 136 km");
    // The catalogue lacks MFM: it is neither listed nor named, and the note says something is not shown.
    await expect(block).not.toContainText("MFM");
    await expect(block).not.toContainText("Macau");
    await expect(page.getByTestId("peer-note")).toContainText("另有 1 个机场不在当前目录");
    // Each member was asked for with its own exact lookup.
    expect(await session.calls()).toEqual(["GetAirport:HKG", "GetAirport:SZX", "GetAirport:CAN", "GetAirport:MFM"]);
    await expectNoHorizontalScroll(page);
  });

  test("HKG with the full group lists MFM, SZX and CAN by distance and states what the distance is not", async ({ page }) => {
    await open(page, "/?airport=HKG", { moreAirports: true });
    await expect(page.getByTestId("peer-card")).toHaveCount(3);
    expect(await peerCodes(page)).toEqual(["MFM", "SZX", "CAN"]);
    await expect(page.getByTestId("peer-card").nth(0).getByTestId("peer-distance")).toHaveAttribute("data-km", "38.0");
    const note = page.getByTestId("peer-note");
    await expect(note).toContainText("直线距离（非路程或行程时间）");
    await expect(note).toContainText("不代表存在直飞航线、可免费改签，也不代表地面交通实时可用");
    await expect(note).toContainText("最近核对于 2026-12-14");
    await expect(note).not.toContainText("不在当前目录");
    await expectNoHorizontalScroll(page);
  });

  for (const [from, others, group] of [
    ["PEK", ["PKX"], "北京"],
    ["PKX", ["PEK"], "北京"],
    ["PVG", ["SHA"], "上海"],
    ["SHA", ["PVG"], "上海"],
    ["NRT", ["HND"], "东京"],
    ["HND", ["NRT"], "东京"],
    ["ICN", ["GMP"], "首尔"],
    ["GMP", ["ICN"], "首尔"],
    ["MFM", ["HKG", "SZX", "CAN"], "粤港澳大湾区"],
    ["CAN", ["SZX", "HKG", "MFM"], "粤港澳大湾区"],
  ] as const) {
    test(`${from} lists ${others.join(", ")} (${group})`, async ({ page }) => {
      await open(page, `/?airport=${from}`, { moreAirports: true });
      await detail(page, from);
      await expect(page.getByTestId("peer-group-name")).toHaveText(group);
      await expect(page.getByTestId("peer-card").first()).toBeVisible();
      expect(await peerCodes(page)).toEqual([...others]);
      await expectNoHorizontalScroll(page);
    });
  }

  test("an ICAO address resolves to the IATA airport and then its group", async ({ page }) => {
    await open(page, "/?airport=VHHH", { moreAirports: true });
    await detail(page, "HKG");
    expect(await peerCodes(page)).toEqual(["MFM", "SZX", "CAN"]);
  });

  test("a group whose other members are all missing from the catalogue says so instead of listing anything", async ({ page }) => {
    await open(page, "/?airport=PEK", { moreAirports: true, hideCodes: ["PKX"] });
    await detail(page, "PEK");
    await expect(page.getByTestId("peer-empty")).toContainText("都不在这个目录里");
    await expect(page.getByTestId("peer-card")).toHaveCount(0);
    await expect(page.getByTestId("peer-airports")).not.toContainText("PKX");
    await expectNoHorizontalScroll(page);
  });
});

test.describe("airports without a group", () => {
  for (const iata of ["SIN", "TPE", "ZZA"]) {
    test(`${iata} has no group: an honest note, no candidates and no extra lookups`, async ({ page }) => {
      const session = await open(page, `/?airport=${iata}`);
      await detail(page, iata);
      await expect(page.getByTestId("peer-none")).toContainText("没有为这个机场维护同城 / 区域机场的分组");
      await expect(page.getByTestId("peer-none")).toContainText("不代表附近没有其他机场");
      await expect(page.getByTestId("peer-card")).toHaveCount(0);
      expect(await session.calls()).toEqual([`GetAirport:${iata}`]);
      await expectNoHorizontalScroll(page);
    });
  }
});

test.describe("positions that cannot be used", () => {
  test("a peer with an out-of-range position is listed without a distance, after the others", async ({ page }) => {
    await open(page, "/?airport=HKG", { moreAirports: true, badCoordinates: ["MFM"] });
    await expect(page.getByTestId("peer-card")).toHaveCount(3);
    expect(await peerCodes(page)).toEqual(["SZX", "CAN", "MFM"]);
    await expect(page.getByTestId("peer-card").nth(2).getByTestId("peer-distance")).toHaveAttribute("data-km", "unknown");
    await expect(page.getByTestId("peer-card").nth(2)).toContainText("直线距离未知");
    await expect(page.getByTestId("peer-card").nth(0)).toContainText("直线距离 38 km");
    await expectNoHorizontalScroll(page);
  });

  test("when the airport's own position is unusable no distance is claimed, and the list is still in a fixed order", async ({ page }) => {
    await open(page, "/?airport=HKG", { moreAirports: true, badCoordinates: ["HKG"] });
    await expect(page.getByTestId("peer-card")).toHaveCount(3);
    expect(await peerCodes(page)).toEqual(["CAN", "MFM", "SZX"]);
    await expect(page.getByTestId("peer-distance")).toHaveText([/直线距离未知/, /直线距离未知/, /直线距离未知/]);
    await expectNoHorizontalScroll(page);
  });
});

test.describe("navigation", () => {
  test("a candidate opens its own page, and Back returns to the airport it was opened from", async ({ page }) => {
    await open(page, "/?airport=HKG", { moreAirports: true });
    await expect(page.getByTestId("peer-card")).toHaveCount(3);
    const card = page.locator('[data-peer-iata="SZX"]');
    await expect(card).toHaveAttribute("href", /\?airport=SZX$/);
    await card.click();
    await expect(page).toHaveURL(/\?airport=SZX$/);
    await detail(page, "SZX");
    // SZX's own group: HKG is a candidate now (nearest first: HKG, MFM, CAN).
    await expect(page.getByTestId("peer-card")).toHaveCount(3);
    expect(await peerCodes(page)).toEqual(["HKG", "MFM", "CAN"]);

    await page.goBack();
    await expect(page).toHaveURL(/\?airport=HKG$/);
    await detail(page, "HKG");
    await expect(page.getByTestId("peer-card")).toHaveCount(3);
    await page.goForward();
    await detail(page, "SZX");
  });

  test("from a search result: candidate, Back, Back leads through the airport to the list", async ({ page }) => {
    await open(page, "/?q=Synthetic", { directory: "not_configured" });
    await page.locator('[data-iata="HKG"]').click();
    await detail(page, "HKG");
    await expect(page.getByTestId("peer-card").first()).toBeVisible();
    await page.locator('[data-peer-iata="SZX"]').click();
    await detail(page, "SZX");
    await page.goBack();
    await detail(page, "HKG");
    await page.goBack();
    await expect(page).toHaveURL(/\?q=Synthetic$/);
    await expect(page.getByTestId("airport-card").first()).toBeVisible();
  });

  test("the back button on a candidate page opens the browse list rather than leaving the app", async ({ page }) => {
    await open(page, "/?airport=HKG", { directory: "not_configured" });
    await page.locator('[data-peer-iata="SZX"]').click();
    await detail(page, "SZX");
    await page.getByRole("button", { name: "返回搜索" }).click();
    await expect(page.getByTestId("airport-card")).toHaveCount(6);
    await expect(page).not.toHaveURL(/airport=/);
  });

  test("a candidate link keeps the browser's own behaviour for a modified click", async ({ page }) => {
    await open(page, "/?airport=HKG");
    await expect(page.getByTestId("peer-card")).toHaveCount(2);
    // Ctrl/Meta-click must not be turned into an in-app navigation of this tab.
    await page.locator('[data-peer-iata="SZX"]').click({ modifiers: ["ControlOrMeta"] });
    await expect(page).toHaveURL(/\?airport=HKG$/);
  });
});

test.describe("service states", () => {
  test("a peer that cannot be read shows a retry, not 'no other airports', and the airport details stay", async ({ page }) => {
    const session = await open(page, "/?airport=HKG", { moreAirports: true, failCodes: ["CAN"] });
    await detail(page, "HKG");
    const alert = page.getByTestId("peer-unavailable");
    await expect(alert).toContainText("暂时读不到");
    await expect(alert).toContainText("不代表同组没有其他机场");
    await expect(page.getByTestId("peer-empty")).toHaveCount(0);
    await expect(page.getByTestId("peer-card")).toHaveCount(0);
    await expect(page.getByTestId("fact-position")).toContainText("22.3080° 北纬");
    await expect(page.getByTestId("source")).toBeVisible();
    await expectNoHorizontalScroll(page);
    await session.fake({ failCodes: [] });
    await alert.getByRole("button", { name: "重试" }).click();
    await expect(page.getByTestId("peer-card")).toHaveCount(3);
    await expect(page.getByTestId("peer-unavailable")).toHaveCount(0);
  });

  test("while the peers load there is a status line, and the airport is already readable", async ({ page }) => {
    await open(page, "/?airport=HKG", { delayMs: 1200 });
    await expect(page.getByTestId("airport-detail")).toBeVisible({ timeout: 10_000 });
    await expect(page.getByTestId("peer-loading")).toBeVisible();
    await expect(page.getByTestId("peer-card").first()).toBeVisible({ timeout: 10_000 });
  });
});

test.describe("scope", () => {
  test("it adds no request beyond the page's own files, and the page has no map block without the style address", async ({ page }) => {
    const session = await open(page, "/?airport=HKG", { moreAirports: true });
    await expect(page.getByTestId("peer-card")).toHaveCount(3);
    await expect(page.getByTestId("airport-map")).toHaveCount(0);
    await expect(page.locator("canvas")).toHaveCount(0);
    const origin = new URL(page.url()).origin;
    expect(session.requests.filter((url) => !url.startsWith(origin))).toEqual([]);
  });

  test("the block sits between the position and the source", async ({ page }) => {
    await open(page, "/?airport=HKG");
    await expect(page.getByTestId("peer-airports")).toBeVisible();
    const order = await page.evaluate(() => {
      const y = (id: string) => document.querySelector(`[data-testid="${id}"]`)!.getBoundingClientRect().top;
      return [y("fact-position"), y("peer-airports"), y("source")];
    });
    expect(order[0]).toBeLessThan(order[1]!);
    expect(order[1]).toBeLessThan(order[2]!);
  });
});
