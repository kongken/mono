import { expect, test, type Page } from "@playwright/test";
import { expectNoHorizontalScroll, open } from "./support";

// The global airport directory (docs/flight/airport-directory.md, docs/flight/web.md), in the build with
// VITE_FLIGHT_DIRECTORY=1 and the synthetic service (mock): only the page's rules are under test here. The real
// BFF chain is covered by internal/e2e (TestFlightDirectoryAnonymousChain and TestFlightBrowserChain). The synthetic
// directory has 125 airports in the default scope (large, medium, small with the source's scheduled-service flag) and
// 132 records in all: a closed airport, heliports, a seaplane base, airports without any IATA/ICAO code, two
// airports sharing the code DUP, and an airport whose GPS code equals another's ICAO code.

const DEFAULT_TOTAL = 125;
const ALL_TOTAL = 132;

const directoryTab = (page: Page) => page.getByTestId("nav-directory");
const cards = (page: Page) => page.getByTestId("directory-card");
const ids = (page: Page) => cards(page).evaluateAll((els) => els.map((el) => el.getAttribute("data-source-id")));
const names = (page: Page) => cards(page).evaluateAll((els) => els.map((el) => el.querySelector(".text-card-title")?.textContent ?? ""));

async function submit(page: Page) {
  await page.getByRole("button", { name: "查找" }).click();
}

async function openAll(page: Page) {
  await page.getByRole("radio", { name: "全部类型" }).check({ force: true });
}

test.describe("entry", () => {
  test("a ready directory adds a tab; airports and airlines keep their own tabs and pages", async ({ page }) => {
    await open(page, "/");
    await expect(directoryTab(page)).toHaveText("全部机场");
    await expect(page.getByTestId("nav-airports")).toBeVisible();
    await expect(page.getByTestId("nav-airlines")).toBeVisible();
    // The pilot airports are still the home page.
    await expect(page.getByTestId("airport-card")).toHaveCount(6);
    await directoryTab(page).click();
    await expect(page).toHaveURL(/\?view=directory$/);
    await expect(cards(page).first()).toBeVisible();
    await page.getByTestId("nav-airports").click();
    await expect(page.getByTestId("airport-card")).toHaveCount(6);
    await page.getByTestId("nav-airlines").click();
    await expect(page.getByTestId("airline-card").first()).toBeVisible();
  });

  test("the pilot lookups, HKG and VHHH, peers and the other pages are the same as without the directory", async ({ page }) => {
    await open(page, "/?airport=VHHH");
    await expect(page.getByTestId("airport-detail")).toHaveAttribute("data-iata", "HKG");
    await expect(page).toHaveURL(/\?airport=HKG$/);
    await expect(page.getByTestId("peer-airports")).toBeVisible();
    await page.getByTestId("nav-airports").click();
    await page.getByLabel("搜索机场").fill("sing");
    await page.getByRole("button", { name: "查找" }).click();
    await expect(page.getByTestId("airport-card")).toHaveCount(1);
  });

  test("not configured: no tab, and the address says so without touching the other pages", async ({ page }) => {
    const session = await open(page, "/", { directory: "not_configured" });
    await expect(page.getByTestId("airport-card")).toHaveCount(6);
    await expect(directoryTab(page)).toHaveCount(0);
    await page.goto("/?view=directory");
    await expect(page.getByTestId("directory-not-configured")).toContainText("全部机场目录暂未开放");
    await expect(page.getByTestId("directory-not-configured")).toContainText("试点机场和航司查询不受影响");
    expect((await session.calls()).filter((c) => c.startsWith("SearchDirectoryAirports"))).toEqual([]);
    await page.getByRole("button", { name: "回到试点机场" }).click();
    await expect(page.getByTestId("airport-card")).toHaveCount(6);
  });

  test("unavailable (the version failed verification): no tab, 'unavailable' is not 'no results', and it can be re-checked", async ({ page }) => {
    const session = await open(page, "/?view=directory", { directory: "unavailable" });
    await expect(directoryTab(page)).toHaveCount(0);
    await expect(page.getByTestId("directory-unavailable")).toContainText("全部机场目录服务暂时不可用");
    await expect(page.getByTestId("no-match")).toHaveCount(0);
    await session.fake({ directory: "ready" });
    await page.getByRole("button", { name: "重试" }).click();
    await expect(cards(page).first()).toBeVisible();
    await expect(directoryTab(page)).toBeVisible();
  });

  test("the service cannot be asked: no tab, a retry on the directory address, nothing else changes", async ({ page }) => {
    const session = await open(page, "/?view=directory", { down: true });
    await expect(page.getByTestId("unavailable")).toContainText("全部机场目录服务暂时不可用");
    await expect(directoryTab(page)).toHaveCount(0);
    await session.fake({ down: false });
    await page.getByRole("button", { name: "重试" }).click();
    await expect(cards(page).first()).toBeVisible();
  });
});

