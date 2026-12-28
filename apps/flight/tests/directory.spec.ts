import { expect, test, type Page } from "@playwright/test";
import { expectNoHorizontalScroll, open } from "./support";

// The global airport directory (docs/flight/airport-directory.md, docs/flight/web.md) as the ONE airport entry's
// source when the BFF reports it READY (mock: the synthetic service steered through window.__flightFake). Only the
// page's own rules are under test here; the discovery states (not configured, unavailable, an older BFF, a failed or
// timed-out probe) are in directory-discovery.spec.ts, and the real BFF chain in internal/e2e.
//
// The synthetic directory has 128 airports in the default scope (large, medium and small with the source's
// scheduled-service flag) and 137 records in all: a closed airport, heliports, a seaplane base, airports without any
// IATA/ICAO code, two airports sharing the code DUP, an airport whose GPS code equals another's ICAO code, and the
// records that exercise the pilot link (the same source id as the pilot's HKG, the pilot's name with another id, the
// pilot's IATA code with another id, the pilot's ICAO code as another record's ident, and a closed record on the
// pilot's SZX id).

const DEFAULT_TOTAL = 128;
const ALL_TOTAL = 137;

const cards = (page: Page) => page.getByTestId("directory-card");
const ids = (page: Page) => cards(page).evaluateAll((els) => els.map((el) => el.getAttribute("data-source-id")));
/** The card titles, once the list has answered (the first card visible is what says it has). */
const names = async (page: Page) => {
  await expect(cards(page).first()).toBeVisible();
  return cards(page).evaluateAll((els) => els.map((el) => el.querySelector(".text-card-title")?.textContent ?? ""));
};

async function submit(page: Page) {
  await page.getByRole("button", { name: "查找" }).click();
}

async function openAll(page: Page) {
  await page.getByRole("radio", { name: "全部类型" }).check({ force: true });
}

test.describe("entry", () => {
  test("READY answers the airport entry with the directory: no second airport tab, no pilot list beside it", async ({ page }) => {
    await open(page, "/");
    await expect(page.getByTestId("nav-airports")).toHaveAttribute("aria-current", "page");
    await expect(page.getByTestId("nav-airlines")).toBeVisible();
    await expect(page.getByTestId("nav-directory")).toHaveCount(0);
    await expect(cards(page).first()).toBeVisible();
    // The pilot list is not mixed into the page, and the pilot's own codes are not in it as a separate block.
    await expect(page.getByTestId("airport-card")).toHaveCount(0);
    await expectNoHorizontalScroll(page);
  });

  test("the pilot lookups, HKG and VHHH, peers and the other pages are the same as without the directory", async ({ page }) => {
    await open(page, "/?airport=VHHH");
    await expect(page.getByTestId("airport-detail")).toHaveAttribute("data-iata", "HKG");
    await expect(page).toHaveURL(/\?airport=HKG$/);
    await expect(page.getByTestId("peer-airports")).toBeVisible();
    await page.getByTestId("nav-airports").click();
    await expect(cards(page).first()).toBeVisible();
    await page.getByLabel("搜索机场").fill("hong");
    await page.getByRole("button", { name: "查找" }).click();
    // "hong" is four letters, so it is a code first; the directory holds none, and it says so honestly (not "no such
    // airport" and not an empty page) with the one-click fallback the pilot's own box has always done implicitly.
    await expect(page.getByTestId("no-match")).toBeVisible();
    await page.getByTestId("try-as-text").click();
    // The address says it is a keyword (a bare ?q=hong is the box, where it is a code first).
    await expect(page).toHaveURL(/\?scope=passenger&q=HONG$/);
    await expect(page.locator('[data-source-id="26535"]')).toContainText("Synthetic Hong Kong International Airport");
    await expect(page.getByTestId("directory-card")).toHaveCount(3);
  });

  test("the entry's own box searches the directory, and the address is a clean root address", async ({ page }) => {
    await open(page, "/");
    await expect(cards(page).first()).toBeVisible();
    await page.getByLabel("搜索机场").fill("tokyo");
    await page.getByRole("button", { name: "查找" }).click();
    await expect(page).toHaveURL(/\?q=tokyo$/);
    await expect(cards(page)).toHaveCount(1);
    await expect(cards(page).first()).toContainText("Synthetic Tokyo Haneda");
  });

  test("a code typed in the one box is searched as a code, not as a name", async ({ page }) => {
    const session = await open(page, "/");
    await expect(cards(page).first()).toBeVisible();
    await page.getByLabel("搜索机场").fill("vhhh");
    await page.getByRole("button", { name: "查找" }).click();
    // Four letters are an ICAO code: the directory's code condition, not its keyword condition (which never looks at codes).
    await expect(page).toHaveURL(/\?code=VHHH&field=icao$/);
    await expect(cards(page)).toHaveCount(1);
    await expect(cards(page).first()).toHaveAttribute("data-source-id", "26535");
    const last = (await session.calls()).filter((c) => c.startsWith("SearchDirectoryAirports")).at(-1);
    expect(last).toContain('["passenger","","","","","VHHH","icao"]');
    // A code typed in the code field itself still wins over the box.
    await page.getByLabel("机场代码").fill("SCC");
    await page.getByLabel("搜索机场").fill("hkg");
    await page.getByRole("button", { name: "查找" }).click();
    await expect(page).toHaveURL(/\?q=hkg&code=SCC$/);
  });
});

