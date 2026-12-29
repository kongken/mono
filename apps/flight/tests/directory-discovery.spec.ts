import { expect, test, type Page } from "@playwright/test";
import { expectNoHorizontalScroll, open } from "./support";

// The one airport entry and its run-time discovery (docs/flight/web.md): the page asks the BFF's GetDirectoryInfo
// once per load and then answers the SAME entry from either the global directory (READY) or the 20-station pilot
// (every other outcome), never from both at once. Here the synthetic service answers, steered through
// window.__flightFake; the real BFF's own states are in internal/e2e (TestFlightBrowserChain, directory-real.spec.ts).
//
// The rules under test are the five non-ready outcomes, told apart in words, never shown as "no results"; the single
// stable first screen (no pilot list flashing before the directory); a re-check that leaves the page alone (no
// unmount, no cleared input) until it answers; the entry's own box surviving a source switch; and a directory that
// stops answering later, or whose scripts do not arrive, leaving the entry on the pilot too.

const scope = (page: Page) => page.getByTestId("pilot-scope");
const recheck = (page: Page) => page.getByTestId("pilot-scope-recheck");
const probes = async (session: Awaited<ReturnType<typeof open>>) => (await session.allCalls()).filter((c) => c === "GetDirectoryInfo");
const directoryCalls = async (session: Awaited<ReturnType<typeof open>>) => (await session.calls()).filter((c) => /^(Search|GetDirectoryAirport)/.test(c));

/** The airport entry's own search box (the directory and the pilot share it). */
const entryBox = (page: Page) => page.getByLabel("搜索机场");

test.describe("the entry has one tab", () => {
  test("airports and airlines only, whatever the directory says", async ({ page }) => {
    for (const directory of ["ready", "not_configured", "unavailable", "not_offered"] as const) {
      await open(page, "/", { directory });
      await expect(page.getByTestId("nav-airports")).toBeVisible();
      await expect(page.getByTestId("nav-airlines")).toBeVisible();
      // The old third tab is gone in every state; the directory is not a tab any more.
      await expect(page.getByTestId("nav-directory")).toHaveCount(0);
    }
  });
});

test.describe("READY", () => {
  test("the entry answers from the directory at once, with one probe for the whole visit", async ({ page }) => {
    const session = await open(page, "/");
    await expect(page.getByTestId("directory-card").first()).toBeVisible();
    await expect(page.getByTestId("airport-card")).toHaveCount(0);
    await expect(scope(page)).toHaveCount(0);
    await expectNoHorizontalScroll(page);
    // The airline tab is its own page and never makes the directory ask again.
    await page.getByTestId("nav-airlines").click();
    await expect(page.getByTestId("airline-card").first()).toBeVisible();
    await page.getByTestId("nav-airports").click();
    await expect(page.getByTestId("directory-card").first()).toBeVisible();
    expect(await probes(session)).toHaveLength(1);
  });

  test("the entry's own box searches the directory, and the address is a clean root address", async ({ page }) => {
    await open(page, "/");
    await expect(page.getByTestId("directory-card").first()).toBeVisible();
    await entryBox(page).fill("tokyo");
    await page.getByRole("button", { name: "查找" }).click();
    await expect(page).toHaveURL(/\?q=tokyo$/);
    await expect(page.getByTestId("directory-card")).toHaveCount(1);
    await expect(page.getByTestId("directory-card").first()).toContainText("Synthetic Tokyo Haneda");
  });

  test("a directory record opens by address and asks once", async ({ page }) => {
    const session = await open(page, "/?dir=3");
    await expect(page.getByTestId("directory-detail")).toBeVisible();
    expect(await probes(session)).toHaveLength(1);
  });

  test("the older ?view=directory links open the same directory", async ({ page }) => {
    await open(page, "/?view=directory&scope=all&q=gamma");
    await expect(page.getByTestId("directory-card")).toHaveCount(1);
    await expect(page.getByTestId("directory-card").first()).toHaveAttribute("data-closed", "true");
    // Reading an older address does not rewrite it into the new shape (Back/Forward stay exactly as they were).
    await expect(page).toHaveURL(/view=directory&scope=all&q=gamma/);
  });
});

