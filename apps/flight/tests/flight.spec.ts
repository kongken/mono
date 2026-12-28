import { expect, test } from "@playwright/test";
import { expectNoHorizontalScroll, open, search } from "./support";

// Everything here runs against the app's synthetic airport service (not the real BFF: that waits for
// kongken/mono#140) at desktop and phone width.

test.describe("start page", () => {
  test("says it is test mode, lists the pilot airports and needs no sign-in", async ({ page }) => {
    const session = await open(page, "/", { directory: "not_configured" });
    await expect(page.getByTestId("test-mode-banner")).toContainText("合成数据");
    await expect(page.getByTestId("airport-card")).toHaveCount(6);
    await expect(page.getByTestId("result-heading")).toContainText("6 个");
    expect(await session.calls()).toEqual(["ListAirports:"]);
    // No account, no OzID, no cookies: the only requests are this page's own files.
    for (const url of session.requests) expect(new URL(url).origin).toBe(new URL(page.url()).origin);
    expect(await page.context().cookies()).toEqual([]);
    await expect(page.getByRole("link", { name: /登录|注册|OzID/ })).toHaveCount(0);
    await expect(page.getByRole("button", { name: /登录|注册/ })).toHaveCount(0);
    await expectNoHorizontalScroll(page);
  });
});

test.describe("code search", () => {
  for (const [typed, label] of [
    ["HKG", "IATA"],
    ["VHHH", "ICAO"],
    ["  vhhh ", "ICAO in lower case with spaces"],
    ["hkg", "IATA in lower case"],
  ] as const) {
    test(`${typed.trim()} (${label}) opens the one Hong Kong page`, async ({ page }) => {
      const session = await open(page, "/", { directory: "not_configured" });
      await search(page, typed);
      const detail = page.getByTestId("airport-detail");
      await expect(detail).toBeVisible();
      await expect(detail).toHaveAttribute("data-iata", "HKG");
      await expect(page.getByTestId("airport-name")).toContainText("Hong Kong International Airport");
      await expect(detail.getByLabel("IATA 代码")).toHaveText("HKG");
      await expect(detail.getByLabel("ICAO 代码")).toHaveText("VHHH");
      // Both spellings end on the same address, and a code is asked of GetAirport, not searched as text.
      await expect(page).toHaveURL(/\?airport=HKG$/);
      const calls = await session.calls();
      expect(calls[1]).toMatch(/^GetAirport:(HKG|VHHH)$/);
      expect(calls.filter((c) => c.startsWith("ListAirports:") && c !== "ListAirports:")).toEqual([]);
    });
  }

  test("an address with either code opens the same detail and is rewritten to the IATA code", async ({ page }) => {
    for (const code of ["HKG", "vhhh"]) {
      await open(page, `/?airport=${code}`);
      await expect(page.getByTestId("airport-detail")).toHaveAttribute("data-iata", "HKG");
      await expect(page).toHaveURL(/\?airport=HKG$/);
    }
  });

  test("a malformed code in the address is refused without asking the service", async ({ page }) => {
    const session = await open(page, "/?airport=H-KG");
    await expect(page.getByTestId("no-match")).toContainText("不是机场代码");
    expect(await session.calls()).toEqual([]);
  });

  test("a code the catalogue does not hold is a plain no-match, not an outage", async ({ page }) => {
    const session = await open(page, "/", { directory: "not_configured" });
    await search(page, "QQQ");
    await expect(page.getByTestId("no-match")).toContainText("没有匹配“QQQ”的机场");
    await expect(page.getByTestId("unavailable")).toHaveCount(0);
    expect(await session.calls()).toEqual(["ListAirports:", "GetAirport:QQQ", "ListAirports:QQQ"]);
  });

  test("a code-shaped word is still searched as a name or city when it is not a code", async ({ page }) => {
    await open(page, "/", { directory: "not_configured" });
    await search(page, "Sing"); // four letters, so tried as an ICAO code first; no such code, so it is searched as text
    await expect(page.getByTestId("airport-card")).toHaveCount(1);
    await expect(page.getByTestId("airport-card")).toHaveAttribute("data-iata", "SIN");
  });
});

