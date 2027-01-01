import { expect, test, type Page, type Request } from "@playwright/test";

// Against the real BFF and flight's local catalogue (the importer's golden fixture), no mock anywhere: see
// internal/e2e TestFlightBrowserChain. The browser is anonymous; a Cookie planted for the API host proves that
// nothing of the browser's credentials is sent.

const stack = JSON.parse(process.env.FLIGHT_REAL_STACK ?? "{}") as { flight: string; api: string };
const NOW = new Date("2026-12-10T08:00:00Z");
const HKG_PAGE = "https://www.hongkongairport.com/en/flights/departures/passenger.page";

type Mode = "ready" | "notconfigured";

/**
 * Switches the backend the test front forwards the API origin to (internal/e2e's front, no change to the page). The
 * one airport entry answers from the global directory when the BFF reports it READY, so a spec that is about the
 * 20-station pilot's own list and search puts the directory away first — exactly what a reader sees when the
 * directory is not configured — and puts it back afterwards.
 */
async function backend(page: Page, mode: Mode) {
  const control = await page.context().newPage();
  await control.goto(`${stack.api}/__e2e/mode?m=${mode}`);
  await expect(control.locator("body")).toContainText(`mode ${mode}`);
  await control.close();
}

async function start(page: Page, path = "/") {
  const api: Request[] = [];
  // The page's own run-time probe for the global airport directory (one anonymous GetDirectoryInfo per load); the
  // airport and airline specs below are about their own methods, directory-real.spec.ts is about the directory.
  const probe: Request[] = [];
  const other: string[] = [];
  page.on("request", (request) => {
    const origin = new URL(request.url()).origin;
    if (origin === stack.api && request.url() === `${stack.api}/api/bff.flight.v1.AirportDirectoryService/GetDirectoryInfo`) probe.push(request);
    else if (origin === stack.api) api.push(request);
    else if (origin !== stack.flight) other.push(request.url());
  });
  // A session Cookie for the API host: it must never be sent, because every call is `credentials: omit`.
  await page.context().addCookies([{ name: "bff_session", value: "must-not-be-sent", url: stack.api }]);
  await page.clock.setFixedTime(NOW);
  await page.goto(`${stack.flight}${path}`);
  return { api, probe, other };
}

/** The probe is anonymous like every other call, and asked once per load. */
async function expectAnonymousProbe(seen: { probe: Request[] }) {
  expect(seen.probe).toHaveLength(1);
  const headers = await seen.probe[0].allHeaders();
  for (const name of ["cookie", "authorization", "x-csrf-token", "x-kongken-user"]) expect(headers[name], `probe ${name}`).toBeUndefined();
}

async function search(page: Page, text: string) {
  await page.getByLabel("搜索机场").fill(text);
  await page.getByRole("button", { name: "查找" }).click();
}

// The front keeps its mode across pages and contexts, so every spec leaves it on the ready backend.
test.afterEach(async ({ page }) => {
  await backend(page, "ready");
});

