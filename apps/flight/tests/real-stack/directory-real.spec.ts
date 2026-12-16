import { expect, test, type Page, type Request } from "@playwright/test";

// The global airport directory against the real chain, no mock anywhere (internal/e2e TestFlightBrowserChain): the
// ONE production build of the page (only VITE_API_BASE_URL set; the directory has no build switch), the real BFF's
// AirportDirectoryService, flight's signed gRPC and a version directory the real importer wrote
// (airportdirtest.Standard). The directory is found at run time, so the same build is driven through every backend
// state: the test front switches which real backend answers the API origin when a spec opens its control address
// (ready, not configured, a damaged version, an older BFF without the method, a reset connection, a probe that never
// answers). The browser is anonymous; a Cookie planted for the API host proves nothing of it is sent.

const stack = JSON.parse(process.env.FLIGHT_REAL_STACK ?? "{}") as {
    api: string;
  directoryAll: number;
  directoryPassenger: number;
};
const NOW = new Date("2026-12-10T08:00:00Z");
const DIRECTORY = `${stack.api}/api/bff.flight.v1.AirportDirectoryService/`;
const CATALOGUE = `${stack.api}/api/bff.flight.v1.AirportService/`;

const cards = (page: Page) => page.getByTestId("directory-card");
const ids = (page: Page) => cards(page).evaluateAll((els) => els.map((el) => el.getAttribute("data-source-id")));
const names = async (page: Page) => {
  await expect(cards(page).first()).toBeVisible();
  return cards(page).evaluateAll((els) => els.map((el) => el.querySelector(".text-card-title")?.textContent?.replace(/\s+/g, " ") ?? ""));
};

async function start(page: Page, path = "/") {
  const api: Request[] = [];
  const other: string[] = [];
  page.on("request", (request) => {
    const origin = new URL(request.url()).origin;
    if (origin === stack.api) api.push(request);
    else if (origin !== stack.flight) other.push(request.url());
  });
  await page.context().addCookies([{ name: "bff_session", value: "must-not-be-sent", url: stack.api }]);
  await page.clock.setFixedTime(NOW);
  await page.goto(`${stack.flight}${path}`);
  return { api, other };
}

type Mode = "ready" | "notconfigured" | "unavailable" | "old" | "network" | "stall";

/** Switches the backend the test front forwards the API origin to (no change to the page, its build or its variables). */
async function backend(page: Page, mode: Mode) {
  const control = await page.context().newPage();
  await control.goto(`${stack.api}/__e2e/mode?m=${mode}`);
  await expect(control.locator("body")).toContainText(`mode ${mode}`);
  await control.close();
}

test.afterEach(async ({ page }) => {
  await backend(page, "ready");
});

const probes = (seen: { api: Request[] }) => seen.api.filter((r) => r.url() === `${DIRECTORY}GetDirectoryInfo`);
const directoryReads = (seen: { api: Request[] }) => seen.api.filter((r) => /SearchDirectoryAirports|GetDirectoryAirport$/.test(r.url()));

