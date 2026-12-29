import { expect, test, type Locator, type Page } from "@playwright/test";
import { dayLabel, monthLabel, weekdayLabel } from "../src/lib/entries.ts";
import { shiftDate } from "../src/lib/rhythm.ts";
import { entryJson, fakeBackend, type EntryJson } from "./fake-backend.ts";

const pad = (value: number) => String(value).padStart(2, "0");
const iso = (clock: Date) => `${clock.getFullYear()}-${pad(clock.getMonth() + 1)}-${pad(clock.getDate())}`;

/** Today and yesterday in the page's own calendar, so the 今天 badge is what the design says it is. */
function seed(): { today: string; yesterday: string; entries: EntryJson[] } {
  const clock = new Date();
  const today = iso(clock);
  const back = new Date(clock);
  back.setDate(back.getDate() - 1);
  const yesterday = iso(back);
  return {
    today,
    yesterday,
    entries: [
      entryJson({ id: "e1", title: "和朋友吃午饭", date: today, time: "12:30", category: "外出就餐", location: "巷口小馆", amountMinor: "8600", currency: "CNY", note: "聊了很久，饭后沿着街走了一段。" }),
      entryJson({ id: "e2", title: "周末理发", date: today, time: "10:00", category: "理发", location: "青木理发店", amountMinor: "6800", currency: "CNY" }),
      entryJson({ id: "e3", title: "给猫买主粮", date: yesterday, time: "19:20", category: "宠物开销", location: "宠物店", amountMinor: "23900", currency: "CNY", note: "顺便带了一包冻干。" }),
      entryJson({ id: "e4", title: "江边慢跑 5 公里", date: yesterday, time: "07:10", category: "运动", location: "滨江步道" }),
    ],
  };
}

const tabs = (page: Page) => page.getByRole("navigation", { name: "主导航" });
const openTab = (page: Page, name: "今日" | "时间线" | "我的") => tabs(page).getByRole("button", { name }).click();
const style = (target: Locator, property: string) => target.evaluate((element, name) => getComputedStyle(element).getPropertyValue(name), property);
const waveOf = (page: Page) => page.getByRole("slider", { name: /记录节律/ });

test("今日 greets, counts today in the orb, draws the wave and lists today's records", async ({ page }) => {
  const { today, entries } = seed();
  await fakeBackend(page, { entries });
  await page.goto("/");

  await expect(tabs(page).getByRole("button", { name: "今日" })).toHaveAttribute("aria-current", "page");
  await expect(tabs(page).getByRole("button", { name: "时间线" })).toBeVisible();
  await expect(tabs(page).getByRole("button", { name: "我的" })).toBeVisible();

  await expect(page.getByRole("heading", { level: 1 })).toHaveText(/^(早上好|中午好|下午好|晚上好|夜深了)$/);
  await expect(page.getByRole("img", { name: "今天已记录 2 条" })).toBeVisible();
  await expect(page.getByRole("heading", { level: 2, name: "今天记下了 2 件事" })).toBeVisible();
  await expect(page.getByRole("heading", { level: 2, name: "记录节律" })).toBeVisible();

  // The marker starts on today, the last of the seven days.
  const wave = waveOf(page);
  await expect(wave).toHaveAttribute("aria-valuemax", "6");
  await expect(wave).toHaveAttribute("aria-valuenow", "6");
  await expect(wave).toHaveAttribute("aria-valuetext", `${dayLabel(today)} ${weekdayLabel(today)}，2 条记录`);

  // The list under the wave is the marker's day: today's two records, with what the design shows on a card.
  await expect(page.locator("article")).toHaveCount(2);
  const lunch = page.locator("article", { hasText: "和朋友吃午饭" });
  await expect(lunch).toContainText("外出就餐");
  await expect(lunch).toContainText("巷口小馆");
  await expect(lunch).toContainText("12:30");
  await expect(lunch).toContainText("86.00");
  await expect(lunch).toContainText("聊了很久");
  await expect(page.locator("article", { hasText: "周末理发" })).toContainText("68.00");

  // What the window shows, not a stitched-together page: the tab bar is stuck to the bottom of the window.
  await page.screenshot({ path: test.info().outputPath("today.png"), animations: "disabled" });
  await page.evaluate(() => window.scrollTo(0, document.body.scrollHeight));
  await page.screenshot({ path: test.info().outputPath("today-records.png"), animations: "disabled" });
});

