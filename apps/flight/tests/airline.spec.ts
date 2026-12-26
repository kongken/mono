import { expect, test } from "@playwright/test";
import { expectNoHorizontalScroll, open, searchAirlines } from "./support";

// The airline lookup sample against the app's synthetic airline service (src/test-support/synthetic-airline-query.ts),
// at desktop and phone width. The real BFF chain is covered by internal/e2e (TestFlightBrowserChain).

const NOTICE = "样本目录，不代表完整名单或逐班实际承运";

test.describe("airport / airline switch", () => {
  test("the airline tab opens the sample list and the airport tab goes back, each with its own address", async ({ page }) => {
    // The airport tab is the one entry: pin it to the pilot so its own list is what comes back.
    const session = await open(page, "/", { directory: "not_configured" });
    await expect(page.getByTestId("nav-airports")).toHaveAttribute("aria-current", "page");
    await expect(page.getByTestId("airport-card")).toHaveCount(6);
    // The airline service is not opened (no airline call) until the airline tab is.
    expect((await session.calls()).filter((c) => c.includes("Airline"))).toEqual([]);

    await page.getByTestId("nav-airlines").click();
    await expect(page).toHaveURL(/\?view=airlines$/);
    await expect(page.getByTestId("nav-airlines")).toHaveAttribute("aria-current", "page");
    await expect(page.getByTestId("airline-card")).toHaveCount(6);
    await expect(page.getByTestId("result-heading")).toContainText("6 家");
    await expect(page.getByTestId("airline-sample-notice")).toContainText(NOTICE);
    await expect(page.getByTestId("airport-card")).toHaveCount(0);
    expect(await session.calls()).toContain("ListAirlines:");

    await page.getByTestId("nav-airports").click();
    await expect(page).not.toHaveURL(/view=airlines/);
    await expect(page.getByTestId("airport-card")).toHaveCount(6);
    await expect(page.getByTestId("airline-sample-notice")).toHaveCount(0);
    await expectNoHorizontalScroll(page);
  });

  test("an airline address opens straight on the airline tab and the browser Back returns to the list", async ({ page }) => {
    await open(page, "/?view=airlines");
    await page.locator('[data-code="ZL"]').click();
    await expect(page).toHaveURL(/\?airline=ZL$/);
    await expect(page.getByTestId("airline-detail")).toBeVisible();
    await expect(page.getByTestId("nav-airlines")).toHaveAttribute("aria-current", "page");
    await page.getByRole("button", { name: "返回搜索" }).click();
    await expect(page).toHaveURL(/\?view=airlines$/);
    await expect(page.getByTestId("airline-card")).toHaveCount(6);
  });

  test("the sample notice is also on a detail page and never goes away", async ({ page }) => {
    await open(page, "/?airline=ZL");
    await expect(page.getByTestId("airline-sample-notice")).toContainText(NOTICE);
    await expect(page.getByTestId("airline-sample-notice")).toContainText("不含实时航班、票价或评分");
    await expect(page.getByTestId("airline-scope-basis")).toContainText("not current flights");
  });
});