test.describe("one search after another", () => {
  const box = (page: Page) => page.getByLabel("搜索机场");
  const codeField = (page: Page) => page.getByLabel("机场代码");
  const find = async (page: Page, text: string) => {
    await box(page).fill(text);
    await submit(page);
  };

  test("a code never narrows the search after it: another code, a name, or the same code again", async ({ page }) => {
    await open(page, "/");
    await find(page, "HKG");
    await expect(page).toHaveURL(/\?code=HKG&field=iata$/);
    expect(await ids(page)).toEqual(["26535"]);
    // The code is still what the one box says; the code field holds only what is typed there.
    await expect(box(page)).toHaveValue("HKG");
    await expect(codeField(page)).toHaveValue("");
    await submit(page);
    await expect(page).toHaveURL(/\?code=HKG&field=iata$/);
    await expect(cards(page)).toHaveCount(1);
    await find(page, "SBB");
    await expect(page).toHaveURL(/\?code=SBB&field=iata$/);
    await expect(cards(page).first()).toContainText("Synthetic Beta Regional");
    await find(page, "tokyo");
    await expect(page).toHaveURL(/\?q=tokyo$/);
    await expect(cards(page).first()).toContainText("Synthetic Tokyo Haneda");
  });

  test("a code found only in all types is found by widening the scope in the form", async ({ page }) => {
    await open(page, "/");
    await find(page, "SCC");
    await expect(page.getByTestId("no-match")).toBeVisible();
    await openAll(page);
    await submit(page);
    await expect(page).toHaveURL(/\?scope=all&code=SCC&field=iata$/);
    await expect(cards(page).first()).toContainText("Synthetic Gamma Closed");
  });

  test("Back, Forward and a reload put the code back in the box, and take it out again", async ({ page }) => {
    await open(page, "/");
    await expect(cards(page)).toHaveCount(50);
    await find(page, "HKG");
    await expect(cards(page)).toHaveCount(1);
    await page.goBack();
    await expect(cards(page)).toHaveCount(50);
    await expect(box(page)).toHaveValue("");
    await page.goForward();
    await expect(cards(page)).toHaveCount(1);
    await expect(box(page)).toHaveValue("HKG");
    await page.reload();
    await expect(box(page)).toHaveValue("HKG");
    await expect(codeField(page)).toHaveValue("");
    await find(page, "SBB");
    await expect(cards(page).first()).toContainText("Synthetic Beta Regional");
  });

  test("a code typed in the code field stays there after the search", async ({ page }) => {
    await open(page, "/");
    await expect(cards(page).first()).toBeVisible();
    await codeField(page).fill("SBB");
    await page.getByLabel("代码类型").selectOption("iata");
    await submit(page);
    await expect(page).toHaveURL(/\?code=SBB&field=iata$/);
    await expect(cards(page)).toHaveCount(1);
    await expect(codeField(page)).toHaveValue("SBB");
    await expect(box(page)).toHaveValue("");
  });

  test("a code in a bare ?q= address is a code, and the address is left alone", async ({ page }) => {
    for (const code of ["HKG", "vhhh"]) {
      await open(page, `/?q=${code}`);
      await expect(cards(page)).toHaveCount(1);
      expect(await ids(page)).toEqual(["26535"]);
      await expect(box(page)).toHaveValue(code);
      await expect(page).toHaveURL(new RegExp(`\\?q=${code}$`));
    }
  });

  test("\"search it as a name\" searches the code it names, whatever was in the box", async ({ page }) => {
    // Straight from an address, after another search, and with a condition added afterwards.
    await open(page, "/?code=HONG");
    await page.getByTestId("try-as-text").click();
    await expect(cards(page)).toHaveCount(3);
    await open(page, "/");
    await find(page, "tokyo");
    await expect(cards(page)).toHaveCount(1);
    await find(page, "hong");
    await expect(page.getByTestId("try-as-text")).toContainText("HONG");
    await page.getByTestId("try-as-text").click();
    await expect(cards(page)).toHaveCount(3);
    await openAll(page);
    await submit(page);
    await expect(page).toHaveURL(/\?scope=all&q=HONG$/);
    await expect(cards(page)).toHaveCount(4);
    await page.reload();
    await expect(cards(page)).toHaveCount(4);
  });
});