test("the wave's marker moves with the keys, and the day's records follow it", async ({ page }) => {
  const { today, yesterday, entries } = seed();
  await fakeBackend(page, { entries });
  await page.goto("/");
  await expect(page.locator("article")).toHaveCount(2);

  const wave = waveOf(page);
  await wave.focus();
  await wave.press("ArrowLeft");
  await expect(wave).toHaveAttribute("aria-valuenow", "5");
  await expect(wave).toHaveAttribute("aria-valuetext", `${dayLabel(yesterday)} ${weekdayLabel(yesterday)}，2 条记录`);
  await expect(page.getByRole("region", { name: "当天的记录" }).getByRole("heading", { level: 2 })).toHaveText(`${dayLabel(yesterday)} ${weekdayLabel(yesterday)}`);
  await expect(page.locator("article")).toHaveCount(2);
  await expect(page.locator("article", { hasText: "给猫买主粮" })).toContainText("239.00");
  await expect(page.locator("article", { hasText: "江边慢跑 5 公里" })).toContainText("滨江步道");

  // A day with nothing on it is said plainly, without a call to do anything.
  await wave.press("ArrowLeft");
  await expect(wave).toHaveAttribute("aria-valuetext", /，没有记录$/);
  await expect(page.getByText("这一天没有记录。")).toBeVisible();
  await expect(page.locator("article")).toHaveCount(0);

  await wave.press("End");
  await expect(wave).toHaveAttribute("aria-valuenow", "6");
  await expect(wave).toHaveAttribute("aria-valuetext", `${dayLabel(today)} ${weekdayLabel(today)}，2 条记录`);
  await expect(page.locator("article")).toHaveCount(2);
  await wave.press("Home");
  await expect(wave).toHaveAttribute("aria-valuenow", "0");
});

test("pressing the wave puts the marker on that day", async ({ page }) => {
  const { entries } = seed();
  await fakeBackend(page, { entries });
  await page.goto("/");
  await expect(page.locator("article")).toHaveCount(2);

  const band = waveOf(page);
  const box = await band.boundingBox();
  expect(box).not.toBeNull();
  // Seven days spread over the band between its 12-unit margins (of 320): the day before today sits at 5/6 of that span.
  const x = box!.x + box!.width * ((12 + (320 - 24) * (5 / 6)) / 320);
  await page.mouse.click(x, box!.y + box!.height / 2);
  await expect(band).toHaveAttribute("aria-valuenow", "5");
  await expect(page.locator("article", { hasText: "给猫买主粮" })).toBeVisible();
});

test("the pill chooses how many days the wave shows from the one read, and nothing else", async ({ page }) => {
  const { today, entries } = seed();
  const older = shiftDate(today, -10);
  const fake = await fakeBackend(page, { entries: [...entries, entryJson({ id: "e5", title: "春季体检", date: older, time: "09:00", category: "体检" })] });
  await page.goto("/");
  await expect(page.locator("article")).toHaveCount(2);

  const pill = page.getByRole("radiogroup", { name: "节律范围" });
  await expect(pill.getByRole("radio")).toHaveText(["7 天", "14 天", "30 天"]);
  await expect(pill.getByRole("radio", { name: "7 天" })).toHaveAttribute("aria-checked", "true");
  const wave = waveOf(page);
  const total = page.getByRole("region", { name: "记录节律" }).locator("dd").first();
  await expect(wave).toHaveAttribute("aria-valuemax", "6");
  await expect(page.getByText("近 7 天，每天记下的条数")).toBeVisible();
  await expect(total).toHaveText("4条");

  // Ten days back is outside seven days and inside fourteen: the choice changes the count and the span, nothing more.
  await pill.getByRole("radio", { name: "14 天" }).click();
  await expect(pill.getByRole("radio", { name: "14 天" })).toHaveAttribute("aria-checked", "true");
  await expect(pill.getByRole("radio", { name: "7 天" })).toHaveAttribute("aria-checked", "false");
  await expect(wave).toHaveAttribute("aria-valuemax", "13");
  await expect(page.getByText("近 14 天，每天记下的条数")).toBeVisible();
  await expect(total).toHaveText("5条");
  await expect(page.locator("article")).toHaveCount(2);

  // The group is one Tab stop and the arrow keys move the choice, as a radio group does.
  await pill.getByRole("radio", { name: "14 天" }).press("ArrowRight");
  await expect(pill.getByRole("radio", { name: "30 天" })).toHaveAttribute("aria-checked", "true");
  await expect(pill.getByRole("radio", { name: "30 天" })).toBeFocused();
  await expect(wave).toHaveAttribute("aria-valuemax", "29");

  // One read of the last 30 days feeds all three ranges: the pill never goes back to the server.
  const reads = fake.state.lists;
  expect(reads).toHaveLength(1);
  expect(reads[0]).toMatchObject({ fromDate: shiftDate(today, -29), toDate: today, pageSize: 100 });
});