test.describe("the five ways the directory is not open", () => {
  // Each outcome: the pilot answers, the range is said out loud, and the reason is the one that actually happened.
  for (const [fake, reason, wording, wait] of [
    [{ directory: "not_configured" }, "not_configured", "服务没有配置全球机场目录", 5_000],
    [{ directory: "not_offered" }, "not_offered", "这个服务版本还没有提供全球机场目录", 5_000],
    [{ directory: "unavailable" }, "unavailable", "全球机场目录暂时不可用", 5_000],
    [{ directoryProbe: "fail" }, "probe_failed", "没能检查全球机场目录", 5_000],
    // The probe's own bound is PROBE_TIMEOUT_MS (5s): this one is only decided when that bound expires.
    [{ directoryProbe: "stall" }, "probe_timeout", "检查全球机场目录超时", 10_000],
  ] as const) {
    test(`${reason}: the pilot answers, the range is stated, and nothing reads as "no results"`, async ({ page }) => {
      const session = await open(page, "/", fake);
      await expect(scope(page)).toHaveAttribute("data-reason", reason, { timeout: wait });
      await expect(scope(page)).toContainText(wording);
      await expect(scope(page)).toContainText("当前查询范围：20 站试点机场");
      await expect(page.getByTestId("airport-card")).toHaveCount(6);
      // A directory fault is never a zero-result page.
      await expect(page.getByTestId("no-match")).toHaveCount(0);
      await expect(page.getByTestId("unavailable")).toHaveCount(0);
      // Nothing of the directory itself was searched.
      expect(await directoryCalls(session)).toEqual([]);
      await expectNoHorizontalScroll(page);
    });
  }

  test("a directory condition the pilot cannot honour is said out loud, never silently dropped", async ({ page }) => {
    await open(page, "/?scope=all&country=JP&type=heliport", { directory: "not_configured" });
    await expect(scope(page)).toHaveAttribute("data-reason", "not_configured");
    const skipped = page.getByTestId("pilot-scope-skipped");
    await expect(skipped).toContainText("全部类型");
    await expect(skipped).toContainText("国家或地区");
    await expect(skipped).toContainText("机场类型");
    await expect(skipped).toContainText("试点查询没有使用这些条件");
    // The pilot's own list is what is shown.
    await expect(page.getByTestId("airport-card")).toHaveCount(6);
  });

  test("a plain q is answered by the pilot, with no claim about directory conditions", async ({ page }) => {
    await open(page, "/?q=hong", { directory: "not_configured" });
    await expect(scope(page)).toBeVisible();
    await expect(page.getByTestId("pilot-scope-skipped")).toHaveCount(0);
    await expect(page.getByTestId("airport-card")).toHaveCount(1);
    await expect(entryBox(page)).toHaveValue("hong");
  });

  test("a directory record's address is never the pilot's 'no such airport'", async ({ page }) => {
    for (const fake of [{ directory: "not_configured" }, { directory: "unavailable" }, { directoryProbe: "fail" }] as const) {
      await open(page, "/?dir=26535", fake);
      await expect(page.getByTestId("directory-record-closed")).toBeVisible();
      await expect(page.getByTestId("directory-record-closed")).toContainText("编号“26535”是全球目录里的记录");
      await expect(page.getByTestId("no-match")).toHaveCount(0);
      await expect(page.getByTestId("directory-detail")).toHaveCount(0);
      await page.getByRole("button", { name: "前往 20 站试点机场查询" }).click();
      await expect(page.getByTestId("airport-card")).toHaveCount(6);
    }
  });
});

