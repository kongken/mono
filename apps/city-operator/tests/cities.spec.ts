import { expect, test, type Page } from "@playwright/test";
import { serializeGame } from "../src/engine/save.ts";
import { advanceDay, createGame } from "../src/engine/game.ts";
import { serve } from "./serve.ts";
import { box, cash, cityById, intersects, noOverflow, ready, sampleCellOf, strays, yenIn } from "./support.ts";

const SHANGHAI = "shanghai-core";
const HANGZHOU = "hangzhou-hubin-wulin";
const shanghai = cityById(SHANGHAI);
const hangzhou = cityById(HANGZHOU);
const CITIES = [
  { id: SHANGHAI, city: shanghai, short: "上海", district: "人民广场", name: "上海中心城区" },
  { id: HANGZHOU, city: hangzhou, short: "杭州", district: "武林广场", name: "杭州湖滨—武林广场" },
];
const ADDRESS = (id: string, h3?: string) => `/?city=${id}${h3 ? `#cell=${h3}` : ""}`;
const day = (page: Page) => page.getByTestId("hud-day");
const cityButton = (page: Page) => page.getByTestId("hud-city");
const storageOf = (page: Page) => page.evaluate(() => Object.fromEntries(Object.entries(localStorage)));

async function smallTargets(page: Page) {
  return page.evaluate(() =>
    [...document.querySelectorAll("button")]
      .filter((el) => {
        const r = el.getBoundingClientRect();
        return r.width > 0 && r.height > 0 && getComputedStyle(el).visibility !== "hidden";
      })
      .map((el) => ({ name: el.getAttribute("aria-label") ?? el.textContent?.trim() ?? "", w: Math.round(el.getBoundingClientRect().width), h: Math.round(el.getBoundingClientRect().height) }))
      .filter((b) => b.w < 44 || b.h < 44),
  );
}

for (const c of CITIES) {
  test(`${c.short}: pick a site, trade to the 30-day summary, leave and come back to the same game`, async ({ page, context }) => {
    const net = await serve(context);
    const h3 = sampleCellOf(c.city, c.district);
    await page.goto(ADDRESS(c.id, h3));
    await ready(page, c.city);
    await expect(cityButton(page)).toContainText(c.short);
    await expect(day(page)).toContainText("第 1 / 30 天");
    await expect(page.getByTestId("drawer")).toBeVisible();
    await expect(page.getByRole("heading", { level: 2, name: c.district })).toBeVisible();
    await expect(page.getByTestId("drawer-h3")).toHaveText(h3);
    await expect(page.getByLabel("地图署名")).toBeVisible();
    // Site chosen and shop opened.
    await page.getByRole("button", { name: "开店 咖啡店" }).click();
    await expect(cash(page)).toHaveText("¥82,000");
    // Operate, leave in the middle (a reload is the page being closed and opened again), come back to the same game.
    const next = page.getByRole("button", { name: "推进下一日" });
    for (let i = 0; i < 12; i++) await next.click();
    await expect(day(page)).toContainText("第 13 / 30 天");
    const cashMid = await cash(page).textContent();
    await page.reload();
    await ready(page, c.city);
    await expect(day(page)).toContainText("第 13 / 30 天");
    await expect(cash(page)).toHaveText(cashMid!);
    // The address is not needed to come back: the city that was open is the one that opens.
    await page.goto("/");
    await ready(page, c.city);
    await expect(cityButton(page)).toContainText(c.short);
    await expect(day(page)).toContainText("第 13 / 30 天");
    await expect(cash(page)).toHaveText(cashMid!);
    await page.getByRole("button", { name: "经营报表" }).click();
    await expect(page.getByTestId("report")).toContainText("咖啡店");
    await page.getByRole("button", { name: "关闭报表" }).click();
    // On to the end of the challenge.
    for (let i = 0; i < 18; i++) await next.click();
    const summary = page.getByTestId("summary");
    await expect(summary).toBeVisible();
    await expect(summary).toContainText(/评级|等级|S|A|B|C|D/);
    await expect(day(page)).toContainText("第 31");
    await page.getByTestId("summary").getByRole("button", { name: /继续/ }).click();
    await expect(page.getByTestId("summary")).toHaveCount(0);
    await expect(day(page)).toContainText("沙盒 · 第 31 天");
    // Nothing but the style host was asked for anything, and the map was drawn.
    expect(strays(net)).toEqual([]);
    await expect.poll(() => net.tiles).toBeGreaterThan(0);
    expect(await noOverflow(page)).toBe(true);
  });
}