test.describe("airline code search", () => {
  for (const [typed, label] of [
    ["ZL", "IATA"],
    ["zl", "IATA in lower case"],
    ["ZLN", "ICAO"],
    ["  zln ", "ICAO in lower case with spaces"],
  ] as const) {
    test(`${typed.trim()} (${label}) opens the one Lantern page`, async ({ page }) => {
      const session = await open(page, "/?view=airlines");
      await searchAirlines(page, typed);
      const detail = page.getByTestId("airline-detail");
      await expect(detail).toBeVisible();
      await expect(detail).toHaveAttribute("data-wikidata", "Q900000002");
      await expect(page.getByTestId("airline-name")).toHaveText("Synthetic Lantern Air");
      await expect(detail.getByLabel("IATA 代码")).toHaveText("ZL");
      await expect(detail.getByLabel("ICAO 代码")).toHaveText("ZLN");
      await expect(page).toHaveURL(/\?airline=ZL$/);
      // A designator is asked of GetAirline, not searched as text.
      expect((await session.calls())[1]).toBe(`GetAirline:${typed.trim().toUpperCase()}`);
    });
  }

  test("an address with either designator opens the same detail and is rewritten to the IATA one", async ({ page }) => {
    for (const code of ["ZL", "zln"]) {
      await open(page, `/?airline=${code}`);
      await expect(page.getByTestId("airline-detail")).toHaveAttribute("data-wikidata", "Q900000002");
      await expect(page).toHaveURL(/\?airline=ZL$/);
    }
  });

  test("a designator with a digit works, and an airline with only an ICAO code is addressed by it", async ({ page }) => {
    await open(page, "/?view=airlines");
    await searchAirlines(page, "5s");
    await expect(page.getByTestId("airline-name")).toHaveText("Synthetic 5 Star Air");
    await open(page, "/?airline=zoc");
    await expect(page.getByTestId("airline-name")).toHaveText("Synthetic Orchid Charter");
    await expect(page).toHaveURL(/\?airline=ZOC$/);
  });

  test("a malformed designator in the address is refused without asking the service", async ({ page }) => {
    const session = await open(page, "/?airline=Z-L");
    await expect(page.getByTestId("no-match")).toContainText("不是航司代码");
    expect(await session.calls()).toEqual([]);
  });

  test("a designator the sample does not hold is a plain no-match, not an outage", async ({ page }) => {
    const session = await open(page, "/?view=airlines");
    await searchAirlines(page, "QQ");
    await expect(page.getByTestId("no-match")).toContainText("没有匹配“QQ”的航司");
    await expect(page.getByTestId("unavailable")).toHaveCount(0);
    await expect(page.getByTestId("airline-sample-notice")).toBeVisible();
    expect(await session.calls()).toEqual(["ListAirlines:", "GetAirline:QQ", "ListAirlines:QQ"]);
  });

  test("an address with a designator the sample does not hold says so and offers no guess", async ({ page }) => {
    await open(page, "/?airline=QQ");
    await expect(page.getByTestId("no-match")).toContainText("没有代码“QQ”的航司");
    await expect(page.getByTestId("no-match")).toContainText("没有收录不代表这家航司不存在");
  });
});

test.describe("airline name search", () => {
  test("a name lists every match, with no designator needed", async ({ page }) => {
    const session = await open(page, "/?view=airlines");
    await searchAirlines(page, "harbour");
    await expect(page).toHaveURL(/\?view=airlines&q=harbour$/);
    await expect(page.getByTestId("airline-card")).toHaveCount(2);
    await expect(page.getByTestId("result-heading")).toContainText("“harbour”");
    expect((await session.calls()).at(-1)).toBe("ListAirlines:harbour");
  });

  test("White space is folded and a result card opens the detail", async ({ page }) => {
    await open(page, "/?view=airlines");
    await searchAirlines(page, "  synthetic   quartz ");
    await expect(page.getByTestId("airline-card")).toHaveCount(1);
    await page.getByTestId("airline-card").click();
    await expect(page.getByTestId("airline-name")).toHaveText("Synthetic Quartz Express");
  });

  test("no match, then clearing the search brings the sample list back", async ({ page }) => {
    await open(page, "/?view=airlines&q=atlantis");
    await expect(page.getByTestId("no-match")).toContainText("没有匹配“atlantis”的航司");
    await expect(page.getByTestId("unavailable")).toHaveCount(0);
    await page.getByRole("button", { name: "清除搜索，看看样本航司" }).click();
    await expect(page.getByTestId("airline-card")).toHaveCount(6);
  });

  test("a search that is too long is not sent", async ({ page }) => {
    const session = await open(page, `/?view=airlines&q=${"x".repeat(101)}`);
    await expect(page.getByTestId("no-match")).toContainText("关键词太长");
    expect(await session.calls()).toEqual([]);
  });

  test("a capped list says it is capped", async ({ page }) => {
    await open(page, "/?view=airlines", { maxResults: 2 });
    await expect(page.getByTestId("airline-card")).toHaveCount(2);
    await expect(page.getByTestId("truncated")).toContainText("共 6 家匹配，这里只显示前 2 家");
  });
});

