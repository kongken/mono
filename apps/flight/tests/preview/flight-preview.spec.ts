import { expect, test, type Page, type Request } from "@playwright/test";

// The preview acceptance (docs/flight/preview.md), started by internal/e2e TestFlightPreviewAcceptance: the real
// `flight` binary on the REAL open airport catalogue (OurAirports, via scripts/flight-preview-catalog.sh), the real
// BFF with the preview overlay's settings, and the page built for the BFF's absolute address. Nothing is mocked.
// The expected values below come from the catalogue file itself, not from this spec, so a different snapshot of the
// open data still passes while a wrong value does not. The browser is anonymous.

interface Airport {
  iata_code: string;
  icao_code: string;
  name: string;
  latitude_deg: number;
  longitude_deg: number;
  timezone: string;
}
const stack = JSON.parse(process.env.FLIGHT_PREVIEW_STACK ?? "{}") as {
  web: string;
  api: string;
  other: string;
  catalog: {
    license: string;
    version: string | null;
    snapshotDate: string | null;
    retrievedAt: string | null;
    sha256: string;
    codes: string[];
    hkg: Airport;
  };
};
const NOW = new Date("2026-12-10T08:00:00Z"); // 16:00 in Hong Kong (UTC+8, no daylight saving)
const HKG_PAGE = "https://www.hongkongairport.com/en/flights/departures/passenger.page";
const METHODS = /\/api\/bff\.flight\.v1\.AirportService\/(GetAirport|ListAirports)$/;

async function start(page: Page, origin: string, path = "/") {
  const api: Request[] = [];
  // The page's run-time probe of the global airport directory (one anonymous GetDirectoryInfo per load). The preview
  // has no directory configured, so the one airport entry answers from the 20-station pilot and says why; these specs
  // are about the airport methods.
  const probe: Request[] = [];
  const failed: string[] = [];
  const other: string[] = [];
  page.on("request", (request) => {
    const o = new URL(request.url()).origin;
    if (o === stack.api && request.url() === `${stack.api}/api/bff.flight.v1.AirportDirectoryService/GetDirectoryInfo`) probe.push(request);
    else if (o === stack.api) api.push(request);
    else if (o !== origin) other.push(request.url());
  });
  page.on("requestfailed", (request) => failed.push(request.url()));
  // A session Cookie for the API host: it must never be sent, because every call is `credentials: omit`.
  await page.context().addCookies([{ name: "bff_session", value: "must-not-be-sent", url: stack.api }]);
  await page.clock.setFixedTime(NOW);
  await page.goto(`${origin}${path}`);
  return { api, probe, failed, other };
}

async function search(page: Page, text: string) {
  await page.getByLabel("搜索机场").fill(text);
  await page.getByRole("button", { name: "查找" }).click();
}

const degrees = (value: number) => Math.abs(value).toFixed(4);