test.describe("real BFF, one production build, run-time discovery", () => {
  test("ready: the entry opens by itself after one probe, and the build holds no test data or hooks", async ({ page }) => {
    const scripts: Promise<string>[] = [];
    page.on("response", (response) => {
      if (response.url().startsWith(stack.flight) && /\.js(\?|$)/.test(response.url())) scripts.push(response.text());
    });
    const seen = await start(page);
    await expect(page.getByTestId("nav-directory")).toHaveText("全部机场");
    await expect(page.getByTestId("airport-card")).toHaveCount(6);
    await page.getByTestId("nav-directory").click();
    await expect(cards(page).first()).toBeVisible();
    await page.getByTestId("nav-airlines").click();
    await page.getByTestId("nav-directory").click();
    await expect(cards(page).first()).toBeVisible();
    expect(probes(seen)).toHaveLength(1);
    // What the browser loaded of the page itself (the chunks it fetched, including the lazy directory view): no
    // synthetic data, no test hook, no part of the data set.
    const texts = await Promise.all(scripts);
    expect(texts.length).toBeGreaterThan(1);
    for (const text of texts) expect(text).not.toMatch(/Synthetic |synthetic-snapshot|__flightFake|Alpha International|Bulk 0|Gamma Closed/);
  });

  test("not configured: the entry is hidden and the pilot works; the deep link says so; switching the backend on needs only a re-check", async ({ page }) => {
    await backend(page, "notconfigured");
    const seen = await start(page);
    await expect(page.getByTestId("airport-card")).toHaveCount(6);
    await expect(page.getByTestId("nav-directory")).toHaveCount(0);
    await page.getByTestId("nav-airlines").click();
    await expect(page.getByTestId("airline-card").first()).toBeVisible();
    await page.goto(`${stack.flight}/?view=directory&scope=all&q=gamma`);
    await expect(page.getByTestId("directory-not-configured")).toContainText("全部机场目录暂未开放");
    await expect(page.getByTestId("unavailable")).toHaveCount(0);
    expect(directoryReads(seen)).toEqual([]);
    await backend(page, "ready");
    await page.getByRole("button", { name: "重新检查" }).click();
    await expect(cards(page)).toHaveCount(1);
    await expect(page.getByTestId("nav-directory")).toBeVisible();
  });

  test("a plain refresh follows the backend both ways", async ({ page }) => {
    await start(page);
    await expect(page.getByTestId("nav-directory")).toBeVisible();
    await backend(page, "notconfigured");
    await page.reload();
    await expect(page.getByTestId("airport-card")).toHaveCount(6);
    await expect(page.getByTestId("nav-directory")).toHaveCount(0);
    await backend(page, "ready");
    await page.reload();
    await expect(page.getByTestId("nav-directory")).toBeVisible();
  });

  test("a damaged version is 'unavailable' (not 'no results'), the pilot is untouched, and a retry after the fix recovers", async ({ page }) => {
    await backend(page, "unavailable");
    const seen = await start(page);
    await expect(page.getByTestId("airport-card")).toHaveCount(6);
    await expect(page.getByTestId("nav-directory")).toBeVisible();
    await page.getByTestId("nav-directory").click();
    await expect(page.getByTestId("directory-unavailable")).toContainText("全部机场目录服务暂时不可用");
    await expect(page.getByTestId("no-match")).toHaveCount(0);
    await expect(cards(page)).toHaveCount(0);
    expect(directoryReads(seen)).toEqual([]);
    await page.goto(`${stack.flight}/?airport=HKG`);
    await expect(page.getByTestId("airport-detail")).toHaveAttribute("data-iata", "HKG");
    await backend(page, "ready");
    await page.goto(`${stack.flight}/?dir=3`);
    await expect(page.getByTestId("directory-detail")).toBeVisible();
  });

  test("an older BFF without the method is 'not offered', which is not an outage", async ({ page }) => {
    await backend(page, "old");
    const seen = await start(page);
    await expect(page.getByTestId("airport-card")).toHaveCount(6);
    await expect(page.getByTestId("nav-directory")).toHaveCount(0);
    await page.goto(`${stack.flight}/?dir=3`);
    await expect(page.getByTestId("directory-not-configured")).toContainText("还没有提供全球机场目录");
    await expect(page.getByTestId("unavailable")).toHaveCount(0);
    expect(directoryReads(seen)).toEqual([]);
    await backend(page, "ready");
    await page.getByRole("button", { name: "重新检查" }).click();
    await expect(page.getByTestId("directory-detail")).toBeVisible();
  });

  test("a network failure on the probe hides the entry and is never zero results; a retry recovers", async ({ page }) => {
    await backend(page, "network");
    await start(page);
    await expect(page.getByTestId("airport-card")).toHaveCount(6);
    await expect(page.getByTestId("nav-directory")).toHaveCount(0);
    await page.goto(`${stack.flight}/?view=directory`);
    await expect(page.getByTestId("unavailable")).toContainText("全部机场目录服务暂时不可用");
    await expect(page.getByTestId("no-match")).toHaveCount(0);
    await backend(page, "ready");
    await page.getByRole("button", { name: "重试" }).click();
    await expect(cards(page).first()).toBeVisible();
  });

  test("a probe that never answers holds nothing back and gives up by itself", async ({ page }) => {
    await backend(page, "stall");
    await start(page);
    await expect(page.getByTestId("airport-card")).toHaveCount(6, { timeout: 3_000 });
    await page.getByLabel("搜索机场").fill("vhhh");
    await page.getByRole("button", { name: "查找" }).click();
    await expect(page.getByTestId("airport-detail")).toHaveAttribute("data-iata", "HKG");
    await expect(page.getByTestId("nav-directory")).toHaveCount(0);
    await page.goto(`${stack.flight}/?view=directory`);
    await expect(page.getByTestId("unavailable")).toContainText("暂时不可用", { timeout: 9_000 });
    await expect(page.getByTestId("no-match")).toHaveCount(0);
  });
});