test("an empty day is a calm page: a pale orb, an invitation, and no nagging", async ({ page }) => {
  await fakeBackend(page, { entries: [] });
  await page.goto("/");

  await expect(page.getByRole("img", { name: "今天已记录 0 条" })).toHaveAttribute("data-tone", "rest");
  await expect(page.getByRole("heading", { level: 2, name: "今天还没有记录" })).toBeVisible();
  await expect(page.getByText("想记的时候再来，不着急。")).toBeVisible();
  await expect(page.getByText("今天还没有记录。想记的时候点「记一笔」就好。")).toBeVisible();
  await expect(page.getByRole("region", { name: "记录节律" })).toContainText("这段时间还没有记录");
  await expect(page.locator("body")).not.toContainText(/打卡|连续|别忘|提醒|漏记/);
  await expect(page.locator("article")).toHaveCount(0);
});

test("the page is drawn the way the design says: colours, radius, type, the orb's breath and the wave", async ({ page }) => {
  const { entries } = seed();
  await fakeBackend(page, { entries });
  await page.goto("/");
  await expect(page.locator("article")).toHaveCount(2);

  // Warm paper white page, 14px body at 1.5.
  expect(await style(page.locator("body"), "background-color")).toBe("rgb(251, 249, 245)");
  expect(await style(page.locator("body"), "font-size")).toBe("14px");
  expect(await style(page.locator("body"), "line-height")).toBe("21px");

  // 30px / 700 page title.
  const title = page.getByRole("heading", { level: 1 });
  expect(await style(title, "font-size")).toBe("30px");
  expect(await style(title, "font-weight")).toBe("700");

  // White cards: 26px radius, a 1px #E5E0D6 border and the long, low shadow.
  const card = page.getByRole("region", { name: "记录节律" });
  expect(await style(card, "background-color")).toBe("rgb(255, 255, 255)");
  expect(await style(card, "border-top-left-radius")).toBe("26px");
  expect(await style(card, "border-top-width")).toBe("1px");
  expect(await style(card, "border-top-color")).toBe("rgb(229, 224, 214)");
  expect(await style(card, "box-shadow")).toContain("0px 14px 28px -18px");

  // The orb breathes: 3.6s, ease-in-out, back and forth for ever.
  const orb = page.locator(".orb-body");
  expect(await style(orb, "animation-name")).toBe("orb-breathe");
  expect(await style(orb, "animation-duration")).toBe("3.6s");
  expect(await style(orb, "animation-timing-function")).toBe("ease-in-out");
  expect(await style(orb, "animation-iteration-count")).toBe("infinite");
  expect(await style(orb, "animation-direction")).toBe("alternate");
  expect(await style(page.getByRole("img", { name: "今天已记录 2 条" }).locator(".tabular"), "font-variant-numeric")).toContain("tabular-nums");

  // The wave: two translucent green layers (12% and 25%), a 1.5px line, and an orange marker that is the only orange.
  const wave = waveOf(page);
  await expect(wave.locator('path[fill="#0e6b4e"][fill-opacity="0.12"]')).toHaveCount(1);
  await expect(wave.locator('path[fill="#0e6b4e"][fill-opacity="0.25"]')).toHaveCount(1);
  await expect(wave.locator('path[stroke="#0e6b4e"][stroke-width="1.5"]')).toHaveCount(1);
  await expect(wave.locator('circle[fill="#f97316"]')).toHaveCount(2);

  // The three-state pill: a 999px container, the chosen segment solid forest green with white text, the others bare.
  const pill = page.getByRole("radiogroup", { name: "节律范围" });
  expect(Number.parseFloat(await style(pill, "border-top-left-radius"))).toBeGreaterThan(100);
  const chosen = pill.getByRole("radio", { name: "7 天" });
  expect(await style(chosen, "background-color")).toBe("rgb(14, 107, 78)");
  expect(await style(chosen, "color")).toBe("rgb(255, 255, 255)");
  const other = pill.getByRole("radio", { name: "14 天" });
  expect(await style(other, "background-color")).toBe("rgba(0, 0, 0, 0)");
  expect(await style(other, "color")).toBe("rgb(85, 92, 88)");

  // The tab bar: three line icons at 1.5px, no emoji.
  const icons = tabs(page).locator("svg");
  await expect(icons).toHaveCount(3);
  for (const icon of await icons.all()) await expect(icon).toHaveAttribute("stroke-width", "1.5");
  await expect(tabs(page)).toHaveText("今日时间线我的");
});