test.describe("real BFF", () => {
  test("lists the catalogue's airports and says nothing about test mode", async ({ page }) => {
    await backend(page, "notconfigured");
    const seen = await start(page);
    await expect(page.getByTestId("airport-card")).toHaveCount(6);
    await expect(page.getByTestId("test-mode-banner")).toHaveCount(0);
    const order = await page.getByTestId("airport-card").evaluateAll((cards) => cards.map((c) => c.getAttribute("data-iata")));
    expect(order).toEqual(["BKK", "CAN", "HKG", "SIN", "SZX", "TPE"]);
    expect(seen.api.length).toBeGreaterThan(0);
    for (const request of seen.api) {
      expect(request.url()).toBe(`${stack.api}/api/bff.flight.v1.AirportService/ListAirports`);
    }
  });

  for (const code of ["HKG", "VHHH", " vhhh "]) {
    test(`${code.trim()} opens the Hong Kong record the real catalogue holds`, async ({ page }) => {
      await backend(page, "notconfigured");
      const seen = await start(page);
      await search(page, code);
      const detail = page.getByTestId("airport-detail");
      await expect(detail).toHaveAttribute("data-iata", "HKG");
      await expect(page).toHaveURL(/\?airport=HKG$/);
      await expect(page.getByTestId("airport-name")).toHaveText("Hong Kong International Airport");
      await expect(detail.getByLabel("ICAO 代码")).toHaveText("VHHH");
      await expect(page.getByTestId("fact-position")).toContainText("22.3118° 北纬，113.9149° 东经");
      await expect(page.getByTestId("fact-timezone")).toContainText("Asia/Hong_Kong");
      await expect(page.getByTestId("fact-timezone")).toContainText("IANA Time Zone Database 2026f");
      await expect(page.getByTestId("local-time")).toHaveText("16:00");
      await expect(page.getByTestId("local-date")).toContainText("2026-12-10 · UTC+8");
      const source = page.getByTestId("source");
      await expect(source.getByTestId("source-name")).toContainText("OurAirports");
      await expect(source.getByTestId("source-name")).toContainText("Public Domain");
      await expect(source.getByTestId("source-version")).toContainText("fixture-1");
      await expect(source.getByTestId("source-snapshot")).toContainText("2026-12-08");
      await expect(source.getByTestId("source-retrieved")).toContainText("2026-12-08");
      // The official departures board is a plain link; this page never contacts the airport's site.
      const link = page.getByTestId("official-link").getByRole("link");
      await expect(link).toHaveAttribute("href", HKG_PAGE);
      await expect(link).toHaveAttribute("rel", /noopener/);
      expect(seen.other).toEqual([]);
    });
  }

  test("the browser is anonymous: no Cookie, no Authorization, no CSRF or user header, only the two methods", async ({ page }) => {
    await backend(page, "notconfigured");
    const seen = await start(page);
    await search(page, "hong");
    await expect(page.getByTestId("airport-card")).toHaveCount(1);
    await search(page, "VHHH");
    await expect(page.getByTestId("airport-detail")).toBeVisible();
    expect(seen.api.length).toBeGreaterThanOrEqual(3);
    for (const request of seen.api) {
      expect(request.method()).toBe("POST");
      const headers = await request.allHeaders();
      for (const name of ["cookie", "authorization", "x-csrf-token", "x-kongken-user"]) expect(headers[name], `${request.url()} ${name}`).toBeUndefined();
      expect(request.url()).toMatch(/\/api\/bff\.flight\.v1\.AirportService\/(GetAirport|ListAirports)$/);
    }
    await expectAnonymousProbe(seen);
    // The planted Cookie is still there: it was kept back, not cleared.
    expect((await page.context().cookies(stack.api)).map((c) => c.name)).toEqual(["bff_session"]);
  });

  test("a code the catalogue does not hold is the real NOT_FOUND, then an empty search: no match, not unavailable", async ({ page }) => {
    await backend(page, "notconfigured");
    await start(page);
    await search(page, "QQQ");
    await expect(page.getByTestId("no-match")).toContainText("没有匹配“QQQ”的机场");
    await expect(page.getByTestId("unavailable")).toHaveCount(0);
    await page.goto(`${stack.flight}/?airport=ZZZZ`);
    await expect(page.getByTestId("no-match")).toContainText("没有代码“ZZZZ”的机场");
  });

  test("a malformed code in the address never reaches the BFF", async ({ page }) => {
    const seen = await start(page, "/?airport=H-KG");
    await expect(page.getByTestId("no-match")).toContainText("不是机场代码");
    expect(seen.api).toEqual([]);
  });

  test("name and city searches answer from the real catalogue", async ({ page }) => {
    await backend(page, "notconfigured");
    await start(page);
    await search(page, "hong kong");
    await expect(page.getByTestId("airport-card")).toHaveAttribute("data-iata", "HKG");
    await search(page, "SHENZHEN");
    await expect(page.getByTestId("airport-card")).toHaveAttribute("data-iata", "SZX");
    await search(page, "Atlantis");
    await expect(page.getByTestId("no-match")).toBeVisible();
    await expect(page.getByTestId("unavailable")).toHaveCount(0);
  });

  test("same-city candidates come from the real catalogue: SZX and CAN for HKG, the real NOT_FOUND hides MFM, SIN has none", async ({ page }) => {
    const seen = await start(page, "/?airport=HKG");
    await expect(page.getByTestId("peer-card")).toHaveCount(2);
    const codes = await page.getByTestId("peer-card").evaluateAll((cards) => cards.map((c) => c.getAttribute("data-peer-iata")));
    expect(codes).toEqual(["SZX", "CAN"]);
    for (const km of await page.getByTestId("peer-distance").evaluateAll((els) => els.map((e) => e.getAttribute("data-km")))) expect(km).not.toBe("unknown");
    await expect(page.getByTestId("peer-airports")).not.toContainText("MFM");
    await expect(page.getByTestId("peer-note")).toContainText("另有 1 个机场不在当前目录");
    await expect(page.getByTestId("unavailable")).toHaveCount(0);
    await page.locator('[data-peer-iata="SZX"]').click();
    await expect(page.getByTestId("airport-detail")).toHaveAttribute("data-iata", "SZX");
    await page.goBack();
    await expect(page.getByTestId("airport-detail")).toHaveAttribute("data-iata", "HKG");
    expect(seen.other).toEqual([]);
    await page.goto(`${stack.flight}/?airport=SIN`);
    await expect(page.getByTestId("peer-none")).toBeVisible();
    await expect(page.getByTestId("peer-card")).toHaveCount(0);
  });

  test("an airport without a checked official link shows none", async ({ page }) => {
    await start(page, "/?airport=SZX");
    await expect(page.getByTestId("airport-detail")).toHaveAttribute("data-iata", "SZX");
    await expect(page.getByTestId("official-link")).toHaveCount(0);
  });
});