test.describe("name and city search", () => {
  test("finds by name, by city and without regard to case", async ({ page }) => {
    await open(page, "/", { directory: "not_configured" });
    await search(page, "hong kong international");
    await expect(page.getByTestId("airport-card")).toHaveCount(1);
    await search(page, "SHENZHEN");
    await expect(page.getByTestId("airport-card")).toHaveAttribute("data-iata", "SZX");
    await search(page, "Taipei");
    await expect(page.getByTestId("airport-card")).toHaveAttribute("data-iata", "TPE");
    await expect(page).toHaveURL(/\?q=Taipei$/);
  });

  test("several matches are ordered by IATA code and open from the list, and Back returns to the list", async ({ page }) => {
    await open(page, "/", { directory: "not_configured" });
    await search(page, "Synthetic");
    await expect(page.getByTestId("airport-card")).toHaveCount(6);
    const order = await page.getByTestId("airport-card").evaluateAll((cards) => cards.map((c) => c.getAttribute("data-iata")));
    expect(order).toEqual([...order].sort());
    await page.locator('[data-iata="SZX"]').click();
    await expect(page.getByTestId("airport-detail")).toHaveAttribute("data-iata", "SZX");
    await page.getByRole("button", { name: "返回搜索" }).click();
    await expect(page.getByTestId("airport-card")).toHaveCount(6);
    await expect(page.getByLabel("搜索机场")).toHaveValue("Synthetic");
    await page.goBack();
    await expect(page).toHaveURL(/\/$/);
  });

  test("no match is told apart from unavailable", async ({ page }) => {
    await open(page, "/", { directory: "not_configured" });
    await search(page, "Atlantis");
    await expect(page.getByTestId("no-match")).toContainText("没有匹配“Atlantis”的机场");
    await expect(page.getByTestId("no-match")).toContainText("不代表这个机场不存在");
    await expect(page.getByTestId("unavailable")).toHaveCount(0);
    await page.getByRole("button", { name: "清除搜索，看看试点机场" }).click();
    await expect(page.getByTestId("airport-card")).toHaveCount(6);
  });

  test("a result list that was cut says how many matched", async ({ page }) => {
    await open(page, "/", { directory: "not_configured", maxResults: 2 });
    await expect(page.getByTestId("airport-card")).toHaveCount(2);
    await expect(page.getByTestId("truncated")).toContainText("共 6 个匹配，这里只显示前 2 个");
  });

  test("a query over 100 characters is refused locally", async ({ page }) => {
    const session = await open(page, `/?q=${"a".repeat(101)}`, { directory: "not_configured" });
    await expect(page.getByTestId("no-match")).toContainText("太长");
    expect(await session.calls()).toEqual([]);
  });
});

test.describe("unavailable and retry", () => {
  test("a failed search offers a retry that works once the service is back", async ({ page }) => {
    await open(page, "/", { directory: "not_configured" });
    await search(page, "Singapore");
    await expect(page.getByTestId("airport-card")).toHaveCount(1);
    // Fail the next call only.
    await page.evaluate(() => (window.__flightFake!.failNext = 1));
    await search(page, "Taipei");
    await expect(page.getByTestId("unavailable")).toContainText("暂时不可用");
    await expect(page.getByTestId("no-match")).toHaveCount(0);
    await page.getByRole("button", { name: "重试" }).click();
    await expect(page.getByTestId("airport-card")).toHaveAttribute("data-iata", "TPE");
  });

  test("an airport page that cannot load stays unavailable until the service answers", async ({ page }) => {
    const session = await open(page, "/?airport=HKG", { down: true });
    await expect(page.getByTestId("unavailable")).toBeVisible();
    await page.getByRole("button", { name: "重试" }).click();
    await expect(page.getByTestId("unavailable")).toBeVisible();
    await session.fake({ down: false });
    await page.getByRole("button", { name: "重试" }).click();
    await expect(page.getByTestId("airport-detail")).toHaveAttribute("data-iata", "HKG");
  });

  test("a code the catalogue lacks is no-match on the airport page, not an outage", async ({ page }) => {
    await open(page, "/?airport=QQQ");
    await expect(page.getByTestId("no-match")).toContainText("没有代码“QQQ”的机场");
    await expect(page.getByTestId("unavailable")).toHaveCount(0);
  });

  test("a slow answer shows a loading state", async ({ page }) => {
    await open(page, "/?airport=HKG", { delayMs: 1500 });
    await expect(page.getByRole("status")).toContainText("正在读取机场资料");
    await expect(page.getByTestId("airport-detail")).toBeVisible({ timeout: 10_000 });
  });
});

