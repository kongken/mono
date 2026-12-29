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

  // With nothing typed the scrim simply closes it.
  await page.mouse.click(WIDTH / 2, 20);
  await expect(sheet).toHaveCount(0);
});

test("a tap beside the sheet never drops what was typed: it asks, and only 放弃 or 取消 lets go of it", async ({ page }) => {
  await fakeBackend(page, { entries: seed() });
  await page.goto("/");
  const sheet = page.getByRole("dialog", { name: "记一笔" });
  const title = sheet.getByLabel(/今天发生了什么/);
  const question = sheet.getByText("还没有保存，要放弃吗？");
  const open = async () => {
    await page.getByRole("button", { name: "记一笔" }).tap();
    await expect(title).toHaveValue("");
    await title.fill("写了很久的一条");
    await sheet.getByLabel(/备注/).fill("还有很多细节");
  };

  await open();
  for (const leave of [() => page.touchscreen.tap(WIDTH / 2, 20), () => page.keyboard.press("Escape"), () => sheet.getByRole("button", { name: "关闭" }).tap()]) {
    await leave();
    await expect(question).toBeInViewport();
    await sheet.getByRole("button", { name: "继续写" }).tap();
    await expect(question).toHaveCount(0);
    await expect(title).toHaveValue("写了很久的一条");
    await expect(sheet.getByLabel(/备注/)).toHaveValue("还有很多细节");
  }
  await page.touchscreen.tap(WIDTH / 2, 20);
  await sheet.getByRole("button", { name: "放弃" }).tap();
  await expect(sheet).toHaveCount(0);

  // 取消 says what it does, so it does it at once.
  await open();
  await sheet.getByRole("button", { name: "取消" }).tap();
  await expect(sheet).toHaveCount(0);
});

/** A finger moved in a straight line, as the browser sees it: it may take the gesture over to scroll the page. */
async function swipe(page: Page, from: { x: number; y: number }, by: { x: number; y: number }) {
  const cdp = await page.context().newCDPSession(page);
  await cdp.send("Input.dispatchTouchEvent", { type: "touchStart", touchPoints: [from] });
  for (let step = 1; step <= 20; step += 1) {
    await cdp.send("Input.dispatchTouchEvent", { type: "touchMove", touchPoints: [{ x: from.x + (by.x * step) / 20, y: from.y + (by.y * step) / 20 }] });
  }
  await cdp.send("Input.dispatchTouchEvent", { type: "touchEnd", touchPoints: [] });
  await cdp.detach();
}

test("dragging along the wave chooses a day; scrolling the page from it leaves the day alone", async ({ page }) => {
  await fakeBackend(page, { entries: seed() });
  await page.goto("/");
  await expect(page.locator("article")).toHaveCount(2);
  const band = page.getByRole("slider", { name: /记录节律/ });
  const box = (await band.boundingBox())!;

  await swipe(page, { x: box.x + box.width * 0.9, y: box.y + box.height / 2 }, { x: -box.width * 0.86, y: 6 });
  await expect(band).toHaveAttribute("aria-valuenow", "0");
  expect(await page.evaluate(() => window.scrollY)).toBe(0);
  await band.press("End");
  await expect(band).toHaveAttribute("aria-valuenow", "6");

  await swipe(page, { x: box.x + box.width * 0.4, y: box.y + box.height * 0.7 }, { x: 12, y: -300 });
  await expect.poll(() => page.evaluate(() => window.scrollY)).toBeGreaterThan(0);
  await expect(band).toHaveAttribute("aria-valuenow", "6");
  await expect(page.locator("article")).toHaveCount(2);
});

test("a trash that fails says so where the reader is, however far down the page", async ({ page }) => {
  const { state } = await fakeBackend(page, { entries: seed() });
  await page.goto("/");
  await expect(page.locator("article")).toHaveCount(2);
  await page.evaluate(() => window.scrollTo(0, document.body.scrollHeight));
  await expect.poll(() => page.evaluate(() => window.scrollY)).toBeGreaterThan(0);

  state.deleteFailures = 1;
  await page.getByRole("button", { name: "把「周末理发」移到回收站" }).tap();
  const alert = page.getByRole("alert");
  await expect(alert).toContainText("timeline service unavailable");
  await expect(alert).toBeInViewport({ ratio: 1 });
  await expect(page.locator("article")).toHaveCount(2);
  await alert.getByRole("button", { name: "关闭提示" }).tap();
  await expect(alert).toHaveCount(0);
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
