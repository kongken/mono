import { expect, test } from "@playwright/test";
import { expectNoHorizontalScroll, open, search, searchAirlines } from "./support";

// Layout of the Pigment Mist restyle (DESIGN.md, src/styles/tokens.css): every screen and state of both lookups
// fits the viewport without sideways scrolling (1280 and 390 wide), and the page really takes its colours from
// the token file. Behaviour is covered by flight.spec.ts and airline.spec.ts; this file only looks at the surface.

const tokenColour = (page: import("@playwright/test").Page, token: string) =>
  page.evaluate((name) => {
    const probe = document.createElement("span");
    probe.style.color = `var(${name})`;
    document.body.append(probe);
    const value = getComputedStyle(probe).color;
    probe.remove();
    return value;
  }, token);

test.describe("no sideways scrolling in any state", () => {
  test("airports: browse, results, detail, unknown values, no match, truncation, outage, loading", async ({ page }) => {
    await open(page, "/", { directory: "not_configured" });
    await expect(page.getByTestId("airport-card")).toHaveCount(6);
    await expectNoHorizontalScroll(page);

    await search(page, "Synthetic");
    await expect(page.getByTestId("airport-card").first()).toBeVisible();
    await expectNoHorizontalScroll(page);

    await search(page, "nowhere-at-all-with-a-fairly-long-search-text-that-keeps-going-and-going");
    await expect(page.getByTestId("no-match")).toBeVisible();
    await expectNoHorizontalScroll(page);

    await page.goto("/?airport=HKG");
    await expect(page.getByTestId("official-link")).toBeVisible();
    await expectNoHorizontalScroll(page);

    await page.goto("/?airport=ZZZA");
    await expect(page.getByTestId("fact-timezone")).toContainText("未知");
    await expectNoHorizontalScroll(page);

    await page.goto("/?airport=QQQ");
    await expect(page.getByTestId("no-match")).toBeVisible();
    await expectNoHorizontalScroll(page);
  });

  test("airports: truncated list, outage and slow answer", async ({ page }) => {
    await open(page, "/?q=Synthetic", { directory: "not_configured", maxResults: 2 });
    await expect(page.getByTestId("truncated")).toBeVisible();
    await expectNoHorizontalScroll(page);

    const down = await page.context().newPage();
    await open(down, "/?q=hong", { directory: "not_configured", down: true });
    await expect(down.getByTestId("unavailable")).toBeVisible();
    await expectNoHorizontalScroll(down);

    const slow = await page.context().newPage();
    await open(slow, "/?airport=HKG", { delayMs: 1500 });
    await expect(slow.getByRole("status")).toBeVisible();
    await expectNoHorizontalScroll(slow);
  });

  test("the directory entry: the READY list, a record, the pilot notice and the pilot entry, at this width", async ({ page }) => {
    await open(page, "/");
    await expect(page.getByTestId("directory-card").first()).toBeVisible();
    await expectNoHorizontalScroll(page);
    await page.goto("/?dir=26535");
    await expect(page.getByTestId("directory-pilot-entry")).toBeVisible();
    await expectNoHorizontalScroll(page);
    // The one entry while the directory is not open: the notice and its re-check sit above the pilot's own list.
    await open(page, "/", { directory: "not_configured" });
    await expect(page.getByTestId("pilot-scope")).toBeVisible();
    await expectNoHorizontalScroll(page);
    await page.goto("/?dir=26535");
    await expect(page.getByTestId("directory-record-closed")).toBeVisible();
    await expectNoHorizontalScroll(page);
  });

  test("airlines: browse, results, detail, no match, outage, not configured", async ({ page }) => {
    await open(page, "/?view=airlines");
    await expect(page.getByTestId("airline-card")).toHaveCount(6);
    await expectNoHorizontalScroll(page);

    await searchAirlines(page, "Synthetic");
    await expect(page.getByTestId("airline-card").first()).toBeVisible();
    await expectNoHorizontalScroll(page);

    await searchAirlines(page, "nowhere-at-all-with-a-fairly-long-search-text-that-keeps-going-and-going");
    await expect(page.getByTestId("no-match")).toBeVisible();
    await expectNoHorizontalScroll(page);

    for (const code of ["ZL", "ZH"]) {
      await page.goto(`/?airline=${code}`);
      await expect(page.getByTestId("airline-detail")).toBeVisible();
      await expectNoHorizontalScroll(page);
    }

    const down = await page.context().newPage();
    await open(down, "/?view=airlines", { down: true });
    await expect(down.getByTestId("unavailable")).toBeVisible();
    await expectNoHorizontalScroll(down);

    const none = await page.context().newPage();
    await open(none, "/?view=airlines", { airlinesNotConfigured: true });
    await expect(none.getByTestId("airlines-not-configured")).toBeVisible();
    await expectNoHorizontalScroll(none);
  });
});

test.describe("Pigment Mist surface", () => {
  test("the page, the primary card and the primary button take their colours from the tokens", async ({ page }) => {
    await open(page, "/", { directory: "not_configured" });
    await expect(page.getByTestId("airport-card")).toHaveCount(6);
    await page.emulateMedia({ colorScheme: "light" });
    const body = await page.evaluate(() => getComputedStyle(document.body).backgroundColor);
    expect(body).toBe(await tokenColour(page, "--pm-canvas").then((c) => c.replace("color", "background-color")));
    const button = page.getByRole("button", { name: "查找" });
    expect(await button.evaluate((el) => getComputedStyle(el).backgroundColor)).toBe(await tokenColour(page, "--pm-slate"));
    // 50pt tall, 14pt radius.
    expect(await button.evaluate((el) => [el.getBoundingClientRect().height, getComputedStyle(el).borderTopLeftRadius])).toEqual([50, "14px"]);
  });

  test("the style's signature is there: a nine-step value strip, a segmented mode switch and one tonal card", async ({ page }) => {
    await open(page, "/", { directory: "not_configured" });
    await expect(page.getByTestId("value-strip").locator("span")).toHaveCount(9);
    await expect(page.getByTestId("nav-airports")).toHaveAttribute("aria-current", "page");
    await expect(page.locator(".pm-tonal")).toHaveCount(1);
  });

  test("no external font or script is requested", async ({ page }) => {
    const session = await open(page, "/", { directory: "not_configured" });
    await expect(page.getByTestId("airport-card")).toHaveCount(6);
    const origin = new URL(page.url()).origin;
    expect(session.requests.filter((url) => !url.startsWith(origin))).toEqual([]);
  });
});
