import { expect, test } from "@playwright/test";
import { HEAT_LABEL, HEAT_MODES } from "../src/lib/heat.ts";
import { serve, TILE_HOST } from "./serve.ts";
import { cash, city, noOverflow, openSample, ready, sampleCell, strays, yenIn } from "./support.ts";

test("the map and the H3 heat layer load from the example tile host only, and the credits are visible links", async ({ page, context }) => {
  const net = await serve(context);
  await page.goto("/");
  await ready(page);
  await expect(page.getByTestId("hud-day")).toContainText("第 1 / 30 天");
  await expect(page.getByTestId("hud-day")).toContainText("周一");
  await expect(cash(page)).toHaveText("¥100,000");
  await expect(page.getByTestId("map")).toHaveAttribute("data-heat-mode", "overall");
  const credits = page.getByLabel("地图署名");
  await expect(credits).toBeVisible();
  await expect(credits.getByRole("link", { name: "OpenFreeMap" })).toHaveAttribute("href", "https://openfreemap.org");
  await expect(credits.getByRole("link", { name: "© OpenMapTiles" })).toHaveAttribute("href", "https://www.openmaptiles.org/");
  await expect(credits.getByRole("link", { name: "Data from OpenStreetMap" })).toHaveAttribute("href", "https://www.openstreetmap.org/copyright");
  await expect(credits).toContainText("(ODbL)");
  // Only the configured tile host is asked; the game itself fetches nothing from any data provider.
  expect(net.style).toBeGreaterThan(0);
  expect(net.tilejson).toBeGreaterThan(0);
  await expect.poll(() => net.tiles).toBeGreaterThan(0);
  expect(strays(net)).toEqual([]);
  expect(await noOverflow(page)).toBe(true);
  expect(TILE_HOST).toBe("tiles.example.test");
});

test("each heat view repaints the hexagons and has its own legend", async ({ page, context }) => {
  await serve(context);
  await page.goto("/");
  await ready(page);
  const map = page.getByTestId("map");
  const shots: Buffer[] = [];
  for (const mode of HEAT_MODES) {
    await page.getByRole("button", { name: HEAT_LABEL[mode], exact: true }).click();
    await expect(page.getByRole("button", { name: HEAT_LABEL[mode], exact: true })).toHaveAttribute("aria-pressed", "true");
    await expect(map).toHaveAttribute("data-heat-mode", mode);
    await expect(page.getByTestId("legend")).toBeVisible();
    await page.waitForTimeout(500);
    shots.push(await map.screenshot());
  }
  // Seven views, seven different pictures (the "mine" view starts with no shop of the player's).
  const distinct = new Set(shots.map((b) => b.toString("base64")));
  expect(distinct.size).toBeGreaterThanOrEqual(6);
  await page.getByRole("button", { name: "我的门店", exact: true }).click();
  await expect(page.getByTestId("legend")).toContainText("咖啡店");
  await page.getByRole("button", { name: "地租与竞争", exact: true }).click();
  await expect(page.getByTestId("legend")).toContainText("高租");
});

test("tapping a hexagon opens its scores, the real geography behind them and a profit trial for the four types", async ({ page, context }) => {
  await serve(context);
  await page.goto("/");
  await ready(page);
  // The map centre of the opening view is inside the city; a tap there lands on a hexagon.
  const frame = (await page.getByTestId("map").boundingBox())!;
  await page.mouse.click(frame.x + frame.width / 2, frame.y + frame.height / 2 + 60);
  const drawer = page.getByTestId("drawer");
  await expect(drawer).toBeVisible();
  await expect(drawer.getByTestId("drawer-h3")).toHaveText(/^89[0-9a-f]{13}$/);
  for (const dim of ["人口", "交通", "商业", "办公", "旅游"]) await expect(drawer.getByLabel("评分")).toContainText(dim);
  await expect(drawer.getByLabel("地理明细")).toContainText("地铁站");
  await expect(drawer.getByLabel("地理明细")).toContainText("办公楼");
  await expect(drawer.getByTestId("trade-area")).toContainText("相邻商圈");
  for (const type of ["coffee", "convenience", "restaurant", "hotel"]) {
    const card = drawer.getByTestId(`estimate-${type}`);
    await expect(card).toBeVisible();
    for (const label of ["日客流", "日营收", "租金", "原料", "管理费", "预估日净利", "回本"]) await expect(card).toContainText(label);
  }
  await page.getByRole("button", { name: "关闭详情" }).click();
  await expect(drawer).toHaveCount(0);
});