test.describe("default scope and paging", () => {
  test("the first page holds the default passenger scope only, in a stable order, with the scope said out loud", async ({ page }) => {
    await open(page, "/?view=directory");
    await expect(page.getByTestId("directory-heading")).toHaveText(`默认民航范围：共 ${DEFAULT_TOTAL} 个匹配`);
    await expect(page.getByTestId("directory-scope-note")).toContainText("默认范围：数据源标注有定期航班的大型、中型和小型机场");
    await expect(cards(page)).toHaveCount(50);
    const first = await names(page);
    expect(first.slice(0, 3)).toEqual(["Synthetic Alpha International", "Synthetic Beta Regional", "Synthetic Bulk 001"]);
    for (const out of ["Closed", "Heliport", "Seaplane", "Epsilon"]) expect(first.join("|")).not.toContain(out);
    await expect(page.getByTestId("directory-count")).toHaveText(`已显示 50 / ${DEFAULT_TOTAL} 个`);
    await expectNoHorizontalScroll(page);
  });

  test("pages are added below one another: nothing skipped, nothing repeated, the end is said", async ({ page }) => {
    const session = await open(page, "/?view=directory");
    await expect(cards(page)).toHaveCount(50);
    await page.getByTestId("directory-more").click();
    await expect(cards(page)).toHaveCount(100);
    await page.getByTestId("directory-more").click();
    await expect(cards(page)).toHaveCount(DEFAULT_TOTAL);
    const all = await ids(page);
    expect(new Set(all).size).toBe(DEFAULT_TOTAL);
    await expect(page.getByTestId("directory-more")).toHaveCount(0);
    await expect(page.getByTestId("directory-end")).toBeVisible();
    await expect(page.getByTestId("directory-count")).toHaveText(`已显示 ${DEFAULT_TOTAL} / ${DEFAULT_TOTAL} 个`);
    // The last page of the walk is the tail of the one big list: Dup One, Dup Two, Tokyo Haneda.
    expect((await names(page)).slice(-3)).toEqual(["Synthetic Dup One", "Synthetic Dup Two", "Synthetic Tokyo Haneda"]);
    // The page token never reaches the address.
    expect(page.url()).not.toContain("synthetic-snapshot");
    expect((await session.calls()).filter((c) => c.startsWith("SearchDirectoryAirports"))).toHaveLength(3);
    await expectNoHorizontalScroll(page);
  });

  test("a failed next page keeps what is shown and can be retried", async ({ page }) => {
    const session = await open(page, "/?view=directory");
    await expect(cards(page)).toHaveCount(50);
    await session.fake({ failNext: 1 });
    await page.getByTestId("directory-more").click();
    await expect(page.getByTestId("directory-more-failed")).toBeVisible();
    await expect(cards(page)).toHaveCount(50);
    await page.getByRole("button", { name: "重试加载下一页" }).click();
    await expect(cards(page)).toHaveCount(100);
  });
});