async function searchAirlines(page: Page, text: string) {
  await page.getByLabel("搜索航司").fill(text);
  await page.getByRole("button", { name: "查找" }).click();
}

const AIRLINE_NOTICE = "样本目录，不代表完整名单或逐班实际承运";

test.describe("real BFF airlines", () => {
  test("the airline tab lists the committed sample, with the notice and no test banner", async ({ page }) => {
    const seen = await start(page);
    await page.getByTestId("nav-airlines").click();
    await expect(page).toHaveURL(/\?view=airlines$/);
    await expect(page.getByTestId("airline-card")).toHaveCount(23);
    await expect(page.getByTestId("result-heading")).toContainText("23 家");
    await expect(page.getByTestId("airline-sample-notice")).toContainText(AIRLINE_NOTICE);
    await expect(page.getByTestId("airline-scope-basis")).toContainText("not current flights");
    await expect(page.getByTestId("test-mode-banner")).toHaveCount(0);
    const codes = await page.getByTestId("airline-card").evaluateAll((cards) => cards.map((c) => c.getAttribute("data-code")));
    expect(codes[0]).toBe("5J");
    expect(codes).toContain("CX");
    expect(seen.api.map((r) => r.url())).toContain(`${stack.api}/api/bff.flight.v1.AirlineService/ListAirlines`);
  });

  for (const code of ["CX", "CPA", " cpa "]) {
    test(`${code.trim()} opens the Cathay Pacific record the real sample holds`, async ({ page }) => {
      const seen = await start(page, "/?view=airlines");
      await expect(page.getByTestId("airline-card")).toHaveCount(23);
      await searchAirlines(page, code);
      const detail = page.getByTestId("airline-detail");
      await expect(detail).toHaveAttribute("data-wikidata", "Q32141");
      await expect(page).toHaveURL(/\?airline=CX$/);
      await expect(page.getByTestId("airline-name")).toHaveText("Cathay Pacific");
      await expect(detail.getByLabel("IATA 代码")).toHaveText("CX");
      await expect(detail.getByLabel("ICAO 代码")).toHaveText("CPA");
      // The reviewed claims show with their source; the hubs nobody reviewed are not invented.
      await expect(page.getByTestId("fact-model")).toContainText("FSC");
      await expect(page.getByTestId("fact-model").getByTestId("evidence")).toContainText("来源没有给出适用日期");
      await expect(page.getByTestId("fact-group")).toContainText("Cathay Group");
      await expect(page.getByTestId("fact-group").getByTestId("evidence")).toContainText("集团披露");
      await expect(page.getByTestId("fact-hubs")).toContainText("未提供");
      await expect(page.getByTestId("fact-basis").getByTestId("evidence")).toContainText("机场官方资料");
      await expect(page.getByTestId("fact-basis").getByTestId("evidence")).toContainText("来源没有给出适用日期");
      await expect(page.getByTestId("source-wikidata").getByRole("link")).toHaveAttribute("href", "https://www.wikidata.org/wiki/Q32141");
      await expect(page.getByTestId("source-wikidata")).toContainText("P229");
      await expect(page.getByTestId("airline-sample-notice")).toContainText(AIRLINE_NOTICE);
      expect(seen.other).toEqual([]);
    });
  }

  test("an airline without an official classification or group statement says so", async ({ page }) => {
    await start(page, "/?airline=CA");
    await expect(page.getByTestId("airline-detail")).toHaveAttribute("data-wikidata", "Q51747");
    await expect(page.getByTestId("fact-model")).toContainText("未知");
    await expect(page.getByTestId("fact-group")).toContainText("China National Aviation Holding");
    await page.goto(`${stack.flight}/?airline=HX`);
    await expect(page.getByTestId("airline-detail")).toHaveAttribute("data-wikidata", "Q1035195");
    await expect(page.getByTestId("fact-model")).toContainText("FSC");
    await expect(page.getByTestId("fact-group")).toContainText("未提供");
  });

  test("an address with the ICAO designator is rewritten to the IATA one", async ({ page }) => {
    await start(page, "/?airline=cpa");
    await expect(page.getByTestId("airline-detail")).toHaveAttribute("data-wikidata", "Q32141");
    await expect(page).toHaveURL(/\?airline=CX$/);
  });

  test("name searches answer from the real sample", async ({ page }) => {
    await start(page, "/?view=airlines");
    await searchAirlines(page, "cathay");
    await expect(page.getByTestId("airline-card")).toHaveCount(1);
    await expect(page.getByTestId("airline-card")).toHaveAttribute("data-code", "CX");
    await searchAirlines(page, "peach");
    await expect(page.getByTestId("airline-card")).toHaveAttribute("data-code", "MM");
    await searchAirlines(page, "Atlantis");
    await expect(page.getByTestId("no-match")).toContainText("没有匹配“Atlantis”的航司");
    await expect(page.getByTestId("unavailable")).toHaveCount(0);
    await expect(page.getByTestId("airline-sample-notice")).toBeVisible();
  });

  test("a designator the sample does not hold is the real NOT_FOUND, then an empty search: no match, not unavailable", async ({ page }) => {
    await start(page, "/?view=airlines");
    await searchAirlines(page, "QQ");
    await expect(page.getByTestId("no-match")).toContainText("没有匹配“QQ”的航司");
    await expect(page.getByTestId("unavailable")).toHaveCount(0);
    await page.goto(`${stack.flight}/?airline=ZZ`);
    await expect(page.getByTestId("no-match")).toContainText("没有代码“ZZ”的航司");
  });

  test("a malformed designator in the address never reaches the BFF", async ({ page }) => {
    const seen = await start(page, "/?airline=C-X");
    await expect(page.getByTestId("no-match")).toContainText("不是航司代码");
    expect(seen.api).toEqual([]);
  });

  test("the browser is anonymous: no Cookie, no Authorization, no CSRF or user header, only the two airline methods", async ({ page }) => {
    const seen = await start(page, "/?view=airlines");
    await searchAirlines(page, "cathay");
    await expect(page.getByTestId("airline-card")).toHaveCount(1);
    await searchAirlines(page, "SQ");
    await expect(page.getByTestId("airline-detail")).toBeVisible();
    expect(seen.api.length).toBeGreaterThanOrEqual(3);
    for (const request of seen.api) {
      expect(request.method()).toBe("POST");
      const headers = await request.allHeaders();
      for (const name of ["cookie", "authorization", "x-csrf-token", "x-kongken-user"]) expect(headers[name], `${request.url()} ${name}`).toBeUndefined();
      expect(request.url()).toMatch(/\/api\/bff\.flight\.v1\.AirlineService\/(GetAirline|ListAirlines)$/);
    }
    await expectAnonymousProbe(seen);
    expect((await page.context().cookies(stack.api)).map((c) => c.name)).toEqual(["bff_session"]);
  });

  test("the airports are unaffected next to the airlines", async ({ page }) => {
    await backend(page, "notconfigured");
    await start(page, "/?view=airlines");
    await page.getByTestId("nav-airports").click();
    await expect(page.getByTestId("airport-card")).toHaveCount(6);
  });
});