test("the city chooser lists both cities with their state, and choosing one opens that city's own map and rules", async ({ page, context }) => {
  await serve(context);
  await page.goto("/");
  await ready(page, shanghai);
  await expect(cityButton(page)).toContainText("上海");
  await cityButton(page).click();
  const panel = page.getByTestId("city-panel");
  await expect(panel).toBeVisible();
  await expect(panel.getByRole("button", { name: /上海中心城区/ })).toHaveAttribute("aria-pressed", "true");
  await expect(panel.getByRole("button", { name: /杭州湖滨—武林广场/ })).toHaveAttribute("aria-pressed", "false");
  await expect(panel).toContainText(`${shanghai.cells.length} 个 H3 格子`);
  await expect(panel).toContainText(`${hangzhou.cells.length} 个 H3 格子`);
  await expect(panel.locator('[data-city="hangzhou-hubin-wulin"]')).toContainText("尚未开局");
  await panel.getByRole("button", { name: /杭州湖滨—武林广场/ }).click();
  await expect(panel).toHaveCount(0);
  await ready(page, hangzhou);
  await expect(cityButton(page)).toContainText("杭州");
  expect(new URL(page.url()).searchParams.get("city")).toBe(HANGZHOU);
  await expect(day(page)).toContainText("第 1 / 30 天");
  await expect(cash(page)).toHaveText("¥100,000");
  // The rules and data note are Hangzhou's own.
  await page.getByRole("button", { name: "菜单" }).click();
  await expect(page.getByTestId("menu")).toContainText("杭州湖滨—武林广场");
  await expect(page.getByTestId("menu")).toContainText(`${hangzhou.cells.length} 个 H3 格子`);
  await page.getByRole("button", { name: "关闭菜单" }).click();
  await expect(page.getByLabel("地图署名").getByRole("link", { name: "Data from OpenStreetMap" })).toBeVisible();
  // The browser's back button goes back to the city that was open.
  await page.goBack();
  await ready(page, shanghai);
  await expect(cityButton(page)).toContainText("上海");
  // Choosing the city that is open only closes the chooser.
  await cityButton(page).click();
  await page.getByTestId("city-panel").getByRole("button", { name: /上海中心城区/ }).click();
  await expect(page.getByTestId("city-panel")).toHaveCount(0);
  await expect(day(page)).toContainText("第 1 / 30 天");
});

test("the games of the two cities are kept apart: each keeps its own day, cash and save, and a reset in one leaves the other", async ({ page, context }) => {
  await serve(context);
  await page.goto(ADDRESS(SHANGHAI, sampleCellOf(shanghai, "人民广场")));
  await ready(page, shanghai);
  await page.getByRole("button", { name: "开店 咖啡店" }).click();
  const next = page.getByRole("button", { name: "推进下一日" });
  for (let i = 0; i < 2; i++) await next.click();
  await expect(day(page)).toContainText("第 3 / 30 天");
  const shanghaiCash = await cash(page).textContent();
  const shanghaiSave = (await storageOf(page))["city-operator:save:v1"];
  expect(shanghaiSave).toBeTruthy();

  await cityButton(page).click();
  await expect(page.getByTestId("city-panel").locator('[data-city="shanghai-core"]')).toContainText("第 3 / 30 天");
  await page.getByTestId("city-panel").getByRole("button", { name: /杭州湖滨—武林广场/ }).click();
  await ready(page, hangzhou);
  await expect(day(page)).toContainText("第 1 / 30 天");
  await expect(cash(page)).toHaveText("¥100,000");
  await page.goto(ADDRESS(HANGZHOU, sampleCellOf(hangzhou, "武林广场")));
  await ready(page, hangzhou);
  await page.getByRole("button", { name: "开店 便利店" }).click();
  for (let i = 0; i < 4; i++) await next.click();
  await expect(day(page)).toContainText("第 5 / 30 天");
  const hangzhouCash = await cash(page).textContent();

  const keys = await storageOf(page);
  expect(keys["city-operator:save:v1"]).toBe(shanghaiSave); // Shanghai's save is byte for byte what it was
  expect(JSON.parse(keys["city-operator:save:v1:hangzhou-hubin-wulin"]).state.cityId).toBe(HANGZHOU);
  expect(JSON.parse(keys["city-operator:save:v1"]).state.cityId).toBe(SHANGHAI);

  // Back in Shanghai, the game is where it was left.
  await page.goto(ADDRESS(SHANGHAI));
  await ready(page, shanghai);
  await expect(day(page)).toContainText("第 3 / 30 天");
  await expect(cash(page)).toHaveText(shanghaiCash!);
  // ...and the same for Hangzhou.
  await page.goto(ADDRESS(HANGZHOU));
  await ready(page, hangzhou);
  await expect(day(page)).toContainText("第 5 / 30 天");
  await expect(cash(page)).toHaveText(hangzhouCash!);

  // Resetting Hangzhou clears Hangzhou's save only.
  await page.getByRole("button", { name: "菜单" }).click();
  await page.getByRole("button", { name: "重置存档" }).click();
  await page.getByRole("alertdialog").getByRole("button", { name: "确定" }).click();
  await expect(day(page)).toContainText("第 1 / 30 天");
  const after = await storageOf(page);
  expect(after["city-operator:save:v1"]).toBe(shanghaiSave);
  await page.goto(ADDRESS(SHANGHAI));
  await ready(page, shanghai);
  await expect(day(page)).toContainText("第 3 / 30 天");
});