test.describe("unknown and known fields", () => {
  test("an airline with nothing verified shows 未知 and 未提供, never a guessed value", async ({ page }) => {
    await open(page, "/?airline=ZH");
    await expect(page.getByTestId("fact-model")).toContainText("未知");
    await expect(page.getByTestId("fact-model").getByTestId("claim-unknown")).toBeVisible();
    await expect(page.getByTestId("fact-group")).toContainText("未提供");
    await expect(page.getByTestId("fact-hubs")).toContainText("未提供");
    for (const id of ["fact-model", "fact-group", "fact-hubs"]) await expect(page.getByTestId(id).locator("dd")).toHaveAttribute("data-unknown", "true");
    // The basis for being in the sample is a cited claim, not an unknown one.
    await expect(page.getByTestId("fact-basis").getByTestId("evidence")).toContainText("机场官方资料");
  });

  test("an airline with a code missing says it was not provided", async ({ page }) => {
    await open(page, "/?airline=ZOC");
    await expect(page.getByTestId("fact-iata")).toContainText("未提供");
    await expect(page.getByTestId("fact-icao")).toContainText("ZOC");
    await expect(page.getByTestId("airline-detail").getByLabel("IATA 代码")).toHaveText("无 IATA");
  });

  test("documented claims show their value, source link and dates", async ({ page }) => {
    await open(page, "/?airline=ZL");
    const model = page.getByTestId("fact-model");
    await expect(model).toContainText("LCC");
    await expect(model).toContainText("航司官网");
    await expect(model).toContainText("适用日期 2026-06-30");
    const link = model.getByRole("link");
    await expect(link).toHaveAttribute("href", "https://synthetic-airlines.example/source");
    await expect(link).toHaveAttribute("target", "_blank");
    await expect(link).toHaveAttribute("rel", /noopener/);
    await expect(page.getByTestId("fact-group")).toContainText("Synthetic Lantern Group");
    await expect(page.getByTestId("fact-group")).toContainText("集团披露");
    await expect(page.getByTestId("fact-group")).toContainText("来源没有给出适用日期");
    await expect(page.getByTestId("fact-hubs").locator("li")).toHaveCount(2);
    await expect(page.getByTestId("fact-hubs")).toContainText("ZZA");
    await expect(page.getByTestId("fact-hubs")).toContainText("ZZB");
  });

  test("the Wikidata source and the licence are shown and linked", async ({ page }) => {
    await open(page, "/?airline=ZL");
    const source = page.getByTestId("source-wikidata");
    await expect(source.getByRole("link")).toHaveAttribute("href", "https://www.wikidata.org/wiki/Q900000002");
    await expect(source).toContainText("P229");
    await expect(source).toContainText("P230");
    await expect(page.getByTestId("source-scope")).toContainText("收录 6 家");
  });

  test("a list card says the model is unknown rather than leaving it blank", async ({ page }) => {
    await open(page, "/?view=airlines");
    await expect(page.locator('[data-code="ZH"]')).toContainText("运营模式：未知");
    await expect(page.locator('[data-code="ZL"]')).toContainText("运营模式：LCC");
    await expect(page.locator('[data-code="ZL"]')).toContainText("集团：Synthetic Lantern Group");
  });
});

