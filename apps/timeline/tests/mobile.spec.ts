import { expect, test, type Page } from "@playwright/test";
import { entryJson, fakeBackend, type EntryJson } from "./fake-backend.ts";

// The design is a 393 × 852 phone screen: this spec is the one that runs there (see the `mobile` project in
// playwright.config.ts: touch, a coarse pointer, a phone-sized window).

const WIDTH = 393;
const HEIGHT = 852;

const pad = (value: number) => String(value).padStart(2, "0");
const iso = (clock: Date) => `${clock.getFullYear()}-${pad(clock.getMonth() + 1)}-${pad(clock.getDate())}`;

function seed(): EntryJson[] {
  const clock = new Date();
  const today = iso(clock);
  clock.setDate(clock.getDate() - 1);
  const yesterday = iso(clock);
  return [
    entryJson({ id: "e1", title: "和朋友吃午饭", date: today, time: "12:30", category: "外出就餐", location: "巷口小馆", amountMinor: "8600", currency: "CNY", note: "聊了很久，饭后沿着街走了一段。" }),
    entryJson({ id: "e2", title: "周末理发", date: today, time: "10:00", category: "理发", location: "青木理发店", amountMinor: "6800", currency: "CNY" }),
    entryJson({ id: "e3", title: "给猫买主粮", date: yesterday, time: "19:20", category: "宠物开销", location: "宠物店", amountMinor: "23900", currency: "CNY", note: "顺便带了一包冻干。" }),
    entryJson({ id: "e4", title: "江边慢跑 5 公里", date: yesterday, time: "07:10", category: "运动", location: "滨江步道" }),
  ];
}

const tabs = (page: Page) => page.getByRole("navigation", { name: "主导航" });

/** Nothing may be wider than the window: a page that scrolls sideways on a phone is a broken page. */
async function expectNoSidewaysScroll(page: Page) {
  const { scroll, client } = await page.evaluate(() => ({ scroll: document.documentElement.scrollWidth, client: document.documentElement.clientWidth }));
  expect(client).toBe(WIDTH);
  expect(scroll).toBeLessThanOrEqual(client);
}

test("今日 fits the phone: nothing scrolls sideways, the tab bar rests on the bottom edge", async ({ page }) => {
  await fakeBackend(page, { entries: seed() });
  await page.goto("/");
  await expect(page.locator("article")).toHaveCount(2);
  await expectNoSidewaysScroll(page);

  // The breathing orb is the first thing on the screen, with room around it.
  const orb = await page.locator(".orb").boundingBox();
  expect(orb).not.toBeNull();
  expect(orb!.width).toBe(112);
  expect(orb!.y + orb!.height).toBeLessThan(HEIGHT);

  // The wave takes the card's width, whatever the window.
  const wave = await page.getByRole("slider", { name: /记录节律/ }).boundingBox();
  expect(wave).not.toBeNull();
  expect(wave!.x).toBeGreaterThanOrEqual(20);
  expect(wave!.x + wave!.width).toBeLessThanOrEqual(WIDTH - 20 + 1);

  // The tab bar sticks to the bottom of the window with the safe margin under it, and every target is finger-sized.
  const bar = await tabs(page).boundingBox();
  expect(bar).not.toBeNull();
  expect(bar!.y + bar!.height).toBeLessThanOrEqual(HEIGHT);
  expect(bar!.y + bar!.height).toBeGreaterThan(HEIGHT - 30);
  for (const name of ["今日", "时间线", "我的"]) {
    const tab = await tabs(page).getByRole("button", { name }).boundingBox();
    expect(tab!.height).toBeGreaterThanOrEqual(44);
    expect(tab!.width).toBeGreaterThanOrEqual(44);
  }
  const write = await page.getByRole("button", { name: "记一笔" }).boundingBox();
  expect(write!.height).toBeGreaterThanOrEqual(44);
  expect(write!.y + write!.height).toBeLessThanOrEqual(bar!.y);

  await page.screenshot({ path: test.info().outputPath("today-393x852.png"), animations: "disabled" });

  // It stays at the bottom while the page scrolls, and the records of the day are what the window then shows.
  await page.evaluate(() => window.scrollTo(0, document.body.scrollHeight));
  await expect.poll(() => page.evaluate(() => window.scrollY)).toBeGreaterThan(0);
  const scrolled = await tabs(page).boundingBox();
  expect(scrolled!.y + scrolled!.height).toBeCloseTo(bar!.y + bar!.height, 0);
  await expect(page.locator("article").first()).toBeInViewport();
  await page.screenshot({ path: test.info().outputPath("today-records-393x852.png"), animations: "disabled" });
});