test("a Shanghai save made before there was a chooser is read as before, and opening Hangzhou neither reads nor overwrites it", async ({ page, context }) => {
  await serve(context);
  // The save an earlier version left: the original key, two days into the game. Written once, so a reload does not reset it.
  const old = serializeGame(advanceDay(advanceDay(createGame(shanghai), shanghai), shanghai));
  await page.addInitScript((text) => {
    if (!localStorage.getItem("city-operator:save:v1")) localStorage.setItem("city-operator:save:v1", text);
  }, old);
  await page.goto("/");
  await ready(page, shanghai);
  await expect(cityButton(page)).toContainText("上海");
  await expect(day(page)).toContainText("第 3 / 30 天");
  await expect(page.getByRole("alert").filter({ hasText: "本地存档" })).toHaveCount(0);

  await page.goto(ADDRESS(HANGZHOU));
  await ready(page, hangzhou);
  await expect(day(page)).toContainText("第 1 / 30 天");
  await expect(cash(page)).toHaveText("¥100,000");
  await page.getByRole("button", { name: "推进下一日" }).click();
  const keys = await storageOf(page);
  expect(keys["city-operator:save:v1"]).toBe(old);
  expect(JSON.parse(keys["city-operator:save:v1:hangzhou-hubin-wulin"]).state.day).toBe(2);

  await page.goto(ADDRESS(SHANGHAI));
  await ready(page, shanghai);
  await expect(day(page)).toContainText("第 3 / 30 天");
});

test("a broken save of one city is said in that city only; the other city opens clean", async ({ page, context }) => {
  await serve(context);
  await page.addInitScript(() => {
    if (!localStorage.getItem("city-operator:save:v1:hangzhou-hubin-wulin")) localStorage.setItem("city-operator:save:v1:hangzhou-hubin-wulin", "{broken");
  });
  await page.goto(ADDRESS(HANGZHOU));
  await ready(page, hangzhou);
  await expect(page.getByRole("alert").filter({ hasText: "本地存档无法读取" })).toBeVisible();
  await page.goto(ADDRESS(SHANGHAI));
  await ready(page, shanghai);
  await expect(page.getByRole("alert").filter({ hasText: "本地存档" })).toHaveCount(0);
  await expect(day(page)).toContainText("第 1 / 30 天");
});

test("an address that names no known city opens the default city, not an error", async ({ page, context }) => {
  await serve(context);
  await page.goto("/?city=atlantis");
  await ready(page, shanghai);
  await expect(cityButton(page)).toContainText("上海");
  await expect(day(page)).toContainText("第 1 / 30 天");
});

test("Hangzhou: the hexagons of its own map are the ones clicked, West Lake is left empty, and the event banner names Hangzhou places", async ({ page, context }) => {
  await serve(context);
  await page.goto(ADDRESS(HANGZHOU));
  await ready(page, hangzhou);
  await expect(page.getByTestId("map")).toHaveAttribute("data-hex-count", String(hangzhou.cells.length));
  expect(hangzhou.cells.length).not.toBe(shanghai.cells.length);
  // A Shanghai cell in a Hangzhou address is not a cell of Hangzhou: nothing opens.
  await page.goto(ADDRESS(HANGZHOU, sampleCellOf(shanghai, "人民广场")));
  await ready(page, hangzhou);
  await expect(page.getByTestId("drawer")).toHaveCount(0);
  const next = page.getByRole("button", { name: "推进下一日" });
  for (let i = 0; i < 12 && (await page.getByTestId("hud-event").count()) === 0; i++) await next.click();
  const banner = page.getByTestId("hud-event");
  await expect(banner).toBeVisible();
  await expect(banner).not.toContainText(/外滩|陆家嘴|豫园/);
  await expect(banner).toContainText(/全城|武林广场|西湖文化广场|湖滨|河坊街|交通评分/);
});