test.describe("when the airline service cannot answer", () => {
  test("unavailable is told apart from no-match and retrying recovers", async ({ page }) => {
    const session = await open(page, "/?view=airlines", { failNext: 1 });
    await expect(page.getByTestId("unavailable")).toContainText("航司服务暂时不可用");
    await expect(page.getByTestId("unavailable")).toContainText("这不代表目录里没有这个航司");
    await expect(page.getByTestId("no-match")).toHaveCount(0);
    await expect(page.getByTestId("airline-card")).toHaveCount(0);
    await page.getByRole("button", { name: "重试" }).click();
    await expect(page.getByTestId("airline-card")).toHaveCount(6);
    await expect(page.getByTestId("unavailable")).toHaveCount(0);
    expect(await session.calls()).toEqual(["ListAirlines:", "ListAirlines:"]);
  });

  test("a detail page that cannot be read says unavailable, then retrying shows it", async ({ page }) => {
    await open(page, "/?airline=ZL", { failNext: 1 });
    await expect(page.getByTestId("unavailable")).toBeVisible();
    await expect(page.getByTestId("airline-detail")).toHaveCount(0);
    await page.getByRole("button", { name: "重试" }).click();
    await expect(page.getByTestId("airline-name")).toHaveText("Synthetic Lantern Air");
  });

  test("a code search during an outage is not mistaken for a missing airline", async ({ page }) => {
    const session = await open(page, "/?view=airlines");
    await expect(page.getByTestId("airline-card")).toHaveCount(6);
    await session.fake({ down: true });
    await searchAirlines(page, "QQ");
    await expect(page.getByTestId("unavailable")).toBeVisible();
    await expect(page.getByTestId("no-match")).toHaveCount(0);
    await session.fake({ down: false });
    await page.getByRole("button", { name: "重试" }).click();
    await expect(page.getByTestId("no-match")).toContainText("没有匹配“QQ”的航司");
  });

  test("a service without an airline catalogue says so, shows nothing else, and leaves the airports alone", async ({ page }) => {
    await open(page, "/?view=airlines", { directory: "not_configured", airlinesNotConfigured: true });
    await expect(page.getByTestId("airlines-not-configured")).toContainText("航司查询样本暂未开放");
    await expect(page.getByTestId("airline-card")).toHaveCount(0);
    await expect(page.getByTestId("unavailable")).toHaveCount(0);
    await expect(page.getByTestId("no-match")).toHaveCount(0);
    await page.getByTestId("nav-airports").click();
    await expect(page.getByTestId("airport-card")).toHaveCount(6);
    await expect(page.getByTestId("airlines-not-configured")).toHaveCount(0);
  });

  test("a detail address on a service without a catalogue says it is not configured, not that the airline is missing", async ({ page }) => {
    await open(page, "/?airline=ZL", { airlinesNotConfigured: true });
    await expect(page.getByTestId("airlines-not-configured")).toBeVisible();
    await expect(page.getByTestId("no-match")).toHaveCount(0);
  });
});

test.describe("anonymous and read-only", () => {
  test("the airline pages ask for no sign-in, set no cookie and only fetch the app's own files", async ({ page }) => {
    const session = await open(page, "/?view=airlines");
    await expect(page.getByTestId("airline-card")).toHaveCount(6);
    await page.getByTestId("airline-card").first().click();
    await expect(page.getByTestId("airline-detail")).toBeVisible();
    for (const url of session.requests) expect(new URL(url).origin).toBe(new URL(page.url()).origin);
    expect(await page.context().cookies()).toEqual([]);
    await expect(page.getByRole("link", { name: /登录|注册|OzID/ })).toHaveCount(0);
    await expect(page.getByRole("button", { name: /登录|注册/ })).toHaveCount(0);
    await expectNoHorizontalScroll(page);
  });

  test("no flight numbers, prices or scores appear", async ({ page }) => {
    await open(page, "/?airline=ZL");
    const text = await page.getByTestId("airline-detail").innerText();
    expect(text).not.toMatch(/航班号|票价|评分|¥|\$\d/);
  });
});