test.describe("airport detail", () => {
  test("shows position, the verified zone with its local time, and the source with both dates", async ({ page }) => {
    await open(page, "/?airport=VHHH");
    await expect(page.getByTestId("fact-city")).toContainText("Hong Kong");
    await expect(page.getByTestId("fact-country")).toContainText("HK");
    await expect(page.getByTestId("fact-position")).toContainText("22.3080° 北纬，113.9185° 东经");
    await expect(page.getByTestId("fact-timezone")).toContainText("Asia/Hong_Kong");
    await expect(page.getByTestId("fact-timezone")).toContainText("时区来源：合成测试数据 synthetic-1");
    await expect(page.getByTestId("local-time")).toHaveText("16:00");
    await expect(page.getByTestId("local-date")).toContainText("2026-12-10 · UTC+8");
    const source = page.getByTestId("source");
    await expect(source.getByTestId("source-name")).toContainText("合成测试数据（不是真实机场目录）");
    await expect(source.getByTestId("source-snapshot")).toContainText("2026-12-01");
    await expect(source.getByTestId("source-snapshot")).toContainText("上游资料对应的日期");
    // The download day is a separate fact and is never presented as the day the data took effect.
    await expect(source.getByTestId("source-retrieved")).toContainText("2026-12-08");
    await expect(source.getByTestId("source-retrieved")).toContainText("不是机场资料的生效日期");
    await expect(source.getByTestId("source-version")).toContainText("synthetic-1");
    await expectNoHorizontalScroll(page);
  });

  test("the local time follows the zone, not the browser", async ({ page }) => {
    await open(page, "/?airport=SIN");
    await expect(page.getByTestId("local-time")).toHaveText("16:00");
    await open(page, "/?airport=ZZA");
    await expect(page.getByTestId("fact-local-time")).toContainText("未知");
  });

  test("the clock moves on", async ({ page }) => {
    await page.clock.install({ time: new Date("2026-12-10T08:00:00Z") });
    await page.addInitScript(() => (window.__flightFake = { calls: [] }));
    await page.goto("/?airport=HKG");
    await expect(page.getByTestId("local-time")).toHaveText("16:00");
    await page.clock.runFor(60_000);
    await expect(page.getByTestId("local-time")).toHaveText("16:01");
  });

  test("unknown values are written as unknown, with no time and no guessed zone", async ({ page }) => {
    await open(page, "/?airport=ZZZA");
    const detail = page.getByTestId("airport-detail");
    await expect(detail).toHaveAttribute("data-iata", "ZZA");
    await expect(page.getByTestId("fact-city")).toContainText("未提供");
    await expect(page.getByTestId("fact-timezone")).toContainText("未知");
    await expect(page.getByTestId("fact-timezone")).toContainText("不按国家或坐标推断");
    await expect(page.getByTestId("fact-local-time")).toHaveText(/未知/);
    await expect(page.getByTestId("local-time")).toHaveCount(0);
    await expect(page.getByTestId("fact-position")).toContainText("34.5592° 南纬，58.4156° 西经");
    await expect(page.getByTestId("source-snapshot")).toContainText("未提供");
    await expect(page.getByTestId("source-snapshot")).not.toContainText("2026-12-08"); // not the download day
    await expect(page.getByTestId("source-retrieved")).toContainText("2026-12-08");
  });

  test("an answer without a source says so instead of looking verified", async ({ page }) => {
    await open(page, "/?airport=HKG", { withoutSource: true });
    await expect(page.getByTestId("source-name")).toContainText("未提供");
    await expect(page.getByTestId("source-name")).toContainText("请不要当作已核对的数据");
    await expect(page.getByTestId("airport-detail")).toBeVisible();
  });
});

test.describe("official departures link", () => {
  test("HKG and VHHH both show the Hong Kong Airport departures page, as a plain navigation", async ({ page }) => {
    for (const code of ["HKG", "VHHH"]) {
      await open(page, `/?airport=${code}`);
      const link = page.getByTestId("official-link").getByRole("link");
      await expect(link).toHaveAttribute("href", "https://www.hongkongairport.com/en/flights/departures/passenger.page");
      await expect(link).toHaveAttribute("target", "_blank");
      await expect(link).toHaveAttribute("rel", /noopener/);
      await expect(link).toHaveAttribute("rel", /noreferrer/);
      await expect(page.getByTestId("official-link")).toContainText("不抓取、不嵌入官网");
      await expect(page.locator("iframe")).toHaveCount(0);
    }
  });

  test("the other hand-checked airports link to their own operator's page, and the rest still show none", async ({ page }) => {
    for (const [iata, host] of [
      ["SIN", "www.changiairport.com"],
      ["TPE", "www.taoyuan-airport.com"],
    ] as const) {
      await open(page, `/?airport=${iata}`);
      await expect(page.getByTestId("official-link").getByRole("link")).toHaveAttribute("href", new RegExp(`^https://${host.replaceAll(".", "\\.")}/`));
    }
    await open(page, "/?airport=SZX");
    await expect(page.getByTestId("official-link")).toHaveCount(0);
    await expect(page.getByTestId("no-official-link")).toBeVisible();
  });

  test("an airport with no checked link shows none", async ({ page }) => {
    await open(page, "/?airport=SZX");
    await expect(page.getByTestId("official-link")).toHaveCount(0);
    await expect(page.getByTestId("no-official-link")).toBeVisible();
    await expect(page.getByRole("link", { name: /出港/ })).toHaveCount(0);
  });

  test("the page itself never contacts the airport's site", async ({ page }) => {
    const session = await open(page, "/?airport=HKG");
    await expect(page.getByTestId("official-link")).toBeVisible();
    expect(session.requests.filter((url) => !url.startsWith(new URL(page.url()).origin))).toEqual([]);
  });
});

