import { expect, test, type Page, type Request } from "@playwright/test";

// The global airport directory against the real chain, no mock anywhere (internal/e2e TestFlightBrowserChain): the
// ONE production build of the page (only VITE_API_BASE_URL set; the directory has no build switch), the real BFF's
// AirportDirectoryService, flight's signed gRPC and a version directory the real importer wrote
// (airportdirtest.Standard). The directory is found at run time, so the same build is driven through every backend
// state: the test front switches which real backend answers the API origin when a spec opens its control address
// (ready, not configured, a damaged version, an older BFF without the method, a reset connection, a probe that never
// answers). The browser is anonymous; a Cookie planted for the API host proves nothing of it is sent.
//
// The entry is ONE tab (机场 / 航司): the directory is that tab's source when the BFF says READY, and the 20-station
// pilot's when it says anything else. The pilot's own catalogue here is the importer's golden fixture (six airports),
// and none of its upstream ids is one the directory fixture publishes, so this chain has no pilot entry on a
// directory record: the honest default is exactly what is asserted below.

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

// The front keeps its mode across pages and contexts, so every spec leaves it on the ready backend — whichever
// spec ran before, and even one that failed midway.
test.afterEach(async ({ page }) => {
  await backend(page, "ready");
});

const probes = (seen: { api: Request[] }) => seen.api.filter((r) => r.url() === `${DIRECTORY}GetDirectoryInfo`);
const directoryReads = (seen: { api: Request[] }) => seen.api.filter((r) => /SearchDirectoryAirports|GetDirectoryAirport$/.test(r.url()));