test.describe("expired page tokens", () => {
  test("a token the service no longer accepts goes back to the first page, said plainly", async ({ page }) => {
    const session = await open(page, "/?view=directory");
    await expect(cards(page)).toHaveCount(50);
    await page.getByTestId("directory-more").click();
    await expect(cards(page)).toHaveCount(100);
    await session.fake({ directoryExpireToken: true });
    await page.getByTestId("directory-more").click();
    await expect(page.getByTestId("directory-expired")).toContainText("翻页令牌已失效");
    await expect(page.getByTestId("directory-expired")).toContainText("已回到第一页");
    // Back on the first page, not an error and not "no results"; walking on works again.
    await expect(cards(page)).toHaveCount(50);
    await expect(page.getByTestId("unavailable")).toHaveCount(0);
    await expect(page.getByTestId("no-match")).toHaveCount(0);
    await page.getByTestId("directory-more").click();
    await expect(cards(page)).toHaveCount(100);
    expect(new Set(await ids(page)).size).toBe(100);
  });

  test("a new snapshot invalidates tokens issued before it", async ({ page }) => {
    const session = await open(page, "/?view=directory");
    await expect(cards(page)).toHaveCount(50);
    await session.fake({ directorySnapshot: "2" });
    await page.getByTestId("directory-more").click();
    await expect(page.getByTestId("directory-expired")).toBeVisible();
    await expect(cards(page)).toHaveCount(50);
    await expect(page.getByTestId("directory-count")).toHaveText(`已显示 50 / ${DEFAULT_TOTAL} 个`);
  });
});

test.describe("all types", () => {
  test("the explicit scope finds closed, heliport, seaplane and code-less records the default scope hides", async ({ page }) => {
    await open(page, "/?view=directory");
    await page.getByLabel("搜索全部机场").fill("gamma");
    await submit(page);
    await expect(page.getByTestId("no-match")).toContainText("没有匹配这些条件的机场");
    // The empty default scope offers the explicit scope; it does not switch on its own.
    await page.getByTestId("try-all").click();
    await expect(page).toHaveURL(/scope=all/);
    await expect(cards(page)).toHaveCount(1);
    const card = cards(page).first();
    await expect(card).toHaveAttribute("data-closed", "true");
    await expect(card.getByTestId("type-badge")).toHaveText("已关闭");
    await expect(card.getByTestId("outside-default")).toBeVisible();
    await expect(card.getByLabel("IATA 代码")).toHaveText("SCC");
    await expectNoHorizontalScroll(page);
  });

  test("records without codes say so; the heliport and the seaplane base are labelled", async ({ page }) => {
    await open(page, "/?view=directory&scope=all&q=synthetic%20delta");
    await expect(cards(page)).toHaveCount(1);
    await expect(cards(page).first().getByTestId("no-codes")).toHaveText("无 IATA / ICAO 代码");
    await expect(cards(page).first().getByTestId("type-badge")).toHaveText("直升机场");
    await page.goto("/?view=directory&scope=all&q=seaplane");
    await expect(cards(page).first().getByTestId("type-badge")).toHaveText("水上机场");
    await expect(page.getByTestId("directory-heading")).toHaveText("全部类型：共 1 个匹配");
  });

  test("the whole list in all types holds every record once", async ({ page }) => {
    await open(page, "/?view=directory&scope=all");
    await expect(page.getByTestId("directory-heading")).toHaveText(`全部类型：共 ${ALL_TOTAL} 个匹配`);
    for (let n = 50; n < ALL_TOTAL; n += 50) {
      await page.getByTestId("directory-more").click();
      await expect(cards(page)).toHaveCount(Math.min(n + 50, ALL_TOTAL));
    }
    expect(new Set(await ids(page)).size).toBe(ALL_TOTAL);
    await expect(cards(page).and(page.locator('[data-closed="true"]'))).toHaveCount(2);
  });
});