test("whoever asks for less motion gets a still orb", async ({ page }) => {
  await page.emulateMedia({ reducedMotion: "reduce" });
  await fakeBackend(page, { entries: [] });
  await page.goto("/");
  await expect(page.getByRole("img", { name: "今天已记录 0 条" })).toBeVisible();
  expect(await style(page.locator(".orb-body"), "animation-name")).toBe("none");
});

test("on a mouse the edit and trash buttons wait for the pointer; the card shows them when it is hovered", async ({ page }) => {
  const { entries } = seed();
  await fakeBackend(page, { entries });
  await page.goto("/");

  const card = page.locator("article", { hasText: "周末理发" });
  const trash = card.getByRole("button", { name: "把「周末理发」移到回收站" });
  const pointerIsFine = await page.evaluate(() => matchMedia("(pointer: fine)").matches);
  test.skip(!pointerIsFine, "this run has no fine pointer");
  expect(await style(trash, "opacity")).toBe("0");
  await card.hover();
  await expect.poll(() => style(trash, "opacity")).toBe("1");
  await trash.focus();
  expect(await style(trash, "opacity")).toBe("1");
});

test("时间线 is the whole stream: month and day rules, records with what they cost", async ({ page }) => {
  const { today, yesterday, entries } = seed();
  await fakeBackend(page, { entries });
  await page.goto("/");
  await openTab(page, "时间线");

  await expect(tabs(page).getByRole("button", { name: "时间线" })).toHaveAttribute("aria-current", "page");
  await expect(tabs(page).getByRole("button", { name: "今日" })).not.toHaveAttribute("aria-current", "page");
  await expect(page.getByRole("heading", { level: 1 })).toHaveText("时间线");
  const months = [...new Set([today, yesterday].map((date) => monthLabel(date.slice(0, 7))))];
  await expect(page.getByRole("heading", { level: 2 })).toHaveText(months);
  const todayHeading = page.getByRole("heading", { level: 3, name: dayLabel(today) });
  await expect(todayHeading).toBeVisible();
  await expect(page.locator("section", { has: todayHeading }).getByText("今天", { exact: true })).toBeVisible();
  await expect(page.getByRole("heading", { level: 3, name: dayLabel(yesterday) })).toBeVisible();

  const lunch = page.locator("article", { hasText: "和朋友吃午饭" });
  await expect(lunch).toContainText("外出就餐");
  await expect(lunch).toContainText("巷口小馆");
  await expect(lunch).toContainText("12:30");
  await expect(lunch).toContainText("86.00");
  await expect(page.locator("article", { hasText: "给猫买主粮" })).toContainText("239.00");
  await expect(page.locator("article")).toHaveCount(4);
  // Records with a clock time sit on a hollow node; the design's 未指定 column is for the ones without.
  await expect(page.getByText("12:30").first()).toBeVisible();

  await page.screenshot({ path: test.info().outputPath("timeline.png"), animations: "disabled" });
});

test("搜索 narrows the list, the chip says what is in effect, 清除筛选 brings everything back", async ({ page }) => {
  const { entries } = seed();
  const fake = await fakeBackend(page, { entries });
  await page.goto("/");
  await openTab(page, "时间线");
  await expect(page.locator("article")).toHaveCount(4);

  await page.getByRole("searchbox", { name: "检索手账" }).fill("午饭");
  await expect(page.locator("article")).toHaveCount(1);
  await expect(page.locator("article")).toContainText("和朋友吃午饭");
  await expect(page.getByText("搜索：午饭")).toBeVisible();
  // The search word reaches the server, it is not filtered in the page.
  expect(fake.state.lists.some((request) => request.query === "午饭")).toBe(true);

  await page.getByRole("button", { name: "清除筛选" }).click();
  await expect(page.getByRole("searchbox", { name: "检索手账" })).toHaveValue("");
  await expect(page.locator("article")).toHaveCount(4);

  // The categories the filter offers are the ones the loaded records use: the server has no catalogue yet.
  await page.getByLabel("分类筛选").selectOption("理发");
  await expect(page.locator("article")).toHaveCount(1);
  await expect(page.locator("article")).toContainText("周末理发");
  await expect(page.getByText("分类：理发")).toBeVisible();

  await page.getByRole("searchbox", { name: "检索手账" }).fill("主粮");
  await expect(page.locator("article")).toHaveCount(0);
  await expect(page.getByText("时间线还是空的")).toBeVisible();
  await expect(page.getByText("分类：理发")).toBeVisible();

  await page.getByRole("button", { name: "清除筛选" }).click();
  await expect(page.getByLabel("分类筛选")).toHaveValue("");
  await expect(page.locator("article")).toHaveCount(4);
});