test.describe("real BFF, one production build, run-time discovery", () => {
  test("ready: the entry answers from the directory after one probe, and the build holds no test data or hooks", async ({ page }) => {
    const scripts: Promise<string>[] = [];
    page.on("response", (response) => {
      if (response.url().startsWith(stack.flight) && /\.js(\?|$)/.test(response.url())) scripts.push(response.text());
    });
    const seen = await start(page);
    await expect(cards(page).first()).toBeVisible();
    // One airport tab, and it is the active one; no third tab in any state.
    await expect(page.getByTestId("nav-airports")).toHaveAttribute("aria-current", "page");
    await expect(page.getByTestId("nav-directory")).toHaveCount(0);
    await expect(page.getByTestId("airport-card")).toHaveCount(0);
    await page.getByTestId("nav-airlines").click();
    await expect(page.getByTestId("airline-card").first()).toBeVisible();
    await page.getByTestId("nav-airports").click();
    await expect(cards(page).first()).toBeVisible();
    expect(probes(seen)).toHaveLength(1);
    // What the browser loaded of the page itself (the chunks it fetched, including the lazy directory view): no
    // synthetic data, no test hook, no part of the data set.
    const texts = await Promise.all(scripts);
    expect(texts.length).toBeGreaterThan(1);
    for (const text of texts) expect(text).not.toMatch(/Synthetic |synthetic-snapshot|__flightFake|Alpha International|Bulk 0|Gamma Closed/);
  });

  test("not configured: the pilot answers the same tab, the range is said out loud, and a re-check switches it over", async ({ page }) => {
    await backend(page, "notconfigured");
    const seen = await start(page);
    await expect(page.getByTestId("pilot-scope")).toHaveAttribute("data-reason", "not_configured");
    await expect(page.getByTestId("pilot-scope")).toContainText("服务没有配置全球机场目录");
    await expect(page.getByTestId("pilot-scope")).toContainText("当前查询范围：20 站试点机场");
    await expect(page.getByTestId("airport-card")).toHaveCount(6);
    await expect(page.getByTestId("nav-directory")).toHaveCount(0);
    await page.getByTestId("nav-airlines").click();
    await expect(page.getByTestId("airline-card").first()).toBeVisible();
    await page.goto(`${stack.flight}/?scope=all&q=gamma`);
    await expect(page.getByTestId("pilot-scope")).toHaveAttribute("data-reason", "not_configured");
    await expect(page.getByTestId("pilot-scope-skipped")).toContainText("试点查询没有使用这些条件");
    await expect(page.getByTestId("unavailable")).toHaveCount(0);
    expect(directoryReads(seen)).toEqual([]);
    await backend(page, "ready");
    await page.getByTestId("pilot-scope-recheck").click();
    await expect(cards(page)).toHaveCount(1);
    await expect(page.getByTestId("pilot-scope")).toHaveCount(0);
  });

  test("a plain refresh follows the backend both ways", async ({ page }) => {
    await start(page);
    await expect(cards(page).first()).toBeVisible();
    await backend(page, "notconfigured");
    await page.reload();
    await expect(page.getByTestId("airport-card")).toHaveCount(6);
    await expect(page.getByTestId("pilot-scope")).toBeVisible();
    await backend(page, "ready");
    await page.reload();
    await expect(cards(page).first()).toBeVisible();
  });

  test("a directory that closes while the page is open: the next search falls back to the pilot, and a re-check returns", async ({ page }) => {
    for (const [mode, reason] of [
      ["notconfigured", "not_configured"],
      ["unavailable", "unavailable"],
      ["network", "probe_failed"],
    ] as const) {
      await backend(page, "ready");
      const seen = await start(page);
      await expect(cards(page).first()).toBeVisible();
      await backend(page, mode);
      await page.getByLabel("搜索机场").fill("international");
      await page.getByRole("button", { name: "查找" }).click();
      await expect(page.getByTestId("pilot-scope")).toHaveAttribute("data-reason", reason);
      await expect(page.getByTestId("airport-card").first()).toBeVisible();
      await expect(page.getByTestId("unavailable")).toHaveCount(0);
      expect(probes(seen)).toHaveLength(2);
      await backend(page, "ready");
      await page.getByTestId("pilot-scope-recheck").click();
      await expect(cards(page).first()).toBeVisible();
      await expect(page.getByLabel("搜索机场")).toHaveValue("international");
    }
  });

  test("a damaged version is 'unavailable' (not 'no results'), the pilot answers, and a retry after the fix recovers", async ({ page }) => {
    await backend(page, "unavailable");
    const seen = await start(page);
    await expect(page.getByTestId("pilot-scope")).toHaveAttribute("data-reason", "unavailable");
    await expect(page.getByTestId("pilot-scope")).toContainText("全球机场目录暂时不可用");
    await expect(page.getByTestId("airport-card")).toHaveCount(6);
    await expect(page.getByTestId("no-match")).toHaveCount(0);
    await expect(page.getByTestId("unavailable")).toHaveCount(0);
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
    await expect(page.getByTestId("pilot-scope")).toHaveAttribute("data-reason", "not_offered");
    await expect(page.getByTestId("pilot-scope")).toContainText("这个服务版本还没有提供全球机场目录");
    await expect(page.getByTestId("airport-card")).toHaveCount(6);
    await page.goto(`${stack.flight}/?dir=3`);
    await expect(page.getByTestId("directory-record-closed")).toHaveAttribute("data-reason", "not_offered");
    await expect(page.getByTestId("unavailable")).toHaveCount(0);
    expect(directoryReads(seen)).toEqual([]);
    await backend(page, "ready");
    await page.getByTestId("pilot-scope-recheck").click();
    await expect(page.getByTestId("directory-detail")).toBeVisible();
  });

  test("a network failure on the probe is said as a failed check and is never zero results; a retry recovers", async ({ page }) => {
    await backend(page, "network");
    await start(page);
    await expect(page.getByTestId("pilot-scope")).toHaveAttribute("data-reason", "probe_failed");
    await expect(page.getByTestId("airport-card")).toHaveCount(6);
    await expect(page.getByTestId("no-match")).toHaveCount(0);
    await page.goto(`${stack.flight}/?dir=3`);
    await expect(page.getByTestId("directory-record-closed")).toBeVisible();
    await expect(page.getByTestId("no-match")).toHaveCount(0);
    await backend(page, "ready");
    await page.getByTestId("pilot-scope-recheck").click();
    // The address was a directory record all along: once the directory answers, that record is what opens.
    await expect(page.getByTestId("directory-detail")).toBeVisible();
  });

  test("a probe that never answers holds nothing back and gives up by itself", async ({ page }) => {
    await backend(page, "stall");
    await start(page);
    // The pilot pages never wait for it.
    await page.goto(`${stack.flight}/?airport=HKG`);
    await expect(page.getByTestId("airport-detail")).toHaveAttribute("data-iata", "HKG", { timeout: 3_000 });
    // The one entry waits for its bound, then says the check timed out and answers from the pilot.
    await page.goto(`${stack.flight}/`);
    await expect(page.getByTestId("pilot-scope")).toHaveAttribute("data-reason", "probe_timeout", { timeout: 12_000 });
    await expect(page.getByTestId("pilot-scope")).toContainText("检查全球机场目录超时");
    await expect(page.getByTestId("airport-card")).toHaveCount(6);
    await expect(page.getByTestId("no-match")).toHaveCount(0);
  });
});