test("a link names the cell, and the hexagon of that link opens", async ({ page, context }) => {
  await serve(context);
  const h3 = sampleCell("陆家嘴");
  await page.goto(`/#cell=${h3}`);
  await ready(page);
  await expect(page.getByTestId("drawer-h3")).toHaveText(h3);
  await expect(page.getByRole("heading", { level: 2, name: city.districts[city.cells[city.indexOf.get(h3)!].district] })).toBeVisible();
  await expect(page).toHaveURL(new RegExp(`#cell=${h3}$`));
  await expect(page.getByTestId("map")).toHaveAttribute("data-selected", h3);
});

test("opening a shop takes the build price, shows up in the cell and on the map, and refuses a second one of the same kind", async ({ page, context }) => {
  await serve(context);
  await openSample(page);
  const shopsOnMap = async () => Number(await page.getByTestId("map").getAttribute("data-shop-count"));
  const start = await shopsOnMap();
  await page.getByRole("button", { name: "开店 咖啡店" }).click();
  await expect(cash(page)).toHaveText("¥82,000");
  await expect.poll(shopsOnMap).toBe(start + 1);
  await expect(page.getByTestId("shop-coffee")).toBeVisible();
  await expect(page.getByTestId("trade-area")).toContainText("我 1");
  await expect(page.getByRole("status").filter({ hasText: "已开业" })).toBeVisible();
  await expect(page.getByRole("button", { name: "开店 咖啡店" })).toBeDisabled();
  await page.getByRole("button", { name: "开店 便利店" }).click();
  await expect(cash(page)).toHaveText("¥57,000");
  await expect.poll(shopsOnMap).toBe(start + 2);
});

test("a shop with too little cash behind it is refused with the reason", async ({ page, context }) => {
  await serve(context);
  await openSample(page);
  // Spend the money: hotel 85k, then 15k is left, which is not enough for a restaurant.
  await page.getByRole("button", { name: "开店 精品酒店" }).click();
  await expect(cash(page)).toHaveText("¥15,000");
  const restaurant = page.getByRole("button", { name: "开店 餐厅" });
  await expect(restaurant).toBeDisabled();
  await expect(page.getByTestId("estimate-restaurant")).toContainText("现金不足");
});

test("advancing a day trades the shops: cash follows the net, and the report, chart and rankings fill in", async ({ page, context }) => {
  await serve(context);
  await openSample(page);
  await page.getByRole("button", { name: "开店 咖啡店" }).click();
  await expect(cash(page)).toHaveText("¥82,000");
  await page.getByRole("button", { name: "推进下一日" }).click();
  await expect(page.getByTestId("hud-day")).toContainText("第 2 / 30 天");
  const net = yenIn(await page.getByTestId("hud-profit").locator("strong").textContent());
  expect(Number.isFinite(net)).toBe(true);
  // The player's cash moves only by the net of the player's own shops.
  expect(yenIn(await cash(page).textContent())).toBe(82_000 + net);
  await page.getByRole("button", { name: "经营报表" }).click();
  const report = page.getByTestId("report");
  await expect(report.getByTestId("shop-table")).toContainText("咖啡店 Lv1");
  await report.getByRole("tab", { name: "现金流" }).click();
  await expect(report.getByTestId("breakdown")).toContainText("总部管理费");
  await expect(report).toContainText("推进两天后出现");
  await page.getByRole("button", { name: "推进下一日" }).click();
  await expect(report.getByTestId("chart-cash")).toBeVisible();
  await expect(report.getByTestId("chart-net")).toBeVisible();
  await report.getByRole("tab", { name: "排行榜" }).click();
  await expect(report.getByTestId("rank-assets").locator("tbody tr")).toHaveCount(4);
  await expect(report.getByTestId("rank-profit").locator("tbody tr")).toHaveCount(4);
  await expect(report.getByTestId("rank-assets")).toContainText("你的公司");
  await expect(report.getByTestId("rank-assets")).toContainText("陆远集团");
  await expect(report.getByTestId("log")).toContainText("第");
});