test.describe("conditions apply together", () => {
  test("country, type and text intersect, in both scopes", async ({ page }) => {
    const session = await open(page, "/?view=directory&scope=all&country=JP&type=heliport");
    await expect(cards(page)).toHaveCount(1);
    expect(await names(page)).toEqual(["Synthetic Tokyo Water Heliport"]);
    // The request carried every condition (the fake's log is per page load, so it is read before moving on).
    const searches = (await session.calls()).filter((c) => c.startsWith("SearchDirectoryAirports"));
    expect(searches).toHaveLength(1);
    expect(searches[0]).toContain('["all","","JP","","heliport","","any"]');
    // The same country in the default scope has the one airport that is in it; the heliport is not.
    await page.goto("/?view=directory&country=JP");
    await expect(cards(page)).toHaveCount(1);
    expect(await names(page)).toEqual(["Synthetic Tokyo Haneda"]);
    await page.goto("/?view=directory&country=JP&type=heliport");
    await expect(page.getByTestId("no-match")).toBeVisible();
    await page.goto("/?view=directory&scope=all&country=JP&q=closed");
    expect(await names(page)).toEqual(["Synthetic Tokyo Closed Strip"]);
    await page.goto("/?view=directory&scope=all&country=ZZ&region=ZZ-2&type=small_airport");
    expect(await names(page)).toEqual(["Synthetic Epsilon Field"]);
  });

  test("the form sends every field, normalised, and the address keeps them", async ({ page }) => {
    const session = await open(page, "/?view=directory");
    await expect(cards(page).first()).toBeVisible();
    await page.getByLabel("搜索全部机场").fill("  tokyo   ");
    await page.getByLabel("国家或地区代码").fill("jp");
    await openAll(page);
    await page.getByLabel("机场类型").selectOption("closed");
    await submit(page);
    await expect(page).toHaveURL(/\?view=directory&scope=all&q=tokyo&country=JP&type=closed$/);
    expect(await names(page)).toEqual(["Synthetic Tokyo Closed Strip"]);
    const last = (await session.calls()).filter((c) => c.startsWith("SearchDirectoryAirports")).at(-1);
    expect(last).toContain('["all","tokyo","JP","","closed","","any"]');
  });

  test("a code shared by two airports lists both as candidates and picks neither", async ({ page }) => {
    await open(page, "/?view=directory&code=dup&field=iata");
    await expect(cards(page)).toHaveCount(2);
    expect(await names(page)).toEqual(["Synthetic Dup One", "Synthetic Dup Two"]);
    await expect(page.getByTestId("directory-candidates")).toContainText("代码“DUP”对应 2 个不同的机场");
    await expect(page.getByTestId("directory-candidates")).toContainText("没有替你选其中一个");
  });

  test("a GPS code is not an ICAO code", async ({ page }) => {
    await open(page, "/?view=directory&scope=all&code=ZSAA&field=icao");
    await expect(cards(page)).toHaveCount(1);
    expect(await names(page)).toEqual(["Synthetic Alpha International"]);
    await expect(page.getByTestId("directory-candidates")).toHaveCount(0);
  });

  test("an invalid condition is explained and never sent", async ({ page }) => {
    const session = await open(page, "/?view=directory");
    await expect(cards(page).first()).toBeVisible();
    const before = (await session.calls()).length;
    await page.getByLabel("国家或地区代码").fill("J1");
    await submit(page);
    await expect(page.getByTestId("directory-problem")).toContainText("两个字母");
    await page.getByLabel("国家或地区代码").fill("");
    await page.getByLabel("机场代码").fill("AB CD");
    await submit(page);
    await expect(page.getByTestId("directory-problem")).toContainText("字母、数字或连字符");
    expect((await session.calls()).length).toBe(before);
  });

  test("Back and Forward restore earlier conditions", async ({ page }) => {
    await open(page, "/?view=directory");
    await expect(cards(page).first()).toBeVisible();
    await page.getByLabel("搜索全部机场").fill("tokyo");
    await submit(page);
    await expect(cards(page)).toHaveCount(1);
    await page.goBack();
    await expect(cards(page)).toHaveCount(50);
    await expect(page.getByLabel("搜索全部机场")).toHaveValue("");
    await page.goForward();
    await expect(cards(page)).toHaveCount(1);
    await expect(page.getByLabel("搜索全部机场")).toHaveValue("tokyo");
  });
});