test.describe("real BFF, directory ready", () => {
  test("the directory answers the one tab, and the pilot's own pages are still there", async ({ page }) => {
    const seen = await start(page);
    await expect(cards(page).first()).toBeVisible();
    // The one box answers from the directory: its keyword condition for a name…
    await page.getByLabel("搜索机场").fill("gamma");
    await page.getByRole("button", { name: "查找" }).click();
    await expect(page).toHaveURL(/\?q=gamma$/);
    await expect(page.getByTestId("no-match")).toBeVisible();
    // …and its code condition for a code (the directory fixture holds the Z-codes, not the pilot's).
    await page.getByLabel("搜索机场").fill("zaaa");
    await page.getByRole("button", { name: "查找" }).click();
    await expect(page).toHaveURL(/\?code=ZAAA&field=icao$/);
    await expect(cards(page)).toHaveCount(1);
    await expect(cards(page).first()).toContainText("Alpha International");
    // The code does not narrow the search after it, and a bare ?q= with a code is that same code.
    await page.getByLabel("搜索机场").fill("alpha");
    await page.getByRole("button", { name: "查找" }).click();
    await expect(page).toHaveURL(/\?q=alpha$/);
    await expect(cards(page).first()).toContainText("Alpha International");
    await page.goto(`${stack.flight}/?q=zaaa`);
    await expect(cards(page)).toHaveCount(1);
    await expect(cards(page).first()).toContainText("Alpha International");
    // The pilot's own page is its own address, and it is untouched by the directory.
    await page.goto(`${stack.flight}/?airport=HKG`);
    await expect(page.getByTestId("airport-detail")).toHaveAttribute("data-iata", "HKG");
    await expect(page.getByTestId("airport-name")).toHaveText("Hong Kong International Airport");
    await page.getByTestId("nav-airports").click();
    await expect(cards(page).first()).toBeVisible();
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
    await start(page, "/");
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
    await start(page, "/?scope=all");
    await expect(page.getByTestId("directory-heading")).toHaveText(`全部类型：共 ${stack.directoryAll} 个匹配`);
    await page.goto(`${stack.flight}/?scope=all&q=gamma`);
    await expect(cards(page)).toHaveCount(1);
    await expect(cards(page).first()).toHaveAttribute("data-closed", "true");
    await expect(cards(page).first().getByTestId("type-badge")).toHaveText("已关闭");
    await expect(cards(page).first().getByTestId("outside-default")).toBeVisible();
    await page.goto(`${stack.flight}/?scope=all&q=delta`);
    await expect(cards(page).first().getByTestId("no-codes")).toHaveText("无 IATA / ICAO 代码");
    await expect(cards(page).first().getByTestId("type-badge")).toHaveText("直升机场");
    await page.goto(`${stack.flight}/?scope=all&q=waters`);
    await expect(cards(page).first().getByTestId("type-badge")).toHaveText("水上机场");
    // The same text in the default scope does not find the closed airport, and does not switch scope by itself.
    await page.goto(`${stack.flight}/?q=gamma`);
    await expect(page.getByTestId("no-match")).toBeVisible();
    await expect(cards(page)).toHaveCount(0);
  });

  test("every condition applies together, and a shared code lists both airports without picking one", async ({ page }) => {
    await start(page, "/?scope=all&country=ZZ&type=heliport");
    expect(await names(page)).toEqual(["Delta Heliport", "Hotel Heliport"]);
    await page.goto(`${stack.flight}/?scope=all&country=ZZ&region=ZZ-2&type=heliport`);
    expect(await names(page)).toEqual(["Hotel Heliport"]);
    await page.goto(`${stack.flight}/?scope=all&country=ZZ&region=ZZ-2&type=heliport&q=delta`);
    await expect(page.getByTestId("no-match")).toBeVisible();
    await page.goto(`${stack.flight}/?code=dup&field=iata`);
    await expect(cards(page)).toHaveCount(2);
    await expect(page.getByTestId("directory-candidates")).toContainText("代码“DUP”对应 2 个不同的机场");
    // A GPS code is not an ICAO code: ZAAA is Alpha's ICAO code and another airport's GPS code.
    await page.goto(`${stack.flight}/?scope=all&code=zaaa&field=icao`);
    expect(await names(page)).toEqual(["Alpha International"]);
  });

  test("the older ?view=directory links open the same directory", async ({ page }) => {
    await start(page, "/?view=directory&scope=all&q=gamma");
    await expect(cards(page)).toHaveCount(1);
    await expect(cards(page).first()).toHaveAttribute("data-closed", "true");
    await page.getByTestId("directory-card").click();
    await expect(page).toHaveURL(/\?dir=3$/);
    await expect(page.getByTestId("directory-detail")).toBeVisible();
  });

  test("detail by source id: a closed airport is marked, a missing id is the real not-found, nothing is invented", async ({ page }) => {
    await start(page, "/?dir=3");
    await expect(page.getByTestId("directory-detail")).toHaveAttribute("data-closed", "true");
    await expect(page.getByTestId("closed-banner")).toContainText("标为“已关闭”");
    await expect(page.getByTestId("directory-name")).toHaveText("Gamma Closed");
    await expect(page.getByTestId("fact-timezone")).toContainText("不显示当地时间");
    // The pilot fixture's six airports share no upstream id with this directory: no record claims a pilot page.
    await expect(page.getByTestId("directory-pilot-entry")).toHaveCount(0);
    await page.goto(`${stack.flight}/?dir=5`);
    await expect(page.getByTestId("no-codes")).toBeVisible();
    await expect(page.getByTestId("fact-other-codes")).toContainText("GPS 代码：EPS1");
    await page.goto(`${stack.flight}/?dir=999999`);
    await expect(page.getByTestId("no-match")).toContainText("目录快照里没有编号“999999”的记录");
    await expect(page.getByTestId("unavailable")).toHaveCount(0);
  });

  test("the pilot index is asked once, quietly, and never breaks the directory when it cannot answer", async ({ page }) => {
    const seen = await start(page, "/");
    await expect(cards(page).first()).toBeVisible();
    await page.getByTestId("directory-more").click();
    await expect(cards(page)).toHaveCount(100);
    const pilotLists = seen.api.filter((r) => r.url() === `${CATALOGUE}ListAirports`);
    expect(pilotLists.length).toBe(1);
    const headers = await pilotLists[0].allHeaders();
    expect(headers.cookie).toBeUndefined();
    expect(headers.authorization).toBeUndefined();
    await expect(page.getByTestId("pilot-detail-link")).toHaveCount(0);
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
    await start(page, "/");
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
  test("flight stopped: the entry says the check failed, which is not a no-match", async ({ page }) => {
    await start(page, "/");
    await expect(page.getByTestId("pilot-scope")).toHaveAttribute("data-reason", "probe_failed");
    await expect(page.getByTestId("no-match")).toHaveCount(0);
    await expect(cards(page)).toHaveCount(0);
    await page.goto(`${stack.flight}/?dir=3`);
    await expect(page.getByTestId("directory-record-closed")).toBeVisible();
    await expect(page.getByTestId("directory-detail")).toHaveCount(0);
    await expect(page.getByTestId("no-match")).toHaveCount(0);
  });
});