test.describe("no flashing, and the reader's input is kept", () => {
  test("a slow READY probe shows one stable loading state, never the pilot list first", async ({ page }) => {
    await open(page, "/", { directoryProbeDelayMs: 900 });
    // The first screen is the loading card, and the pilot list is never rendered on the way to the directory.
    await expect(page.getByRole("status")).toContainText("正在准备机场查询");
    await expect(page.getByTestId("airport-card")).toHaveCount(0);
    await expect(page.getByTestId("directory-card").first()).toBeVisible({ timeout: 10_000 });
    await expect(page.getByTestId("airport-card")).toHaveCount(0);
  });

  test("a re-check leaves the pilot page and the typed query exactly as they were, and then switches over", async ({ page }) => {
    const session = await open(page, "/", { directory: "not_configured" });
    await expect(scope(page)).toBeVisible();
    await expect(page.getByTestId("airport-card")).toHaveCount(6);
    await entryBox(page).fill("hong");
    // While the re-check runs the page is not unmounted and the box is not cleared.
    await session.fake({ directory: "ready", directoryProbeDelayMs: 700 });
    await recheck(page).click();
    await expect(recheck(page)).toBeDisabled();
    await expect(recheck(page)).toContainText("正在检查");
    await expect(entryBox(page)).toHaveValue("hong");
    await expect(page.getByTestId("airport-card")).toHaveCount(6);
    // It answers READY: the same entry, now the directory, with the reader's draft still in the box.
    await expect(page.getByTestId("directory-card").first()).toBeVisible();
    await expect(entryBox(page)).toHaveValue("hong");
    await expect(scope(page)).toHaveCount(0);
  });

  test("a code searched on the pilot is still that code once the directory answers", async ({ page }) => {
    const session = await open(page, "/", { directory: "not_configured" });
    await expect(scope(page)).toBeVisible();
    await entryBox(page).fill("SBB");
    await page.getByRole("button", { name: "查找" }).click();
    // The pilot does not hold it, and says so under its stated range.
    await expect(page.getByTestId("no-match")).toContainText("SBB");
    await session.fake({ directory: "ready" });
    await recheck(page).click();
    await expect(page.getByTestId("directory-card")).toHaveCount(1);
    await expect(page.getByTestId("directory-card").first()).toContainText("Synthetic Beta Regional");
    await expect(entryBox(page)).toHaveValue("SBB");
  });

  test("a re-check that stays closed leaves the results alone", async ({ page }) => {
    await open(page, "/?q=synthetic", { directory: "not_configured" });
    await expect(page.getByTestId("airport-card")).toHaveCount(6);
    await entryBox(page).fill("hong");
    await recheck(page).click();
    await expect(scope(page)).toBeVisible();
    await expect(page.getByTestId("airport-card")).toHaveCount(6);
    await expect(entryBox(page)).toHaveValue("hong");
  });

  test("a re-check in progress cannot be started twice", async ({ page }) => {
    const session = await open(page, "/", { directory: "not_configured" });
    await expect(scope(page)).toBeVisible();
    const before = (await probes(session)).length;
    // A slow probe keeps the button busy (and disabled) while a second click arrives.
    await session.fake({ directoryProbeDelayMs: 700 });
    await recheck(page).click();
    await expect(recheck(page)).toBeDisabled();
    await recheck(page).click({ force: true });
    // The button goes busy before the probe is sent, so the probes are counted only once the check has been answered.
    await expect(recheck(page)).toBeEnabled({ timeout: 10_000 });
    expect((await probes(session)).length - before).toBe(1);
  });
});