test.describe("detail by source id", () => {
  test("a closed airport's page is plainly marked, and unknown values are written out", async ({ page }) => {
    await open(page, "/?view=directory&scope=all&q=gamma");
    await cards(page).first().click();
    await expect(page).toHaveURL(/\?dir=3$/);
    const detail = page.getByTestId("directory-detail");
    await expect(detail).toHaveAttribute("data-closed", "true");
    await expect(page.getByTestId("closed-banner")).toContainText("标为“已关闭”");
    await expect(page.getByTestId("directory-name")).toHaveText("Synthetic Gamma Closed");
    await expect(page.getByTestId("fact-scope")).toContainText("不在默认范围内");
    await expect(page.getByTestId("fact-timezone")).toContainText("不显示当地时间，也不按国家或坐标推断");
    await expect(page.getByTestId("fact-elevation")).toContainText("未提供");
    await expect(page.getByTestId("fact-scheduled")).toContainText("数据源标注：有");
    await expect(page.getByTestId("directory-detail-note")).toContainText("不代表这个机场有航线");
    await expectNoHorizontalScroll(page);
    // Back returns to the search it came from.
    await page.getByRole("button", { name: "返回列表" }).click();
    await expect(page).toHaveURL(/scope=all&q=gamma/);
    await expect(cards(page)).toHaveCount(1);
  });

  test("a record without codes keeps its other codes apart from IATA and ICAO", async ({ page }) => {
    await open(page, "/?dir=5");
    await expect(page.getByTestId("directory-name")).toHaveText("Synthetic Epsilon Field");
    await expect(page.getByTestId("no-codes")).toBeVisible();
    await expect(page.getByTestId("fact-iata")).toContainText("未提供");
    await expect(page.getByTestId("fact-icao")).toContainText("未提供");
    await expect(page.getByTestId("fact-other-codes")).toContainText("GPS 代码：ZSAA");
    await expect(page.getByTestId("fact-other-codes")).toContainText("不是 ICAO 代码");
  });

  test("links are only shown as links when they are https; a record can be opened by address with no search before it", async ({ page }) => {
    await open(page, "/?dir=1");
    await expect(page.getByTestId("directory-name")).toHaveText("Synthetic Alpha International");
    await expect(page.getByTestId("fact-home").getByRole("link")).toHaveAttribute("href", "https://synthetic.example/alpha");
    await expect(page.getByTestId("fact-home").getByRole("link")).toHaveAttribute("rel", /noopener/);
    await expect(page.getByTestId("fact-wikipedia").getByRole("link")).toHaveCount(0);
    await expect(page.getByTestId("fact-wikipedia")).toContainText("不是 https 地址");
    await expect(page.getByTestId("fact-position")).toContainText("1.5000° 北纬，2.5000° 东经");
    await expect(page.getByTestId("directory-source")).toContainText("仅用于测试");
    // No search came before this entry, so "back" opens the directory's own first page rather than leaving the app.
    await page.getByRole("button", { name: "返回列表" }).click();
    await expect(page).toHaveURL(/\?view=directory$/);
    await expect(cards(page)).toHaveCount(50);
  });

  test("an id the snapshot lacks is 'not found'; a malformed id is refused without a request", async ({ page }) => {
    const session = await open(page, "/?dir=999999");
    await expect(page.getByTestId("no-match")).toContainText("目录快照里没有编号“999999”的记录");
    await page.goto("/?dir=04");
    await expect(page.getByTestId("no-match")).toContainText("这个编号的格式不对");
    expect((await session.calls()).filter((c) => c.startsWith("GetDirectoryAirport:"))).toEqual([]);
  });

  test("a failed read is 'unavailable', not 'not found', and retries", async ({ page }) => {
    const session = await open(page, "/?view=directory&scope=all&q=gamma");
    await expect(cards(page)).toHaveCount(1);
    await session.fake({ failNext: 1 });
    await cards(page).first().click();
    await expect(page.getByTestId("unavailable")).toBeVisible();
    await expect(page.getByTestId("no-match")).toHaveCount(0);
    await page.getByRole("button", { name: "重试" }).click();
    await expect(page.getByTestId("directory-name")).toHaveText("Synthetic Gamma Closed");
  });
});

test.describe("anonymous", () => {
  test("the directory page only ever fetches its own static files (the BFF is not used by this synthetic build)", async ({ page }) => {
    const session = await open(page, "/?view=directory");
    await expect(cards(page).first()).toBeVisible();
    await page.getByTestId("directory-more").click();
    await page.waitForTimeout(200);
    const origin = new URL(page.url()).origin;
    expect(session.requests.filter((url) => !url.startsWith(origin))).toEqual([]);
  });

  test("closed and detail screens have no sideways scrolling", async ({ page }) => {
    await open(page, "/?view=directory&scope=all");
    await expect(cards(page).first()).toBeVisible();
    await expectNoHorizontalScroll(page);
    await page.goto("/?dir=3");
    await expect(page.getByTestId("directory-detail")).toBeVisible();
    await expectNoHorizontalScroll(page);
    await page.goto("/?view=directory&code=dup&field=iata");
    await expect(page.getByTestId("directory-candidates")).toBeVisible();
    await expectNoHorizontalScroll(page);
  });
});