test.describe("real BFF with flight stopped", () => {
  test("flight stopped: the airline tab says the service is unavailable, not that nothing matches", async ({ page }) => {
    await start(page, "/?view=airlines");
    await expect(page.getByTestId("unavailable")).toContainText("航司服务暂时不可用");
    await expect(page.getByTestId("no-match")).toHaveCount(0);
    await expect(page.getByTestId("airline-card")).toHaveCount(0);
    await page.goto(`${stack.flight}/?airline=CX`);
    await expect(page.getByTestId("unavailable")).toBeVisible();
    await expect(page.getByTestId("airline-detail")).toHaveCount(0);
  });

  test("flight stopped: the page says the service is unavailable, which is not a no-match, and a retry stays honest", async ({ page }) => {
    await start(page);
    // flight is down for the directory too: the entry falls back to the pilot, says why (the directory's answer is a
    // failed check), and the pilot's own list says unavailable (never "no results").
    await expect(page.getByTestId("pilot-scope")).toHaveAttribute("data-reason", /probe_failed|unavailable|probe_timeout/);
    await expect(page.getByTestId("unavailable")).toBeVisible();
    await expect(page.getByTestId("no-match")).toHaveCount(0);
    await page.getByRole("button", { name: "重试" }).click();
    await expect(page.getByTestId("unavailable")).toBeVisible();
    await page.goto(`${stack.flight}/?airport=HKG`);
    await expect(page.getByTestId("unavailable")).toBeVisible();
    await expect(page.getByTestId("airport-detail")).toHaveCount(0);
  });
});