// "返回搜索" is decided by the history entry the detail page is on (what that entry remembers), never by something
// the page learned earlier: Back, Forward and reload move between entries that were reached in different ways.
test.describe("返回搜索", () => {
  const searchBox = (page: import("@playwright/test").Page) => page.getByLabel("搜索机场");
  const back = (page: import("@playwright/test").Page) => page.getByRole("button", { name: "返回搜索" });

  test("an airport opened directly, then the header, then browser Back: 返回搜索 shows the search page", async ({ page }) => {
    await open(page, "/?airport=HKG", { directory: "not_configured" });
    await expect(page.getByTestId("airport-detail")).toBeVisible();
    await page.getByRole("link", { name: "机场查询" }).click(); // the header: back to the browse page
    await expect(page.getByTestId("airport-card")).toHaveCount(6);
    await page.goBack(); // the original detail entry, which was opened directly
    await expect(page.getByTestId("airport-detail")).toBeVisible();
    await back(page).click();
    await expect(searchBox(page)).toBeVisible();
    await expect(page.getByTestId("airport-card")).toHaveCount(6);
    await expect(page).not.toHaveURL(/airport=/);
  });

  test("with outside history before the app, an opened detail never sends the reader out of the app", async ({ page }) => {
    await page.goto("about:blank");
    await open(page, "/?airport=VHHH");
    await expect(page).toHaveURL(/\?airport=HKG$/);
    await back(page).click();
    await expect(searchBox(page)).toBeVisible();
    await expect(page).toHaveURL(/\/$/);
    expect(page.url()).not.toBe("about:blank");
  });

  test("a detail reached from keyword results returns to those results", async ({ page }) => {
    await open(page, "/", { directory: "not_configured" });
    await search(page, "Synthetic");
    await expect(page.getByTestId("airport-card")).toHaveCount(6);
    await page.locator('[data-iata="SZX"]').click();
    await expect(page.getByTestId("airport-detail")).toHaveAttribute("data-iata", "SZX");
    await back(page).click();
    await expect(page).toHaveURL(/\?q=Synthetic$/);
    await expect(searchBox(page)).toHaveValue("Synthetic");
    await expect(page.getByTestId("airport-card")).toHaveCount(6);
  });

  test("the entry keeps its origin across a reload", async ({ page }) => {
    await open(page, "/", { directory: "not_configured" });
    await search(page, "Taipei");
    await page.locator('[data-iata="TPE"]').click();
    await expect(page.getByTestId("airport-detail")).toBeVisible();
    await page.reload();
    await expect(page.getByTestId("airport-detail")).toBeVisible();
    await back(page).click();
    await expect(page).toHaveURL(/\?q=Taipei$/);
    await expect(page.getByTestId("airport-card")).toHaveAttribute("data-iata", "TPE");
  });

  test("an ICAO search becomes the IATA page in the same entry and still returns to the search it started from", async ({ page }) => {
    await open(page, "/", { directory: "not_configured" });
    await search(page, "hong"); // a keyword search first, so the page it started from is not the start page
    await expect(page.getByTestId("airport-card")).toHaveCount(1);
    await search(page, "VHHH");
    await expect(page.getByTestId("airport-detail")).toHaveAttribute("data-iata", "HKG");
    await expect(page).toHaveURL(/\?airport=HKG$/);
    await back(page).click();
    await expect(page).toHaveURL(/\?q=hong$/);
    await expect(searchBox(page)).toHaveValue("hong");
    // The browser's own Back from the results is the start page, not the ICAO search the detail replaced.
    await page.goBack();
    await expect(page).toHaveURL(/\/$/);
  });

  test("a direct address in ICAO form is rewritten in place and 返回搜索 still opens the app's search page", async ({ page }) => {
    await open(page, "/?airport=vhhh");
    await expect(page).toHaveURL(/\?airport=HKG$/);
    await back(page).click();
    await expect(searchBox(page)).toBeVisible();
    await expect(page).toHaveURL(/\/$/);
  });
});