test.describe("preview, flight running", () => {
  test("the open catalogue's six pilot airports are listed, with no test-mode banner", async ({ page }) => {
    const seen = await start(page, stack.web);
    // The preview has no global directory configured: the one airport entry answers from the pilot and says why.
    await expect(page.getByTestId("pilot-scope")).toHaveAttribute("data-reason", "not_configured");
    await expect(page.getByTestId("pilot-scope")).toContainText("当前查询范围：20 站试点机场");
    await expect(page.getByTestId("airport-card")).toHaveCount(6);
    await expect(page.getByTestId("test-mode-banner")).toHaveCount(0);
    const order = await page.getByTestId("airport-card").evaluateAll((cards) => cards.map((c) => c.getAttribute("data-iata")));
    expect(order).toEqual([...stack.catalog.codes].sort());
    expect(seen.api.length).toBeGreaterThan(0);
    for (const request of seen.api) expect(request.url()).toBe(`${stack.api}/api/bff.flight.v1.AirportService/ListAirports`);
    expect(seen.failed).toEqual([]);
  });

  for (const code of ["HKG", "hkg", "VHHH", " vhhh "]) {
    test(`${JSON.stringify(code)} opens the one Hong Kong record of the open data: code, source, local time`, async ({ page }) => {
      const { hkg, license, version, snapshotDate, retrievedAt } = stack.catalog;
      const seen = await start(page, stack.web);
      await search(page, code);
      const detail = page.getByTestId("airport-detail");
      await expect(detail).toHaveAttribute("data-iata", "HKG");
      await expect(page).toHaveURL(/\?airport=HKG$/);
      await expect(page.getByTestId("airport-name")).toHaveText(hkg.name);
      await expect(detail.getByLabel("IATA 代码")).toHaveText("HKG");
      await expect(detail.getByLabel("ICAO 代码")).toHaveText("VHHH");
      await expect(page.getByTestId("fact-position")).toContainText(`${degrees(hkg.latitude_deg)}°`);
      await expect(page.getByTestId("fact-position")).toContainText(`${degrees(hkg.longitude_deg)}°`);
      await expect(page.getByTestId("fact-timezone")).toContainText(hkg.timezone);
      // Source: the catalogue's own name and licence, its dates (an unknown date stays "not provided").
      const source = page.getByTestId("source");
      await expect(source.getByTestId("source-name")).toContainText("OurAirports");
      await expect(source.getByTestId("source-name")).toContainText(license);
      await expect(source.getByTestId("source-version")).toContainText(version ?? "未提供");
      await expect(source.getByTestId("source-snapshot")).toContainText(snapshotDate ?? "未提供");
      await expect(source.getByTestId("source-retrieved")).toContainText(retrievedAt ?? "未提供");
      // Local time in Hong Kong at the pinned instant.
      await expect(page.getByTestId("local-time")).toHaveText("16:00");
      await expect(page.getByTestId("local-date")).toContainText("2026-12-10 · UTC+8");
      expect(seen.other).toEqual([]);
      expect(seen.failed).toEqual([]);
    });
  }

  test("the official departures entry is a plain link that opens in a new page, and nothing contacts it before", async ({ page, context }) => {
    // The airport's own site is not reached: its address is answered locally, which shows the link goes where it says.
    const hits: string[] = [];
    await context.route("https://www.hongkongairport.com/**", (route) => {
      hits.push(route.request().url());
      return route.fulfill({ status: 200, contentType: "text/html", body: "<title>departures (local stand-in)</title>" });
    });
    const seen = await start(page, stack.web, "/?airport=HKG");
    const link = page.getByTestId("official-link").getByRole("link");
    await expect(link).toHaveAttribute("href", HKG_PAGE);
    await expect(link).toHaveAttribute("target", "_blank");
    await expect(link).toHaveAttribute("rel", /noopener/);
    await expect(page.locator("iframe")).toHaveCount(0);
    expect(hits).toEqual([]);
    const opened = context.waitForEvent("page");
    await link.click();
    const popup = await opened;
    await popup.waitForLoadState();
    expect(popup.url()).toBe(HKG_PAGE);
    expect(hits).toEqual([HKG_PAGE]);
    expect(seen.other).toEqual([]);
  });

  test("the browser is anonymous: no Cookie, Authorization, CSRF or user header; only the two methods", async ({ page }) => {
    const seen = await start(page, stack.web);
    await search(page, "hong");
    await expect(page.getByTestId("airport-card")).toHaveCount(1);
    await search(page, "VHHH");
    await expect(page.getByTestId("airport-detail")).toBeVisible();
    expect(seen.api.length).toBeGreaterThanOrEqual(3);
    for (const request of seen.api) {
      expect(request.method()).toBe("POST");
      const headers = await request.allHeaders();
      for (const name of ["cookie", "authorization", "x-csrf-token", "x-kongken-user"]) expect(headers[name], `${request.url()} ${name}`).toBeUndefined();
      expect(request.url()).toMatch(METHODS);
    }
    // The directory probe is anonymous too, and asked once.
    expect(seen.probe).toHaveLength(1);
    const probeHeaders = await seen.probe[0].allHeaders();
    for (const name of ["cookie", "authorization", "x-csrf-token", "x-kongken-user"]) expect(probeHeaders[name], `probe ${name}`).toBeUndefined();
    // One airport tab, and no third one in any state.
    await expect(page.getByTestId("nav-directory")).toHaveCount(0);
    // The planted Cookie is still there: it was kept back, not cleared.
    expect((await page.context().cookies(stack.api)).map((c) => c.name)).toEqual(["bff_session"]);
  });

  test("a code the open catalogue does not hold is a plain no-match, not 'unavailable'", async ({ page }) => {
    await start(page, stack.web);
    await search(page, "QQQ");
    await expect(page.getByTestId("no-match")).toContainText("没有匹配“QQQ”的机场");
    await expect(page.getByTestId("unavailable")).toHaveCount(0);
  });

  test("another origin is refused by the BFF: its page cannot read the lookup and says 'unavailable'", async ({ page }) => {
    // The same page, served from an origin the BFF does not list. The browser's own CORS check stops it, so the
    // answer is never delivered; it must not be shown as data, nor as 'no match'.
    const seen = await start(page, stack.other);
    await expect(page.getByTestId("unavailable")).toBeVisible();
    await expect(page.getByTestId("airport-card")).toHaveCount(0);
    await expect(page.getByTestId("no-match")).toHaveCount(0);
    expect(seen.api.length).toBeGreaterThan(0);
    expect(seen.failed.length).toBeGreaterThan(0);
  });
});

test.describe("preview, flight stopped", () => {
  test("flight stopped: the lookup says it is unavailable (not 'no match'); a retry stays honest", async ({ page }) => {
    await start(page, stack.web);
    await expect(page.getByTestId("unavailable")).toBeVisible();
    await expect(page.getByTestId("no-match")).toHaveCount(0);
    await page.getByRole("button", { name: "重试" }).click();
    await expect(page.getByTestId("unavailable")).toBeVisible();
    await page.goto(`${stack.web}/?airport=HKG`);
    await expect(page.getByTestId("unavailable")).toBeVisible();
    await expect(page.getByTestId("airport-detail")).toHaveCount(0);
  });
});