test("price tier, upgrade and closing a shop move the money by the rules", async ({ page, context }) => {
  await serve(context);
  await openSample(page);
  await page.getByRole("button", { name: "开店 咖啡店" }).click();
  await expect(cash(page)).toHaveText("¥82,000");
  const card = page.getByTestId("shop-coffee");
  await card.getByRole("button", { name: "平价", exact: true }).click();
  await expect(card.getByRole("button", { name: "平价", exact: true })).toHaveAttribute("aria-pressed", "true");
  await card.getByRole("button", { name: "精品", exact: true }).click();
  await expect(card.getByRole("button", { name: "精品", exact: true })).toHaveAttribute("aria-pressed", "true");
  await expect(card.getByRole("button", { name: "平价", exact: true })).toHaveAttribute("aria-pressed", "false");
  await card.getByRole("button", { name: "升级咖啡店" }).click();
  await expect(card).toContainText("Lv2");
  await expect(cash(page)).toHaveText("¥73,000"); // 82,000 - 50% of 18,000
  await card.getByRole("button", { name: "升级咖啡店" }).click();
  await expect(card).toContainText("Lv3");
  await expect(cash(page)).toHaveText("¥58,600"); // - 80% of 18,000
  await expect(card.getByRole("button", { name: "升级咖啡店" })).toBeDisabled();
  await expect(card.getByRole("button", { name: "升级咖啡店" })).toContainText("已满级");
  // 40% of 18,000 + 9,000 + 14,400 = 16,560 comes back.
  await card.getByRole("button", { name: "关闭咖啡店" }).click();
  await expect(page.getByTestId("shop-coffee")).toHaveCount(0);
  await expect(cash(page)).toHaveText("¥75,160");
  await expect(page.getByTestId("trade-area")).toContainText("我 0");
});

test("the end-of-challenge summary comes after day 30, and the game can go on as a sandbox or start again", async ({ page, context }) => {
  await serve(context);
  await openSample(page);
  await page.getByRole("button", { name: "开店 咖啡店" }).click();
  const next = page.getByRole("button", { name: "推进下一日" });
  for (let day = 1; day <= 30; day++) {
    await expect(page.getByTestId("hud-day")).toContainText(`第 ${day} / 30 天`);
    await next.click();
  }
  const summary = page.getByTestId("summary");
  await expect(summary).toBeVisible();
  await expect(summary).toContainText("30 天经营总结");
  await expect(summary.getByLabel(/评级 [SABCD]/)).toBeVisible();
  for (const label of ["最终资产", "累计盈亏", "资产排名", "最佳一日", "最差一日"]) await expect(summary).toContainText(label);
  await expect(summary.locator(".final-rank li")).toHaveCount(4);
  await summary.getByRole("button", { name: "继续自由沙盒" }).click();
  await expect(summary).toHaveCount(0);
  await expect(page.getByTestId("hud-day")).toContainText("沙盒 · 第 31 天");
  await page.getByRole("button", { name: "推进下一日" }).click();
  await expect(page.getByTestId("hud-day")).toContainText("第 32 天");
  // Start again.
  await page.getByRole("button", { name: "菜单" }).click();
  await page.getByRole("button", { name: "重新开局" }).click();
  await page.getByRole("alertdialog").getByRole("button", { name: "确定" }).click();
  await expect(page.getByTestId("hud-day")).toContainText("第 1 / 30 天");
  await expect(cash(page)).toHaveText("¥100,000");
});

test("restarting from the summary begins a fresh 30 days", async ({ page, context }) => {
  await serve(context);
  await page.goto("/");
  await ready(page);
  const next = page.getByRole("button", { name: "推进下一日" });
  for (let day = 1; day <= 30; day++) await next.click();
  await page.getByTestId("summary").getByRole("button", { name: "重新开局" }).click();
  await expect(page.getByTestId("summary")).toHaveCount(0);
  await expect(page.getByTestId("hud-day")).toContainText("第 1 / 30 天");
});

test("time controls: 20x runs days by itself, pause stops it, 1x and 5x are there", async ({ page, context }) => {
  await serve(context);
  await page.goto("/");
  await ready(page);
  for (const name of ["暂停", "1 倍速", "5 倍速", "20 倍速"]) await expect(page.getByRole("button", { name })).toBeVisible();
  await expect(page.getByRole("button", { name: "暂停" })).toHaveAttribute("aria-pressed", "true");
  await page.getByRole("button", { name: "20 倍速" }).click();
  await expect(page.getByTestId("hud-day")).toContainText(/第 [4-9] \/ 30 天/, { timeout: 10_000 });
  await page.getByRole("button", { name: "暂停" }).click();
  const day = await page.getByTestId("hud-day").textContent();
  await page.waitForTimeout(900);
  expect(await page.getByTestId("hud-day").textContent()).toBe(day);
  await page.getByRole("button", { name: "5 倍速" }).click();
  await expect(page.getByRole("button", { name: "5 倍速" })).toHaveAttribute("aria-pressed", "true");
  await page.getByRole("button", { name: "暂停" }).click();
});

