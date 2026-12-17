import { expect, test } from "@playwright/test";
import { expectNoHorizontalScroll, open } from "./support";

// How the one production build finds out, at run time, whether the global airport directory is open: a single
// anonymous GetDirectoryInfo (here the synthetic service, steered through window.__flightFake). There is no build
// switch, so every state below is the same bundle; switching the backend needs a re-check, not a rebuild. The real
// BFF answering the same states is in internal/e2e (TestFlightBrowserChain, directory-real.spec.ts).

const directoryTab = (page: import("@playwright/test").Page) => page.getByTestId("nav-directory");
const probes = async (session: Awaited<ReturnType<typeof open>>) => (await session.allCalls()).filter((c) => c === "GetDirectoryInfo");
const directoryCalls = async (session: Awaited<ReturnType<typeof open>>) => (await session.calls()).filter((c) => /^(Search|GetDirectoryAirport)/.test(c));

test.describe("ready", () => {
  test("READY opens the directory by itself, with one probe for the whole visit", async ({ page }) => {
    const session = await open(page, "/");
    await expect(page.getByTestId("airport-card")).toHaveCount(6);
    await expect(directoryTab(page)).toHaveText("全部机场");
    await expectNoHorizontalScroll(page);
    await page.getByTestId("nav-airlines").click();
    await expect(page.getByTestId("airline-card").first()).toBeVisible();
    await directoryTab(page).click();
    await expect(page.getByTestId("directory-card").first()).toBeVisible();
    await page.getByTestId("nav-airports").click();
    await directoryTab(page).click();
    await expect(page.getByTestId("directory-card").first()).toBeVisible();
    expect(await probes(session)).toHaveLength(1);
  });

  test("a directory deep link works on its own and asks once", async ({ page }) => {
    const session = await open(page, "/?dir=3");
    await expect(page.getByTestId("directory-detail")).toBeVisible();
    await expect(directoryTab(page)).toBeVisible();
    expect(await probes(session)).toHaveLength(1);
  });
});

test.describe("not configured", () => {
  test("the entry is hidden, the pilot keeps working, and the deep link says so without searching", async ({ page }) => {
    const session = await open(page, "/", { directory: "not_configured" });
    await expect(page.getByTestId("airport-card")).toHaveCount(6);
    await expect(directoryTab(page)).toHaveCount(0);
    await page.getByTestId("nav-airlines").click();
    await expect(page.getByTestId("airline-card").first()).toBeVisible();
    await page.goto("/?view=directory");
    await expect(page.getByTestId("directory-not-configured")).toContainText("全部机场目录暂未开放");
    await expect(page.getByTestId("directory-not-configured")).toContainText("试点机场和航司查询不受影响");
    await expect(page.getByTestId("no-match")).toHaveCount(1);
    expect(await directoryCalls(session)).toEqual([]);
    await page.goto("/?dir=3");
    await expect(page.getByTestId("directory-not-configured")).toBeVisible();
    await expect(page.getByTestId("directory-detail")).toHaveCount(0);
    await page.getByRole("button", { name: "回到试点机场" }).click();
    await expect(page.getByTestId("airport-card")).toHaveCount(6);
  });

  test("when the backend is switched on, a re-check opens the directory: no refresh of variables, no rebuild", async ({ page }) => {
    const session = await open(page, "/?view=directory", { directory: "not_configured" });
    await expect(page.getByTestId("directory-not-configured")).toBeVisible();
    await expect(directoryTab(page)).toHaveCount(0);
    await session.fake({ directory: "ready" });
    await page.getByRole("button", { name: "重新检查" }).click();
    await expect(page.getByTestId("directory-card").first()).toBeVisible();
    await expect(directoryTab(page)).toBeVisible();
    expect(await probes(session)).toHaveLength(2);
  });

  test("a plain refresh is enough both ways: switched on, the entry appears; switched off, it goes and the pilot is untouched", async ({ page }) => {
    // The backend changes between loads: an init script registered later runs later, so it wins on the next load.
    await open(page, "/", { directory: "not_configured" });
    await expect(page.getByTestId("airport-card")).toHaveCount(6);
    await expect(directoryTab(page)).toHaveCount(0);
    await page.addInitScript(() => {
      window.__flightFake = { ...window.__flightFake, directory: "ready" };
    });
    await page.reload();
    await expect(directoryTab(page)).toBeVisible();
    await directoryTab(page).click();
    await expect(page.getByTestId("directory-card").first()).toBeVisible();
    await page.addInitScript(() => {
      window.__flightFake = { ...window.__flightFake, directory: "not_configured" };
    });
    await page.reload();
    await expect(page.getByTestId("directory-not-configured")).toBeVisible();
    await expect(directoryTab(page)).toHaveCount(0);
    await page.getByRole("button", { name: "回到试点机场" }).click();
    await expect(page.getByTestId("airport-card")).toHaveCount(6);
  });
});

test.describe("unavailable", () => {
  test("the entry stays, the page says unavailable (not 'no results') and a retry recovers", async ({ page }) => {
    const session = await open(page, "/", { directory: "unavailable" });
    await expect(page.getByTestId("airport-card")).toHaveCount(6);
    await expect(directoryTab(page)).toBeVisible();
    await directoryTab(page).click();
    await expect(page.getByTestId("directory-unavailable")).toContainText("全部机场目录服务暂时不可用");
    await expect(page.getByTestId("no-match")).toHaveCount(0);
    await expect(page.getByTestId("directory-card")).toHaveCount(0);
    expect(await directoryCalls(session)).toEqual([]);
    await session.fake({ directory: "ready" });
    await page.getByRole("button", { name: "重试" }).click();
    await expect(page.getByTestId("directory-card").first()).toBeVisible();
    await page.getByTestId("nav-airports").click();
    await expect(page.getByTestId("airport-card")).toHaveCount(6);
  });

  test("a detail deep link is 'unavailable', not 'not found'", async ({ page }) => {
    await open(page, "/?dir=3", { directory: "unavailable" });
    await expect(page.getByTestId("directory-unavailable")).toBeVisible();
    await expect(page.getByTestId("no-match")).toHaveCount(0);
  });
});