test("the other pages fit the phone too", async ({ page }) => {
  await fakeBackend(page, { entries: seed() });
  await page.goto("/");
  await expect(page.locator("article")).toHaveCount(2);

  await tabs(page).getByRole("button", { name: "时间线" }).click();
  await expect(page.getByRole("heading", { level: 1 })).toHaveText("时间线");
  await expect(page.locator("article")).toHaveCount(4);
  await expectNoSidewaysScroll(page);
  await page.screenshot({ path: test.info().outputPath("timeline-393x852.png"), animations: "disabled" });

  // The date panel opens inside the window, not past its edge.
  await page.getByRole("button", { name: "日期范围" }).click();
  const panel = await page.getByLabel("日期范围开始").boundingBox();
  expect(panel!.x).toBeGreaterThanOrEqual(0);
  expect(panel!.x + panel!.width).toBeLessThanOrEqual(WIDTH);
  await expectNoSidewaysScroll(page);
  await page.keyboard.press("Escape");

  await tabs(page).getByRole("button", { name: "我的" }).click();
  await expect(page.getByRole("heading", { level: 1 })).toHaveText("我的");
  await expectNoSidewaysScroll(page);
  await page.screenshot({ path: test.info().outputPath("me-393x852.png"), animations: "disabled" });

  await page.getByRole("button", { name: /^设置与 MCP/ }).click();
  await expect(page.getByRole("heading", { level: 1 })).toHaveText("设置与 MCP");
  await expectNoSidewaysScroll(page);
  await page.getByRole("button", { name: "返回「我的」" }).click();
  await page.getByRole("button", { name: /^分类管理/ }).click();
  await expect(page.getByRole("heading", { level: 1 })).toHaveText("分类管理");
  await expectNoSidewaysScroll(page);
});

test("记一笔 comes up as a bottom sheet over the page", async ({ page }) => {
  await fakeBackend(page, { entries: seed() });
  await page.goto("/");
  await expect(page.locator("article")).toHaveCount(2);

  await page.getByRole("button", { name: "记一笔" }).tap();
  const sheet = page.getByRole("dialog", { name: "记一笔" });
  await expect(sheet).toBeVisible();
  const box = await sheet.boundingBox();
  expect(box).not.toBeNull();
  expect(box!.x).toBe(0);
  expect(box!.width).toBe(WIDTH);
  expect(Math.round(box!.y + box!.height)).toBe(HEIGHT);
  expect(box!.y).toBeGreaterThan(HEIGHT * 0.05);
  await expectNoSidewaysScroll(page);
  await page.screenshot({ path: test.info().outputPath("composer-sheet-393x852.png"), animations: "disabled" });

  // The scrim closes it.
  await page.mouse.click(WIDTH / 2, 20);
  await expect(sheet).toHaveCount(0);
});

test("a finger has no hover: the edit and trash buttons are always there, and a tap on the wave moves the marker", async ({ page }) => {
  await fakeBackend(page, { entries: seed() });
  await page.goto("/");
  await expect(page.locator("article")).toHaveCount(2);

  expect(await page.evaluate(() => matchMedia("(pointer: coarse)").matches)).toBe(true);
  const trash = page.getByRole("button", { name: "把「周末理发」移到回收站" });
  expect(await trash.evaluate((element) => getComputedStyle(element).opacity)).toBe("1");

  const band = page.getByRole("slider", { name: /记录节律/ });
  const box = await band.boundingBox();
  await page.touchscreen.tap(box!.x + box!.width * ((12 + (320 - 24) * (5 / 6)) / 320), box!.y + box!.height / 2);
  await expect(band).toHaveAttribute("aria-valuenow", "5");
  await expect(page.locator("article", { hasText: "给猫买主粮" })).toBeVisible();
});