for (const c of CITIES) {
  test(`${c.short}: the screen fits, and the drawer, report, menu and city panel keep clear of the credits and the HUD`, async ({ page, context }) => {
    await serve(context);
    const mobile = test.info().project.name === "mobile";
    await page.goto(ADDRESS(c.id, sampleCellOf(c.city, c.district)));
    await ready(page, c.city);
    const viewport = page.viewportSize()!;
    const credits = await box(page.getByLabel("地图署名"));
    const hud = await box(page.getByLabel("经营面板"));
    expect(hud.x + hud.width).toBeLessThanOrEqual(viewport.width);
    expect(await noOverflow(page)).toBe(true);
    expect(await smallTargets(page)).toEqual([]);
    const drawer = await box(page.getByTestId("drawer"));
    expect(drawer.y + drawer.height).toBeLessThanOrEqual(viewport.height + 0.5);
    expect(intersects(drawer, credits)).toBe(false);
    expect(intersects(drawer, hud)).toBe(false);
    expect(credits.y + credits.height).toBeGreaterThan(viewport.height - 40);

    await cityButton(page).click();
    const panel = await box(page.getByTestId("city-panel"));
    expect(panel.x).toBeGreaterThanOrEqual(0);
    expect(panel.x + panel.width).toBeLessThanOrEqual(viewport.width + 0.5);
    expect(panel.y + panel.height).toBeLessThanOrEqual(viewport.height + 0.5);
    expect(intersects(panel, credits)).toBe(false);
    if (mobile) await expect(page.getByTestId("drawer")).toHaveCount(0); // one sheet at a time on a phone
    expect(await noOverflow(page)).toBe(true);
    expect(await smallTargets(page)).toEqual([]);
    await page.getByRole("button", { name: "关闭选择城市" }).click();

    await page.getByRole("button", { name: "经营报表" }).click();
    const report = await box(page.getByTestId("report"));
    expect(intersects(report, credits)).toBe(false);
    expect(intersects(report, hud)).toBe(false);
    expect(report.y + report.height).toBeLessThanOrEqual(viewport.height + 0.5);
    await page.getByRole("button", { name: "关闭报表" }).click();
    await page.getByRole("button", { name: "菜单" }).click();
    const menu = await box(page.getByTestId("menu"));
    expect(intersects(menu, credits)).toBe(false);
    expect(menu.y + menu.height).toBeLessThanOrEqual(viewport.height + 0.5);
  });

  test(`${c.short}: when the credits wrap onto several lines the panels still sit above them`, async ({ page, context }) => {
    await serve(context);
    await page.goto(ADDRESS(c.id, sampleCellOf(c.city, c.district)));
    await ready(page, c.city);
    await page.addStyleTag({ content: ".credits { font-size: 15px; letter-spacing: 0.4px; }" });
    const viewport = page.viewportSize()!;
    if (viewport.width < 500) await expect.poll(async () => (await box(page.getByLabel("地图署名"))).height).toBeGreaterThan(40);
    await expect.poll(async () => intersects(await box(page.getByTestId("drawer")), await box(page.getByLabel("地图署名")))).toBe(false);
    await cityButton(page).click();
    await expect.poll(async () => intersects(await box(page.getByTestId("city-panel")), await box(page.getByLabel("地图署名")))).toBe(false);
    expect(await noOverflow(page)).toBe(true);
    expect(await smallTargets(page)).toEqual([]);
  });
}

test("playing a day in Hangzhou changes the cash by the day's net, like any city", async ({ page, context }) => {
  await serve(context);
  await page.goto(ADDRESS(HANGZHOU, sampleCellOf(hangzhou, "湖滨")));
  await ready(page, hangzhou);
  await page.getByRole("button", { name: "开店 咖啡店" }).click();
  const before = yenIn(await cash(page).textContent());
  await page.getByRole("button", { name: "推进下一日" }).click();
  await expect(day(page)).toContainText("第 2 / 30 天");
  const profit = yenIn(await page.getByTestId("hud-profit").locator("strong").textContent());
  expect(yenIn(await cash(page).textContent())).toBe(before + profit);
});