test.describe("default scope and paging", () => {
  test("the first page holds the default passenger scope only, in a stable order, with the scope said out loud", async ({ page }) => {
    await open(page, "/");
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
    const session = await open(page, "/");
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
    // The page token never reaches the address.
    expect(page.url()).not.toContain("synthetic-snapshot");
    expect((await session.calls()).filter((c) => c.startsWith("SearchDirectoryAirports"))).toHaveLength(3);
    await expectNoHorizontalScroll(page);
  });

  test("a failed next page keeps what is shown and can be retried", async ({ page }) => {
    const session = await open(page, "/");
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
    const session = await open(page, "/");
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
    const session = await open(page, "/");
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
    await open(page, "/");
    await page.getByLabel("搜索机场").fill("gamma");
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
    await open(page, "/?scope=all&q=synthetic%20delta");
    await expect(cards(page)).toHaveCount(1);
    await expect(cards(page).first().getByTestId("no-codes")).toHaveText("无 IATA / ICAO 代码");
    await expect(cards(page).first().getByTestId("type-badge")).toHaveText("直升机场");
    await page.goto("/?scope=all&q=seaplane");
    await expect(cards(page).first().getByTestId("type-badge")).toHaveText("水上机场");
    await expect(page.getByTestId("directory-heading")).toHaveText("全部类型：共 1 个匹配");
  });

  test("the whole list in all types holds every record once", async ({ page }) => {
    await open(page, "/?scope=all");
    await expect(page.getByTestId("directory-heading")).toHaveText(`全部类型：共 ${ALL_TOTAL} 个匹配`);
    for (let n = 50; n < ALL_TOTAL; n += 50) {
      await page.getByTestId("directory-more").click();
      await expect(cards(page)).toHaveCount(Math.min(n + 50, ALL_TOTAL));
    }
    expect(new Set(await ids(page)).size).toBe(ALL_TOTAL);
    await expect(cards(page).and(page.locator('[data-closed="true"]'))).toHaveCount(3);
  });
});