test("日期范围 opens a small panel and narrows the stream to those days", async ({ page }) => {
  const { today, entries } = seed();
  await fakeBackend(page, { entries });
  await page.goto("/");
  await openTab(page, "时间线");
  await expect(page.locator("article")).toHaveCount(4);

  await page.getByRole("button", { name: "日期范围" }).click();
  await page.getByLabel("日期范围开始").fill(today);
  await expect(page.getByText(`日期：${today} 起`)).toBeVisible();
  await expect(page.locator("article")).toHaveCount(2);
  await expect(page.locator("article", { hasText: "给猫买主粮" })).toHaveCount(0);

  await page.keyboard.press("Escape");
  await expect(page.getByLabel("日期范围开始")).toHaveCount(0);
});

test("记一笔 refuses an empty title, then saves the design's fields in one write", async ({ page }) => {
  const { today } = seed();
  const fake = await fakeBackend(page, { entries: [] });
  await page.goto("/");
  await expect(page.getByText("今天还没有记录。想记的时候点「记一笔」就好。")).toBeVisible();

  await page.getByRole("button", { name: "记一笔" }).click();
  const drawer = page.getByRole("dialog", { name: "记一笔" });
  await expect(drawer).toBeVisible();
  await expect(drawer.getByText("点击或拖拽文件添加附件")).toBeVisible();
  // The floating button gives way to the sheet.
  await expect(page.getByRole("button", { name: "记一笔" })).toHaveCount(0);

  await drawer.getByRole("button", { name: "保存记录" }).click();
  await expect(drawer.getByLabel(/今天发生了什么/)).toHaveAttribute("aria-invalid", "true");
  expect(fake.state.writes).toEqual([]);

  await drawer.getByLabel(/今天发生了什么/).fill("和朋友吃午饭");
  await drawer.getByLabel("日期").fill(today);
  await drawer.getByLabel("时间（可留空）").fill("12:30");
  await drawer.getByLabel(/分类/).fill("外出就餐");
  await drawer.getByLabel(/地点/).fill("巷口小馆");
  await drawer.getByLabel(/金额/).fill("86");
  await drawer.getByLabel(/备注/).fill("聊了很久。");
  await page.screenshot({ path: test.info().outputPath("composer.png"), animations: "disabled" });
  await drawer.getByRole("button", { name: "保存记录" }).click();

  await expect(drawer).not.toBeVisible();
  expect(fake.state.writes).toHaveLength(1);
  const [write] = fake.state.writes;
  expect(write?.csrf).toMatch(/^csrf-/);
  expect(write?.body.entry).toMatchObject({ title: "和朋友吃午饭", date: today, time: "12:30", category: "外出就餐", location: "巷口小馆", amountMinor: "8600", currency: "CNY", note: "聊了很久。" });
  expect(write?.body.mutationId).toBeTruthy();

  // The page reads again after the write: the orb counts the new record and the day lists it.
  await expect(page.locator("article", { hasText: "和朋友吃午饭" })).toContainText("86.00");
  await expect(page.locator("article")).toHaveCount(1);
  await expect(page.getByRole("img", { name: "今天已记录 1 条" })).toHaveAttribute("data-tone", "calm");
  await expect(page.getByRole("heading", { level: 2, name: "今天记下了 1 件事" })).toBeVisible();
  await expect(page.getByRole("button", { name: "记一笔" })).toBeVisible();
});