test("running at speed stops by itself when the 30 days are over", async ({ page, context }) => {
  await serve(context);
  await page.goto("/");
  await ready(page);
  await page.getByRole("button", { name: "20 倍速" }).click();
  await expect(page.getByTestId("summary")).toBeVisible({ timeout: 30_000 });
  await expect(page.getByRole("button", { name: "暂停" })).toHaveAttribute("aria-pressed", "true");
  await expect(page.getByTestId("hud-day")).toContainText("第 31");
});

test("a city event is announced with the types and places it touches, and the weekend is marked", async ({ page, context }) => {
  await serve(context);
  await page.goto("/");
  await ready(page);
  const next = page.getByRole("button", { name: "推进下一日" });
  let seen = false;
  let weekend = false;
  for (let day = 1; day <= 12 && !(seen && weekend); day++) {
    await next.click();
    if ((await page.getByTestId("hud-event").count()) > 0) seen = true;
    if ((await page.getByTestId("hud-day").textContent())?.includes("周末")) weekend = true;
  }
  expect(weekend).toBe(true);
  expect(seen).toBe(true);
  // Advance until an event is on screen and read it.
  for (let i = 0; i < 12 && (await page.getByTestId("hud-event").count()) === 0; i++) await next.click();
  const banner = page.getByTestId("hud-event");
  await expect(banner).toBeVisible();
  await expect(banner).toContainText(/全城|外滩|陆家嘴|交通评分/);
  await expect(banner).toContainText(/咖啡店|便利店|餐厅|精品酒店/);
});

test("progress is saved in the browser, comes back after a reload, and the reset button clears it", async ({ page, context }) => {
  await serve(context);
  await openSample(page);
  await page.getByRole("button", { name: "开店 咖啡店" }).click();
  await page.getByRole("button", { name: "推进下一日" }).click();
  await expect(page.getByTestId("hud-day")).toContainText("第 2 / 30 天");
  const cashNow = await cash(page).textContent();
  await page.reload();
  await ready(page);
  await expect(page.getByTestId("hud-day")).toContainText("第 2 / 30 天");
  await expect(cash(page)).toHaveText(cashNow!);
  await page.getByRole("button", { name: "菜单" }).click();
  await page.getByRole("button", { name: "重置存档" }).click();
  await page.getByRole("alertdialog").getByRole("button", { name: "取消" }).click();
  await expect(page.getByTestId("hud-day")).toContainText("第 2 / 30 天");
  await page.getByRole("button", { name: "重置存档" }).click();
  await page.getByRole("alertdialog").getByRole("button", { name: "确定" }).click();
  await expect(page.getByTestId("hud-day")).toContainText("第 1 / 30 天");
  await expect(cash(page)).toHaveText("¥100,000");
  await expect(page.getByText("存档已重置")).toBeVisible();
  await page.reload();
  await ready(page);
  await expect(page.getByTestId("hud-day")).toContainText("第 1 / 30 天");
});

test("a broken save is said and not loaded; storage that refuses writes is said and the game goes on", async ({ page, context }) => {
  await serve(context);
  await page.addInitScript(() => localStorage.setItem("city-operator:save:v1", "{broken"));
  await page.goto("/");
  await ready(page);
  await expect(page.getByRole("alert").filter({ hasText: "本地存档无法读取" })).toBeVisible();
  await expect(cash(page)).toHaveText("¥100,000");

  const other = await context.newPage();
  await other.addInitScript(() => {
    Storage.prototype.setItem = () => {
      throw new DOMException("full", "QuotaExceededError");
    };
  });
  await other.goto("/");
  await ready(other);
  await expect(other.getByRole("alert").filter({ hasText: "本地存储已满或不可用" })).toBeVisible();
  await other.getByRole("button", { name: "推进下一日" }).click();
  await expect(other.getByTestId("hud-day")).toContainText("第 2 / 30 天");
});
