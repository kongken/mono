import { expect, test, type Page } from "@playwright/test";
import { serve } from "./serve.ts";
import { box, intersects, noOverflow, openSample, ready } from "./support.ts";

/** Every button a person may press, with the box it takes: 44 pixels is the least a fingertip needs. */
async function smallTargets(page: Page) {
  return page.evaluate(() => {
    const visible = (el: Element) => {
      const r = el.getBoundingClientRect();
      const style = getComputedStyle(el);
      return r.width > 0 && r.height > 0 && style.visibility !== "hidden" && style.display !== "none";
    };
    return [...document.querySelectorAll("button")]
      .filter(visible)
      .map((el) => {
        const r = el.getBoundingClientRect();
        return { name: el.getAttribute("aria-label") ?? el.textContent?.trim() ?? "", width: Math.round(r.width), height: Math.round(r.height) };
      })
      .filter((b) => b.width < 44 || b.height < 44);
  });
}

test("the game screen fits the window and its buttons are fingertip-sized", async ({ page, context }) => {
  await serve(context);
  await page.goto("/");
  await ready(page);
  expect(await noOverflow(page)).toBe(true);
  expect(await smallTargets(page)).toEqual([]);
  const hud = await box(page.getByLabel("经营面板"));
  const viewport = page.viewportSize()!;
  expect(hud.x).toBeGreaterThanOrEqual(0);
  expect(hud.x + hud.width).toBeLessThanOrEqual(viewport.width);
  // The heat views scroll sideways inside their own strip; the page itself does not.
  const chips = await box(page.getByRole("group", { name: "热力图视角" }));
  expect(chips.x + chips.width).toBeLessThanOrEqual(viewport.width);
  expect(intersects(hud, chips)).toBe(false);
});

test("the cell drawer, the report and the menu stay on screen, do not cover the credits or the HUD, and fit the window", async ({ page, context }) => {
  await serve(context);
  const mobile = test.info().project.name === "mobile";
  await openSample(page);
  const viewport = page.viewportSize()!;
  const credits = await box(page.getByLabel("地图署名"));
  const hud = await box(page.getByLabel("经营面板"));
  const drawer = await box(page.getByTestId("drawer"));
  expect(drawer.x).toBeGreaterThanOrEqual(0);
  expect(drawer.x + drawer.width).toBeLessThanOrEqual(viewport.width + 0.5);
  expect(drawer.y + drawer.height).toBeLessThanOrEqual(viewport.height + 0.5);
  expect(drawer.y).toBeGreaterThanOrEqual(0);
  expect(intersects(drawer, credits)).toBe(false);
  expect(intersects(drawer, hud)).toBe(false);
  expect(await noOverflow(page)).toBe(true);
  expect(await smallTargets(page)).toEqual([]);
  // The credits are on screen at the lower left.
  expect(credits.x).toBeLessThan(40);
  expect(credits.y + credits.height).toBeGreaterThan(viewport.height - 40);

  // The drawer scrolls inside itself down to the last trial and its button.
  await page.getByTestId("estimate-hotel").scrollIntoViewIfNeeded();
  await expect(page.getByRole("button", { name: "开店 精品酒店" })).toBeVisible();

  await page.getByRole("button", { name: "经营报表" }).click();
  const report = await box(page.getByTestId("report"));
  expect(report.x).toBeGreaterThanOrEqual(0);
  expect(report.x + report.width).toBeLessThanOrEqual(viewport.width + 0.5);
  expect(report.y + report.height).toBeLessThanOrEqual(viewport.height + 0.5);
  expect(intersects(report, credits)).toBe(false);
  expect(intersects(report, hud)).toBe(false);
  if (mobile) await expect(page.getByTestId("drawer")).toHaveCount(0); // one sheet at a time on a phone
  else expect(intersects(report, await box(page.getByTestId("drawer")))).toBe(false);
  expect(await noOverflow(page)).toBe(true);
  expect(await smallTargets(page)).toEqual([]);
  await page.getByRole("button", { name: "关闭报表" }).click();

  await page.getByRole("button", { name: "菜单" }).click();
  const menu = await box(page.getByTestId("menu"));
  expect(menu.x + menu.width).toBeLessThanOrEqual(viewport.width + 0.5);
  expect(menu.y + menu.height).toBeLessThanOrEqual(viewport.height + 0.5);
  expect(intersects(menu, credits)).toBe(false);
  expect(await noOverflow(page)).toBe(true);
});

test("with shops, a result and the summary on screen nothing overflows or hides the credits", async ({ page, context }) => {
  await serve(context);
  await openSample(page);
  await page.getByRole("button", { name: "开店 咖啡店" }).click();
  await page.getByRole("button", { name: "开店 便利店" }).click();
  for (let i = 0; i < 3; i++) await page.getByRole("button", { name: "推进下一日" }).click();
  await page.getByRole("button", { name: "经营报表" }).click();
  await page.getByTestId("report").getByRole("tab", { name: "现金流" }).click();
  await expect(page.getByTestId("chart-cash")).toBeVisible();
  expect(await noOverflow(page)).toBe(true);
  await page.getByTestId("report").getByRole("tab", { name: "排行榜" }).click();
  expect(await noOverflow(page)).toBe(true);
  expect(await smallTargets(page)).toEqual([]);
  await page.getByRole("button", { name: "关闭报表" }).click();
  for (let i = 0; i < 27; i++) await page.getByRole("button", { name: "推进下一日" }).click();
  const summary = page.getByTestId("summary");
  await expect(summary).toBeVisible();
  const frame = await box(summary);
  const viewport = page.viewportSize()!;
  const credits = await box(page.getByLabel("地图署名"));
  expect(frame.x).toBeGreaterThanOrEqual(0);
  expect(frame.x + frame.width).toBeLessThanOrEqual(viewport.width);
  expect(frame.y + frame.height).toBeLessThanOrEqual(viewport.height);
  expect(intersects(frame, credits)).toBe(false);
  expect(await noOverflow(page)).toBe(true);
  expect(await smallTargets(page)).toEqual([]);
});

test("when the credits wrap onto several lines (a wider font), the panels still sit above them", async ({ page, context }) => {
  await serve(context);
  await openSample(page);
  // A larger, wider credit text stands in for a system font that is wider than the one on a developer's machine.
  await page.addStyleTag({ content: ".credits { font-size: 15px; letter-spacing: 0.4px; }" });
  const viewport = page.viewportSize()!;
  if (viewport.width < 500) await expect.poll(async () => (await box(page.getByLabel("地图署名"))).height).toBeGreaterThan(40); // it did wrap
  const credits = await box(page.getByLabel("地图署名"));
  await expect.poll(async () => intersects(await box(page.getByTestId("drawer")), await box(page.getByLabel("地图署名")))).toBe(false);
  const drawer = await box(page.getByTestId("drawer"));
  expect(drawer.y + drawer.height).toBeLessThanOrEqual(credits.y + 0.5);
  expect(await noOverflow(page)).toBe(true);
  await page.getByRole("button", { name: "经营报表" }).click();
  const report = await box(page.getByTestId("report"));
  expect(intersects(report, await box(page.getByLabel("地图署名")))).toBe(false);
  await page.getByRole("button", { name: "关闭报表" }).click();
  await page.getByRole("button", { name: "菜单" }).click();
  expect(intersects(await box(page.getByTestId("menu")), await box(page.getByLabel("地图署名")))).toBe(false);
  expect(await smallTargets(page)).toEqual([]);
});