test("记一笔 is a panel beside the page on a wide window, and a slide-over with a scrim on a narrower one", async ({ page }) => {
  await fakeBackend(page, { entries: [] });
  await page.goto("/");
  await page.getByRole("button", { name: "记一笔" }).click();
  const drawer = page.getByRole("dialog", { name: "记一笔" });
  const scrim = page.locator("div.fixed.inset-0[aria-hidden='true']");

  // 1440 wide: 420px beside the page column, which keeps working, and nothing dims it.
  const wide = await drawer.boundingBox();
  const column = await page.getByRole("heading", { level: 1 }).boundingBox();
  expect(wide!.width).toBe(420);
  expect(column!.x + column!.width).toBeLessThanOrEqual(wide!.x);
  await expect(scrim).toBeHidden();

  // 900 wide: it slides in over the right edge, full height, with a scrim over the page.
  await page.setViewportSize({ width: 900, height: 900 });
  const slide = await drawer.boundingBox();
  expect(slide).toMatchObject({ x: 480, y: 0, width: 420, height: 900 });
  await expect(scrim).toBeVisible();
  await page.mouse.click(100, 450);
  await expect(drawer).toHaveCount(0);
});

test("a record moved to 回收站 can be restored from there, and 我的 is the way in and back", async ({ page }) => {
  const { today } = seed();
  const fake = await fakeBackend(page, { entries: [entryJson({ id: "e1", title: "和朋友吃午饭", date: today, category: "外出就餐" })] });
  await page.goto("/");

  await page.getByRole("button", { name: "把「和朋友吃午饭」移到回收站" }).click();
  await expect(page.locator("article")).toHaveCount(0);
  await expect(page.getByRole("img", { name: "今天已记录 0 条" })).toBeVisible();
  expect(fake.state.entries[0]?.deletedAt).toBeDefined();

  await openTab(page, "我的");
  await expect(page.getByRole("heading", { level: 1 })).toHaveText("我的");
  await page.getByRole("button", { name: /^回收站/ }).click();
  await expect(page.getByRole("heading", { level: 1 })).toHaveText("回收站");
  // The tab bar keeps 我的 lit while one of its pages is open; there is no 记一笔 in the trash.
  await expect(tabs(page).getByRole("button", { name: "我的" })).toHaveAttribute("aria-current", "page");
  await expect(page.getByRole("button", { name: "记一笔" })).toHaveCount(0);
  await expect(page.locator("article", { hasText: "和朋友吃午饭" })).toBeVisible();
  await page.getByRole("button", { name: "恢复", exact: true }).click();
  await expect(page.locator("article")).toHaveCount(0);
  expect(fake.state.entries[0]?.deletedAt).toBeUndefined();

  await page.getByRole("button", { name: "返回「我的」" }).click();
  await expect(page.getByRole("heading", { level: 1 })).toHaveText("我的");
  await openTab(page, "今日");
  await expect(page.locator("article", { hasText: "和朋友吃午饭" })).toBeVisible();
  await expect(page.getByRole("img", { name: "今天已记录 1 条" })).toBeVisible();
});

test("我的 holds the account, 分类管理, 回收站 and 设置与 MCP", async ({ page }) => {
  const { entries } = seed();
  await fakeBackend(page, { entries });
  await page.goto("/");
  await openTab(page, "我的");

  await expect(page.getByRole("heading", { level: 1 })).toHaveText("我的");
  const account = page.getByRole("region", { name: "账号" });
  await expect(account).toContainText("茶隐居士");
  await expect(account).toContainText("已同步");
  await expect(account.getByRole("button", { name: "退出登录" })).toBeVisible();
  await expect(page.getByRole("button", { name: /^分类管理/ })).toBeVisible();
  await expect(page.getByRole("button", { name: /^回收站/ })).toBeVisible();
  await expect(page.getByRole("button", { name: /^设置与 MCP/ })).toBeVisible();
  await expect(page.getByRole("button", { name: "记一笔" })).toHaveCount(0);
  await page.screenshot({ path: test.info().outputPath("me.png"), animations: "disabled" });

  await page.getByRole("button", { name: /^分类管理/ }).click();
  await expect(page.getByRole("heading", { level: 1 })).toHaveText("分类管理");
  await expect(page.getByRole("region", { name: "分类管理" })).toBeVisible();
  await page.getByRole("button", { name: "返回「我的」" }).click();

  await page.getByRole("button", { name: /^设置与 MCP/ }).click();
  await expect(page.getByRole("heading", { level: 1 })).toHaveText("设置与 MCP");
  await expect(page.getByRole("heading", { level: 2, name: "Timeline PAT" })).toBeVisible();
  await page.getByRole("button", { name: "返回「我的」" }).click();
  await expect(page.getByRole("heading", { level: 1 })).toHaveText("我的");
});