test.describe("a directory that stops answering after it was READY", () => {
  for (const [fake, reason] of [
    [{ directory: "not_configured" }, "not_configured"],
    [{ directory: "unavailable" }, "unavailable"],
    [{ directory: "unavailable", directoryProbe: "fail" }, "probe_failed"],
  ] as const) {
    test(`${reason}: the next search falls back to the pilot, says why, and a re-check goes back`, async ({ page }) => {
      const session = await open(page, "/");
      await expect(page.getByTestId("directory-card").first()).toBeVisible();
      await session.fake(fake);
      await entryBox(page).fill("synthetic");
      await page.getByRole("button", { name: "查找" }).click();
      await expect(scope(page)).toHaveAttribute("data-reason", reason);
      await expect(scope(page)).toContainText("当前查询范围：20 站试点机场");
      // The pilot answers the same query; nothing reads as an outage of the page or as no results.
      await expect(page.getByTestId("airport-card")).toHaveCount(6);
      await expect(entryBox(page)).toHaveValue("synthetic");
      await expect(page.getByTestId("unavailable")).toHaveCount(0);
      await expect(page.getByTestId("no-match")).toHaveCount(0);
      expect(await probes(session)).toHaveLength(2);
      await session.fake({ directory: "ready", directoryProbe: undefined });
      await recheck(page).click();
      await expect(page.getByTestId("directory-card").first()).toBeVisible();
      await expect(entryBox(page)).toHaveValue("synthetic");
      await expect(scope(page)).toHaveCount(0);
    });
  }

  test("a code in the box is looked up in the pilot; a condition the pilot has not is named", async ({ page }) => {
    const session = await open(page, "/");
    await expect(page.getByTestId("directory-card").first()).toBeVisible();
    await session.fake({ directory: "unavailable" });
    await entryBox(page).fill("HKG");
    await page.getByRole("button", { name: "查找" }).click();
    await expect(page.getByTestId("airport-detail")).toHaveAttribute("data-iata", "HKG");
    await open(page, "/?country=JP&code=ZZ-0004", { directory: "unavailable" });
    await expect(page.getByTestId("pilot-scope-skipped")).toContainText("国家或地区、机场代码");
  });

  test("a record that can no longer be read says the directory is closed, not that the record is missing", async ({ page }) => {
    const session = await open(page, "/");
    await expect(page.getByTestId("directory-card").first()).toBeVisible();
    await session.fake({ directory: "not_configured" });
    await page.getByTestId("directory-card").first().click();
    await expect(page.getByTestId("directory-record-closed")).toHaveAttribute("data-reason", "not_configured");
    await expect(page.getByTestId("no-match")).toHaveCount(0);
  });

  test("one failed read of a directory that is still open stays in the directory, with a retry", async ({ page }) => {
    const session = await open(page, "/");
    await expect(page.getByTestId("directory-card").first()).toBeVisible();
    // While the page asks again it waits; it does not flash the failure or the pilot.
    await session.fake({ failNext: 1, directoryProbeDelayMs: 700 });
    await entryBox(page).fill("tokyo");
    await page.getByRole("button", { name: "查找" }).click();
    await expect(page.getByRole("status")).toContainText("正在重新检查全球机场目录");
    await expect(page.getByTestId("unavailable")).toHaveCount(0);
    await expect(page.getByTestId("unavailable")).toBeVisible();
    await expect(scope(page)).toHaveCount(0);
    await expect(page.getByTestId("airport-card")).toHaveCount(0);
    expect(await probes(session)).toHaveLength(2);
    await page.getByRole("button", { name: "重试" }).click();
    await expect(page.getByTestId("directory-card")).toHaveCount(1);
  });

  test("a further page that fails keeps what is shown, whatever became of the directory", async ({ page }) => {
    const session = await open(page, "/");
    await expect(page.getByTestId("directory-card")).toHaveCount(50);
    await session.fake({ directory: "unavailable" });
    await page.getByTestId("directory-more").click();
    await expect(page.getByTestId("directory-more-failed")).toBeVisible();
    await expect(page.getByTestId("directory-card")).toHaveCount(50);
    await expect(scope(page)).toHaveCount(0);
    expect(await probes(session)).toHaveLength(1);
  });
});