test.describe("an older BFF without the method", () => {
  test("is told apart from an outage: hidden entry, a plain message, nothing searched, pilot intact", async ({ page }) => {
    const session = await open(page, "/", { directory: "not_offered" });
    await expect(page.getByTestId("airport-card")).toHaveCount(6);
    await expect(directoryTab(page)).toHaveCount(0);
    await page.goto("/?view=directory&scope=all&q=gamma");
    await expect(page.getByTestId("directory-not-configured")).toContainText("还没有提供全球机场目录");
    await expect(page.getByTestId("unavailable")).toHaveCount(0);
    await expect(page.getByTestId("directory-card")).toHaveCount(0);
    expect(await directoryCalls(session)).toEqual([]);
    await page.goto("/?dir=3");
    await expect(page.getByTestId("directory-not-configured")).toBeVisible();
    await page.getByRole("button", { name: "回到试点机场" }).click();
    await expect(page.getByTestId("airport-card")).toHaveCount(6);
  });

  test("a BFF upgraded after the page opened shows the directory on a re-check", async ({ page }) => {
    const session = await open(page, "/?view=directory", { directory: "not_offered" });
    await expect(page.getByTestId("directory-not-configured")).toBeVisible();
    await session.fake({ directory: "ready" });
    await page.getByRole("button", { name: "重新检查" }).click();
    await expect(page.getByTestId("directory-card").first()).toBeVisible();
  });
});

test.describe("the probe cannot be answered", () => {
  test("a failed probe hides the entry, never reads as zero results, and a retry recovers", async ({ page }) => {
    const session = await open(page, "/", { directoryProbe: "fail" });
    await expect(page.getByTestId("airport-card")).toHaveCount(6);
    await expect(directoryTab(page)).toHaveCount(0);
    await page.goto("/?view=directory");
    await expect(page.getByTestId("unavailable")).toContainText("全部机场目录服务暂时不可用");
    await expect(page.getByTestId("no-match")).toHaveCount(0);
    await page.goto("/?dir=3");
    await expect(page.getByTestId("unavailable")).toBeVisible();
    await expect(page.getByTestId("no-match")).toHaveCount(0);
    expect(await directoryCalls(session)).toEqual([]);
    await session.fake({ directoryProbe: undefined });
    await page.getByRole("button", { name: "重试" }).click();
    await expect(page.getByTestId("directory-detail")).toBeVisible();
    await expect(directoryTab(page)).toBeVisible();
  });

  test("a probe that never answers does not hold the page: the pilot is usable at once, the probe gives up after its bound", async ({ page }) => {
    const session = await open(page, "/", { directoryProbe: "stall" });
    // Nothing waits for it.
    await expect(page.getByTestId("airport-card")).toHaveCount(6, { timeout: 2_000 });
    await page.getByLabel("搜索机场").fill("sing");
    await page.getByRole("button", { name: "查找" }).click();
    await expect(page.getByTestId("airport-card")).toHaveCount(1);
    await expect(directoryTab(page)).toHaveCount(0);
    expect(await probes(session)).toHaveLength(1);
    // A reader who opens the directory meanwhile is told it is being checked, then that it could not be asked.
    await page.goto("/?view=directory");
    await expect(page.getByText("正在检查全部机场目录")).toBeVisible();
    await expect(page.getByTestId("unavailable")).toContainText("全部机场目录服务暂时不可用", { timeout: 9_000 });
    await expect(page.getByTestId("no-match")).toHaveCount(0);
    // Re-checking twice in a row asks once.
    await session.fake({ directoryProbe: undefined });
    const before = (await probes(session)).length;
    await page.getByRole("button", { name: "重试" }).dblclick();
    await expect(page.getByTestId("directory-card").first()).toBeVisible();
    expect((await probes(session)).length - before).toBe(1);
  });
});

test.describe("isolation", () => {
  test("a probe that answers late does not reload the page that is open: one lookup each, nothing remounted", async ({ page }) => {
    const session = await open(page, "/?airport=HKG", { directoryProbeDelayMs: 800 });
    await expect(page.getByTestId("airport-detail")).toHaveAttribute("data-iata", "HKG");
    await expect(page.getByTestId("peer-card")).toHaveCount(2);
    await expect(directoryTab(page)).toBeVisible(); // the probe has answered and the page re-rendered
    await page.waitForTimeout(300);
    expect(await session.calls()).toEqual(["GetAirport:HKG", "GetAirport:SZX", "GetAirport:CAN", "GetAirport:MFM"]);
    await page.goto("/?airline=ZL");
    await expect(page.getByTestId("airline-detail")).toBeVisible();
  });

  test("whatever the directory says, the 20-station pilot, airlines and peers behave the same", async ({ page }) => {
    for (const directory of ["ready", "not_configured", "unavailable", "not_offered"] as const) {
      await open(page, "/?airport=HKG", { directory });
      await expect(page.getByTestId("airport-detail")).toHaveAttribute("data-iata", "HKG");
      await expect(page.getByTestId("peer-airports")).toBeVisible();
      await page.goto("/?airline=ZL");
      await expect(page.getByTestId("airline-detail")).toBeVisible();
    }
  });
});