test("signed out, the page is one card with the way to OzID, and no tab bar", async ({ page }) => {
  await fakeBackend(page, { signedIn: false });
  await page.goto("/");

  await expect(page.getByRole("heading", { level: 1 })).toHaveText("请先登录");
  await expect(page.getByRole("link", { name: "去 OzID 登录" })).toHaveAttribute("href", /^https:\/\/id\.example\.com\//);
  await expect(tabs(page)).toHaveCount(0);
  await expect(page.getByRole("button", { name: "记一笔" })).toHaveCount(0);
});

test("a failed read is an error with a retry, never an empty day", async ({ page }) => {
  const { entries } = seed();
  const fake = await fakeBackend(page, { entries });
  fake.state.listFailures = 1;
  await page.goto("/");

  await expect(page.getByRole("alert")).toContainText("timeline service unavailable");
  // Nothing was read, so nothing is claimed: no zero on the orb and no "no records" card.
  await expect(page.getByRole("img", { name: /今天已记录/ })).toHaveCount(0);
  await expect(page.getByText("今天还没有记录")).toHaveCount(0);
  await page.getByRole("button", { name: "重试" }).click();
  await expect(page.locator("article")).toHaveCount(2);
  await expect(page.getByRole("alert")).toHaveCount(0);
});

test("a failed read on 时间线 is an error with a retry, never an empty timeline", async ({ page }) => {
  const { entries } = seed();
  const fake = await fakeBackend(page, { entries });
  await page.goto("/");
  await expect(page.locator("article")).toHaveCount(2);

  fake.state.listFailures = 1;
  await openTab(page, "时间线");
  await expect(page.getByRole("alert")).toContainText("timeline service unavailable");
  await expect(page.getByText("时间线还是空的")).toHaveCount(0);
  await page.getByRole("button", { name: "重试" }).click();
  await expect(page.locator("article")).toHaveCount(4);
});

const PNG = { name: "小票.png", mimeType: "image/png", buffer: Buffer.from("89504e470d0a1a0a", "hex") };

/** Lets a test keep uploads on their way for as long as it needs to act in the meantime. */
async function uploadGate(page: Page) {
  let open = () => {};
  let gate = Promise.resolve();
  await page.route("**/upload/**", async (route) => {
    await gate;
    await route.fallback();
  });
  return {
    hold: () => {
      gate = new Promise<void>((resolve) => {
        open = resolve;
      });
    },
    release: () => open(),
  };
}

async function writeWithFile(page: Page, title: string) {
  await page.getByRole("button", { name: "记一笔" }).click();
  const drawer = page.getByRole("dialog", { name: "记一笔" });
  await drawer.getByLabel(/今天发生了什么/).fill(title);
  await drawer.locator('input[type="file"]').setInputFiles(PNG);
  await drawer.getByRole("button", { name: "保存记录" }).click();
}

test("a record that is saved but cannot be read back is not counted as an empty day", async ({ page }) => {
  const { state } = await fakeBackend(page, { entries: [] });
  await page.goto("/");
  await expect(page.getByRole("heading", { level: 2, name: "今天还没有记录" })).toBeVisible();

  await page.getByRole("button", { name: "记一笔" }).click();
  const drawer = page.getByRole("dialog", { name: "记一笔" });
  await drawer.getByLabel(/今天发生了什么/).fill("和朋友吃午饭");
  state.listFailures = 2;
  await drawer.getByRole("button", { name: "保存记录" }).click();
  await expect(drawer).toHaveCount(0);
  await expect(page.getByRole("alert")).toContainText("已经保存的内容不受影响");
  await expect(page.getByRole("img", { name: /今天已记录/ })).toHaveCount(0);
  await expect(page.getByText("今天还没有记录")).toHaveCount(0);

  // Nor when the retry fails too.
  await page.getByRole("button", { name: "重试" }).click();
  await expect.poll(() => state.listFailures).toBe(0);
  await expect(page.getByRole("alert")).toContainText("已经保存的内容不受影响");
  await expect(page.getByText("今天还没有记录")).toHaveCount(0);
  await page.getByRole("button", { name: "重试" }).click();
  await expect(page.locator("article", { hasText: "和朋友吃午饭" })).toBeVisible();
  await expect(page.getByRole("img", { name: "今天已记录 1 条" })).toBeVisible();
});

test("a record whose attachment failed is on the page even if the panel is closed without a retry", async ({ page }) => {
  const { state } = await fakeBackend(page, { entries: [] });
  state.uploadFailures = 1;
  await page.goto("/");
  await writeWithFile(page, "带小票的午饭");
  const drawer = page.getByRole("dialog", { name: "记一笔" });
  await expect(drawer.getByRole("alert")).toContainText("记录已经保存");
  // The record is saved, so closing has nothing to ask about.
  await drawer.getByRole("button", { name: "关闭" }).click();
  await expect(drawer).toHaveCount(0);
  await expect(page.locator("article", { hasText: "带小票的午饭" })).toBeVisible();
  await expect(page.getByRole("img", { name: "今天已记录 1 条" })).toBeVisible();
});

test("a save that ends on another page refreshes that page: 今日 to 时间线, and 时间线 to 回收站", async ({ page }) => {
  const { today } = seed();
  const { state } = await fakeBackend(page, { entries: [entryJson({ id: "gone", title: "已经删掉的", date: today, deletedAt: "2026-11-08T02:00:00Z" })] });
  const uploads = await uploadGate(page);
  await page.goto("/");

  uploads.hold();
  await writeWithFile(page, "带小票的午饭");
  await expect.poll(() => state.entries.length).toBe(2);
  await openTab(page, "时间线");
  const lunch = page.locator("article", { hasText: "带小票的午饭" });
  await expect(lunch).toBeVisible();
  await expect(lunch).not.toContainText("小票.png");
  uploads.release();
  await expect(lunch).toContainText("小票.png");

  uploads.hold();
  await writeWithFile(page, "第二条");
  await expect.poll(() => state.entries.length).toBe(3);
  await openTab(page, "我的");
  await page.getByRole("button", { name: /^回收站/ }).click();
  const gone = page.locator("article", { hasText: "已经删掉的" });
  await expect(gone).toBeVisible();
  const reads = state.lists.length;
  uploads.release();
  await expect.poll(() => state.lists.length).toBeGreaterThan(reads);
  await expect(page.getByRole("dialog", { name: "记一笔" })).toHaveCount(0);
  await expect(gone).toBeVisible();
  await expect(page.getByText("回收站是空的")).toHaveCount(0);
});

test("past midnight a page left open moves on to the new day, and a day that was chosen stays chosen", async ({ page }) => {
  await page.clock.install({ time: new Date(2026, 10, 20, 23, 50) });
  const { state } = await fakeBackend(page, { entries: [entryJson({ id: "y1", title: "昨晚的散步", date: "2026-11-20", time: "20:00" })] });
  await page.goto("/");
  await expect(page.locator("article", { hasText: "昨晚的散步" })).toBeVisible();

  await page.clock.fastForward("09:00:00");
  await expect(page.locator("main header")).toContainText(dayLabel("2026-11-21"));
  await expect(page.getByRole("img", { name: "今天已记录 0 条" })).toBeVisible();
  await expect(waveOf(page)).toHaveAttribute("aria-valuetext", `${dayLabel("2026-11-21")} ${weekdayLabel("2026-11-21")}，没有记录`);
  expect(state.lists.at(-1)).toMatchObject({ toDate: "2026-11-21" });

  await page.getByRole("button", { name: "记一笔" }).click();
  const drawer = page.getByRole("dialog", { name: "记一笔" });
  await expect(drawer.getByLabel("日期", { exact: true })).toHaveValue("2026-11-21");
  await drawer.getByLabel(/今天发生了什么/).fill("今早的咖啡");
  await drawer.getByRole("button", { name: "保存记录" }).click();
  await expect(page.locator("article", { hasText: "今早的咖啡" })).toBeVisible();
  await expect(page.getByRole("img", { name: "今天已记录 1 条" })).toBeVisible();

  await waveOf(page).press("ArrowLeft");
  await expect(page.locator("article", { hasText: "昨晚的散步" })).toBeVisible();
  await page.clock.fastForward("24:00:00");
  await expect(page.locator("main header")).toContainText(dayLabel("2026-11-22"));
  await expect(page.locator("article", { hasText: "昨晚的散步" })).toBeVisible();
});

test("signing out takes the open draft off the screen", async ({ page }) => {
  const { entries } = seed();
  await fakeBackend(page, { entries });
  await page.goto("/");
  await page.getByRole("button", { name: "记一笔" }).click();
  await page.getByRole("dialog", { name: "记一笔" }).getByLabel(/今天发生了什么/).fill("只想自己看到的");
  await openTab(page, "我的");
  await page.getByRole("button", { name: "退出登录" }).click();
  await expect(page.getByRole("heading", { level: 1 })).toHaveText("请先登录");
  await expect(page.getByRole("dialog")).toHaveCount(0);
  await expect(page.locator("input, textarea")).toHaveCount(0);
});