test.describe("a script of the directory that does not arrive", () => {
  test("the view's script fails: the pilot answers, and a re-check loads it", async ({ page }) => {
    await page.route(/\/DirectoryView-/, (route) => route.abort());
    await open(page, "/?q=synthetic");
    await expect(scope(page)).toHaveAttribute("data-reason", "view_failed");
    await expect(scope(page)).toContainText("全球机场目录的页面没能加载");
    await expect(page.getByTestId("airport-card")).toHaveCount(6);
    await page.unroute(/\/DirectoryView-/);
    await recheck(page).click();
    await expect(page.getByTestId("directory-card").first()).toBeVisible();
    await expect(entryBox(page)).toHaveValue("synthetic");
  });

  test("a script that never arrives is given up on in time, like a probe that never answers", async ({ page }) => {
    await page.route(/\/DirectoryView-/, () => {});
    await open(page, "/");
    await expect(scope(page)).toHaveAttribute("data-reason", "view_failed", { timeout: 10_000 });
    await expect(page.getByTestId("airport-card")).toHaveCount(6);
    await page.unroute(/\/DirectoryView-/);
    // The directory's client, before anything could be asked.
    await page.route(/\/synthetic-directory-query-/, () => {});
    await open(page, "/");
    await expect(scope(page)).toHaveAttribute("data-reason", "probe_timeout", { timeout: 10_000 });
    await expect(page.getByTestId("airport-card")).toHaveCount(6);
  });
});

test.describe("isolation", () => {
  test("the pilot, the airlines and the peers never wait for the probe and never depend on it", async ({ page }) => {
    // A probe that answers very late: nothing on these pages waits for it, and nothing is remounted by it.
    const session = await open(page, "/?airport=HKG", { directoryProbeDelayMs: 800 });
    await expect(page.getByTestId("airport-detail")).toHaveAttribute("data-iata", "HKG");
    await expect(page.getByTestId("peer-card")).toHaveCount(2);
    await page.waitForTimeout(300);
    expect(await session.calls()).toEqual(["GetAirport:HKG", "GetAirport:SZX", "GetAirport:CAN", "GetAirport:MFM"]);
    await page.goto("/?airline=ZL");
    await expect(page.getByTestId("airline-detail")).toBeVisible();
    // A probe that never answers does not hold a detail page back either.
    await open(page, "/?airport=HKG", { directoryProbe: "stall" });
    await expect(page.getByTestId("airport-detail")).toHaveAttribute("data-iata", "HKG");
  });

  test("whatever the directory says, the pilot and the airlines behave the same", async ({ page }) => {
    for (const directory of ["ready", "not_configured", "unavailable", "not_offered"] as const) {
      await open(page, "/?airport=HKG", { directory });
      await expect(page.getByTestId("airport-detail")).toHaveAttribute("data-iata", "HKG");
      await expect(page.getByTestId("peer-airports")).toBeVisible();
      await page.goto("/?airline=ZL");
      await expect(page.getByTestId("airline-detail")).toBeVisible();
    }
  });
});

test.describe("switching the backend", () => {
  test("a plain refresh follows the backend both ways", async ({ page }) => {
    await open(page, "/", { directory: "not_configured" });
    await expect(page.getByTestId("airport-card")).toHaveCount(6);
    // The backend changes between loads: an init script registered later runs later, so it wins on the next load.
    await page.addInitScript(() => {
      window.__flightFake = { ...window.__flightFake, directory: "ready" };
    });
    await page.reload();
    await expect(page.getByTestId("directory-card").first()).toBeVisible();
    await page.addInitScript(() => {
      window.__flightFake = { ...window.__flightFake, directory: "not_configured" };
    });
    await page.reload();
    await expect(scope(page)).toHaveAttribute("data-reason", "not_configured");
    await expect(page.getByTestId("airport-card")).toHaveCount(6);
  });
});