test.describe("real BFF, directory ready", () => {
  test("a ready directory adds the tab; the pilot airports and HKG/VHHH are still there", async ({ page }) => {
    const seen = await start(page);
    await expect(page.getByTestId("nav-directory")).toHaveText("全部机场");
    await expect(page.getByTestId("airport-card")).toHaveCount(6);
    await page.getByLabel("搜索机场").fill("vhhh");
    await page.getByRole("button", { name: "查找" }).click();
    await expect(page.getByTestId("airport-detail")).toHaveAttribute("data-iata", "HKG");
    await expect(page.getByTestId("airport-name")).toHaveText("Hong Kong International Airport");
    await page.getByTestId("nav-airports").click();
    await page.getByTestId("nav-airlines").click();
    await expect(page.getByTestId("airline-card").first()).toBeVisible();
    // Anonymous, only the BFF's read methods, no Cookie, nothing from a third party.
    expect(seen.api.length).toBeGreaterThan(0);
    for (const request of seen.api) {
      expect(request.method()).toBe("POST");
      expect(request.url().startsWith(DIRECTORY) || request.url().startsWith(CATALOGUE) || request.url().startsWith(`${stack.api}/api/bff.flight.v1.AirlineService/`)).toBe(true);
      const headers = await request.allHeaders();
      expect(headers.cookie).toBeUndefined();
      expect(headers.authorization).toBeUndefined();
    }
    expect(seen.other).toEqual([]);
  });

  test("the default scope holds the scheduled large, medium and small airports only, and paging walks the list once", async ({ page }) => {
    await start(page, "/?view=directory");
    await expect(page.getByTestId("directory-heading")).toHaveText(`默认民航范围：共 ${stack.directoryPassenger} 个匹配`);
    await expect(cards(page)).toHaveCount(50);
    const first = await names(page);
    expect(first.slice(0, 3)).toEqual(["Alpha International", "Beta Regional", "Bulk 000"]);
    for (const out of ["Gamma", "Delta", "Epsilon", "Hotel", "Zürich"]) expect(first.join("|")).not.toContain(out);
    while ((await page.getByTestId("directory-more").count()) > 0) {
      const before = (await ids(page)).length;
      await page.getByTestId("directory-more").click();
      await expect.poll(async () => (await ids(page)).length).toBeGreaterThan(before);
    }
    const all = await ids(page);
    expect(all).toHaveLength(stack.directoryPassenger);
    expect(new Set(all).size).toBe(stack.directoryPassenger);
    await expect(page.getByTestId("directory-end")).toBeVisible();
    expect(page.url()).not.toMatch(/token/i);
  });

  test("the all-types scope finds the closed, heliport, seaplane and code-less records, and says so", async ({ page }) => {
    await start(page, `/?view=directory&scope=all`);
    await expect(page.getByTestId("directory-heading")).toHaveText(`全部类型：共 ${stack.directoryAll} 个匹配`);
    await page.goto(`${stack.flight}/?view=directory&scope=all&q=gamma`);
    await expect(cards(page)).toHaveCount(1);
    await expect(cards(page).first()).toHaveAttribute("data-closed", "true");
    await expect(cards(page).first().getByTestId("type-badge")).toHaveText("已关闭");
    await expect(cards(page).first().getByTestId("outside-default")).toBeVisible();
    await page.goto(`${stack.flight}/?view=directory&scope=all&q=delta`);
    await expect(cards(page).first().getByTestId("no-codes")).toHaveText("无 IATA / ICAO 代码");
    await expect(cards(page).first().getByTestId("type-badge")).toHaveText("直升机场");
    await page.goto(`${stack.flight}/?view=directory&scope=all&q=waters`);
    await expect(cards(page).first().getByTestId("type-badge")).toHaveText("水上机场");
    // The same text in the default scope does not find the closed airport, and does not switch scope by itself.
    await page.goto(`${stack.flight}/?view=directory&q=gamma`);
    await expect(page.getByTestId("no-match")).toBeVisible();
    await expect(cards(page)).toHaveCount(0);
  });

  test("every condition applies together, and a shared code lists both airports without picking one", async ({ page }) => {
    await start(page, "/?view=directory&scope=all&country=ZZ&type=heliport");
    expect(await names(page)).toEqual(["Delta Heliport", "Hotel Heliport"]);
    await page.goto(`${stack.flight}/?view=directory&scope=all&country=ZZ&region=ZZ-2&type=heliport`);
    expect(await names(page)).toEqual(["Hotel Heliport"]);
    await page.goto(`${stack.flight}/?view=directory&scope=all&country=ZZ&region=ZZ-2&type=heliport&q=delta`);
    await expect(page.getByTestId("no-match")).toBeVisible();
    await page.goto(`${stack.flight}/?view=directory&code=dup&field=iata`);
    await expect(cards(page)).toHaveCount(2);
    await expect(page.getByTestId("directory-candidates")).toContainText("代码“DUP”对应 2 个不同的机场");
    // A GPS code is not an ICAO code: ZAAA is Alpha's ICAO code and another airport's GPS code.
    await page.goto(`${stack.flight}/?view=directory&scope=all&code=zaaa&field=icao`);
    expect(await names(page)).toEqual(["Alpha International"]);
  });

  test("detail by source id: a closed airport is marked, a missing id is the real not-found, nothing is invented", async ({ page }) => {
    await start(page, "/?dir=3");
    await expect(page.getByTestId("directory-detail")).toHaveAttribute("data-closed", "true");
    await expect(page.getByTestId("closed-banner")).toContainText("标为“已关闭”");
    await expect(page.getByTestId("directory-name")).toHaveText("Gamma Closed");
    await expect(page.getByTestId("fact-timezone")).toContainText("不显示当地时间");
    await page.goto(`${stack.flight}/?dir=5`);
    await expect(page.getByTestId("no-codes")).toBeVisible();
    await expect(page.getByTestId("fact-other-codes")).toContainText("GPS 代码：EPS1");
    await page.goto(`${stack.flight}/?dir=999999`);
    await expect(page.getByTestId("no-match")).toContainText("目录快照里没有编号“999999”的记录");
    await expect(page.getByTestId("unavailable")).toHaveCount(0);
  });

  test("a page token the real service rejects goes back to the first page as an expired token, not as an outage", async ({ page }) => {
    // The token is real; the request that carries it is altered so the real service finds it belongs to another query.
    let altered = 0;
    await page.route(`${DIRECTORY}SearchDirectoryAirports`, async (route) => {
      const body = JSON.parse(route.request().postData() ?? "{}") as Record<string, unknown>;
      if (typeof body.pageToken === "string" && body.pageToken !== "") {
        altered++;
        body.query = "something else";
        await route.continue({ postData: JSON.stringify(body) });
      } else {
        await route.continue();
      }
    });
    await start(page, "/?view=directory");
    await expect(cards(page)).toHaveCount(50);
    await page.getByTestId("directory-more").click();
    await expect(page.getByTestId("directory-expired")).toContainText("翻页令牌已失效");
    expect(altered).toBe(1);
    await expect(cards(page)).toHaveCount(50);
    await expect(page.getByTestId("unavailable")).toHaveCount(0);
    await expect(page.getByTestId("no-match")).toHaveCount(0);
  });
});

test.describe("real BFF with flight stopped", () => {
  test("flight stopped: the directory says the service is unavailable, which is not a no-match", async ({ page }) => {
    await start(page, "/?view=directory&scope=all");
    await expect(page.getByTestId("unavailable")).toContainText("暂时不可用");
    await expect(page.getByTestId("no-match")).toHaveCount(0);
    await expect(cards(page)).toHaveCount(0);
    await expect(page.getByTestId("nav-directory")).toHaveCount(0);
    await page.goto(`${stack.flight}/?dir=3`);
    await expect(page.getByTestId("directory-detail")).toHaveCount(0);
    await expect(page.getByTestId("no-match")).toHaveCount(0);
  });
});