test.describe("conditions apply together", () => {
  test("country, type and text intersect, in both scopes", async ({ page }) => {
    const session = await open(page, "/?scope=all&country=JP&type=heliport");
    await expect(cards(page)).toHaveCount(1);
    expect(await names(page)).toEqual(["Synthetic Tokyo Water Heliport"]);
    // The request carried every condition (the fake's log is per page load, so it is read before moving on).
    const searches = (await session.calls()).filter((c) => c.startsWith("SearchDirectoryAirports"));
    expect(searches).toHaveLength(1);
    expect(searches[0]).toContain('["all","","JP","","heliport","","any"]');
    // The same country in the default scope has the one airport that is in it; the heliport is not.
    await page.goto("/?country=JP");
    await expect(cards(page)).toHaveCount(1);
    expect(await names(page)).toEqual(["Synthetic Tokyo Haneda"]);
    await page.goto("/?country=JP&type=heliport");
    await expect(page.getByTestId("no-match")).toBeVisible();
    await page.goto("/?scope=all&country=JP&q=closed");
    expect(await names(page)).toEqual(["Synthetic Tokyo Closed Strip"]);
    await page.goto("/?scope=all&country=ZZ&region=ZZ-2&type=small_airport");
    expect(await names(page)).toEqual(["Synthetic Epsilon Field"]);
  });

  test("the form sends every field, normalised, and the address keeps them without the older view", async ({ page }) => {
    const session = await open(page, "/");
    await expect(cards(page).first()).toBeVisible();
    await page.getByLabel("搜索机场").fill("  tokyo   ");
    await page.getByLabel("国家或地区代码").fill("jp");
    await openAll(page);
    await page.getByLabel("机场类型").selectOption("closed");
    await submit(page);
    await expect(page).toHaveURL(/\?scope=all&q=tokyo&country=JP&type=closed$/);
    expect(await names(page)).toEqual(["Synthetic Tokyo Closed Strip"]);
    const last = (await session.calls()).filter((c) => c.startsWith("SearchDirectoryAirports")).at(-1);
    expect(last).toContain('["all","tokyo","JP","","closed","","any"]');
  });

  test("a code shared by two airports lists both as candidates and picks neither", async ({ page }) => {
    await open(page, "/?code=dup&field=iata");
    await expect(cards(page)).toHaveCount(2);
    expect(await names(page)).toEqual(["Synthetic Dup One", "Synthetic Dup Two"]);
    await expect(page.getByTestId("directory-candidates")).toContainText("代码“DUP”对应 2 个不同的机场");
    await expect(page.getByTestId("directory-candidates")).toContainText("没有替你选其中一个");
  });

  test("a GPS code is not an ICAO code", async ({ page }) => {
    await open(page, "/?scope=all&code=ZSAA&field=icao");
    await expect(cards(page)).toHaveCount(1);
    expect(await names(page)).toEqual(["Synthetic Alpha International"]);
    await expect(page.getByTestId("directory-candidates")).toHaveCount(0);
  });

  test("an invalid condition is explained and never sent", async ({ page }) => {
    const session = await open(page, "/");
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

  test("Back and Forward restore earlier conditions, and the box follows them", async ({ page }) => {
    await open(page, "/");
    await expect(cards(page).first()).toBeVisible();
    await page.getByLabel("搜索机场").fill("tokyo");
    await submit(page);
    await expect(cards(page)).toHaveCount(1);
    await page.goBack();
    await expect(cards(page)).toHaveCount(50);
    await expect(page.getByLabel("搜索机场")).toHaveValue("");
    await page.goForward();
    await expect(cards(page)).toHaveCount(1);
    await expect(page.getByLabel("搜索机场")).toHaveValue("tokyo");
  });
});

test.describe("detail by source id", () => {
  test("a closed airport's page is plainly marked, and unknown values are written out", async ({ page }) => {
    await open(page, "/?scope=all&q=gamma");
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
    // No search came before this entry, so "back" opens the airport entry's own first page rather than leaving the app.
    await page.getByRole("button", { name: "返回列表" }).click();
    await expect(page).toHaveURL(/\/$/);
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
    const session = await open(page, "/?scope=all&q=gamma");
    await expect(cards(page)).toHaveCount(1);
    await session.fake({ failNext: 1 });
    await cards(page).first().click();
    await expect(page.getByTestId("unavailable")).toBeVisible();
    await expect(page.getByTestId("no-match")).toHaveCount(0);
    await page.getByRole("button", { name: "重试" }).click();
    await expect(page.getByTestId("directory-name")).toHaveText("Synthetic Gamma Closed");
  });
});

test.describe("the pilot page entry", () => {
  test("a record with the pilot's source id offers its pilot page, and that page is the pilot's own", async ({ page }) => {
    await open(page, "/?q=synthetic%20hong%20kong%20international%20airport");
    // Two records share the pilot's name: only the one with the pilot's source id (26535) links.
    await expect(cards(page)).toHaveCount(2);
    const linked = page.locator('[data-source-id="26535"]');
    await expect(linked.getByTestId("pilot-detail-link")).toHaveAttribute("href", "/?airport=HKG");
    await expect(page.locator('[data-source-id="910001"]').getByTestId("pilot-detail-link")).toHaveCount(0);
    await linked.getByTestId("pilot-detail-link").click();
    await expect(page).toHaveURL(/\?airport=HKG$/);
    await expect(page.getByTestId("airport-detail")).toHaveAttribute("data-iata", "HKG");
    await expect(page.getByTestId("peer-airports")).toBeVisible();
    await expect(page.getByTestId("official-link")).toBeVisible();
    // Back returns to the directory results it came from.
    await page.goBack();
    await expect(cards(page)).toHaveCount(2);
    // So does the page's own button: the link opened inside the app.
    await linked.getByTestId("pilot-detail-link").click();
    await expect(page.getByTestId("airport-detail")).toHaveAttribute("data-iata", "HKG");
    await page.getByRole("button", { name: "返回搜索" }).click();
    await expect(page).toHaveURL(/\?q=synthetic/);
    await expect(cards(page)).toHaveCount(2);
  });

  test("a shared code or the pilot's ICAO ident is never enough: no link", async ({ page }) => {
    // 910002 reuses HKG as its IATA code; 910003 has VHHH as its ident. Neither shares the pilot's source id.
    await open(page, "/?scope=all&code=hkg&field=iata");
    await expect(page.locator('[data-source-id="910002"]')).toBeVisible();
    await expect(page.locator('[data-source-id="910002"]').getByTestId("pilot-detail-link")).toHaveCount(0);
    await page.goto("/?scope=all&code=vhhh");
    await expect(page.locator('[data-source-id="910003"]')).toBeVisible();
    await expect(page.locator('[data-source-id="910003"]').getByTestId("pilot-detail-link")).toHaveCount(0);
    // The pilot's own record is in that result too, and it is the only one with the entry.
    await expect(page.locator('[data-source-id="26535"]').getByTestId("pilot-detail-link")).toHaveAttribute("href", "/?airport=HKG");
  });

  test("a closed record never offers the pilot page, even on the pilot's source id", async ({ page }) => {
    // 27198 is the pilot's SZX and a closed strip in the directory.
    await open(page, "/?dir=27198");
    await expect(page.getByTestId("directory-detail")).toHaveAttribute("data-closed", "true");
    await expect(page.getByTestId("directory-pilot-entry")).toHaveCount(0);
  });

  test("the detail page offers the pilot page for the same record, with what it holds said honestly", async ({ page }) => {
    await open(page, "/?dir=26535");
    const entry = page.getByTestId("directory-pilot-entry");
    await expect(entry).toContainText("这个机场也在 20 站试点目录里");
    await expect(entry).toContainText("按上游源编号（source id）与试点目录的记录精确匹配");
    // No map in this build: the wording must not promise one.
    await expect(entry).toContainText("已核对的时区与当地时间、同城 / 区域机场、官方出港板");
    await expect(entry).not.toContainText("地图");
    await expect(entry.getByTestId("pilot-detail-link")).toHaveAttribute("href", "/?airport=HKG");
    await entry.getByTestId("pilot-detail-link").click();
    await expect(page).toHaveURL(/\?airport=HKG$/);
    await expect(page.getByTestId("airport-detail")).toHaveAttribute("data-iata", "HKG");
  });

  test("a record the pilot does not hold has no pilot entry anywhere", async ({ page }) => {
    await open(page, "/?dir=1");
    await expect(page.getByTestId("directory-detail")).toBeVisible();
    await expect(page.getByTestId("directory-pilot-entry")).toHaveCount(0);
    await expect(page.getByTestId("pilot-detail-link")).toHaveCount(0);
    await page.goto("/?q=synthetic%20alpha");
    await expect(cards(page)).toHaveCount(1);
    await expect(page.getByTestId("pilot-detail-link")).toHaveCount(0);
  });

  test("a pilot service that is down changes nothing about the directory", async ({ page }) => {
    const session = await open(page, "/?q=synthetic%20hong%20kong%20international%20airport", { pilotDown: true });
    // The directory's own results, paging and details are untouched, and no error banner appears.
    await expect(cards(page)).toHaveCount(2);
    await expect(page.getByTestId("unavailable")).toHaveCount(0);
    await expect(page.getByTestId("pilot-scope")).toHaveCount(0);
    await expect(page.getByTestId("pilot-detail-link")).toHaveCount(0);
    await cards(page).first().click();
    await expect(page.getByTestId("directory-detail")).toBeVisible();
    await expect(page.getByTestId("directory-pilot-entry")).toHaveCount(0);
    await expect(page.getByTestId("unavailable")).toHaveCount(0);
    // It asked the pilot once, quietly, and the directory never asked again.
    expect((await session.calls()).filter((c) => c === "ListAirports:")).toHaveLength(1);
  });

  test("the pilot index is asked for once, and only while the directory is open", async ({ page }) => {
    const session = await open(page, "/");
    await expect(cards(page).first()).toBeVisible();
    await page.getByTestId("directory-more").click();
    await expect(cards(page)).toHaveCount(100);
    await cards(page).nth(0).click();
    await expect(page.getByTestId("directory-detail")).toBeVisible();
    expect((await session.calls()).filter((c) => c === "ListAirports:")).toHaveLength(1);
    // Leaving the directory and coming back reuses it, even when the pilot service has failed since.
    await session.fake({ pilotDown: true });
    await page.getByTestId("nav-airlines").click();
    await expect(page.getByTestId("airline-card").first()).toBeVisible();
    await page.getByTestId("nav-airports").click();
    await page.getByLabel("搜索机场").fill("HKG");
    await submit(page);
    await expect(page.getByTestId("pilot-detail-link")).toHaveCount(1);
    expect((await session.calls()).filter((c) => c === "ListAirports:")).toHaveLength(1);
    // A pilot page or an airline page never asks for the index.
    await open(page, "/?airport=HKG");
    await expect(page.getByTestId("airport-detail")).toBeVisible();
    await open(page, "/?view=airlines");
    await expect(page.getByTestId("airline-card").first()).toBeVisible();
  });
});

test.describe("anonymous", () => {
  test("the directory page only ever fetches its own static files (the BFF is not used by this synthetic build)", async ({ page }) => {
    const session = await open(page, "/");
    await expect(cards(page).first()).toBeVisible();
    await page.getByTestId("directory-more").click();
    await page.waitForTimeout(200);
    const origin = new URL(page.url()).origin;
    expect(session.requests.filter((url) => !url.startsWith(origin))).toEqual([]);
  });

  test("closed and detail screens have no sideways scrolling", async ({ page }) => {
    await open(page, "/?scope=all");
    await expect(cards(page).first()).toBeVisible();
    await expectNoHorizontalScroll(page);
    await page.goto("/?dir=3");
    await expect(page.getByTestId("directory-detail")).toBeVisible();
    await expectNoHorizontalScroll(page);
    await page.goto("/?code=dup&field=iata");
    await expect(page.getByTestId("directory-candidates")).toBeVisible();
    await expectNoHorizontalScroll(page);
    await page.goto("/?dir=26535");
    await expect(page.getByTestId("directory-pilot-entry")).toBeVisible();
    await expectNoHorizontalScroll(page);
  });
});
