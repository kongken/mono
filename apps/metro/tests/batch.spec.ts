import { expect, test, type Page } from "@playwright/test";
import { setup } from "./support";

// Marking several lines of a city at once (docs/metro/features.md), against the fake BFF. The service's own rules are
// tested on PostgreSQL (internal/metro/application) and through the BFF (internal/e2e TestChainMetroRider*).

const METHOD = "bff.metro.v1.RiderService/MarkLines";

/** Shanghai with `extra` more operating lines, signed in, with the records read. */
async function open(page: Page, opts: { rides?: Record<string, number>; extra?: number } = {}) {
  const { fake, account } = await setup(page, { signedIn: true });
  for (let n = 3; n < 3 + (opts.extra ?? 1); n++) fake.state.lines.push({ ...fake.state.lines[0]!, id: `x${n}`, code: `sh-${n}`, name: `${n}号线`, number: n });
  fake.state.ridesBy.set(account.id, new Map(Object.entries(opts.rides ?? {})));
  await page.goto("/cities/shanghai");
  await expect(start(page)).toBeVisible();
  const rides = () => Object.fromEntries(fake.state.ridesBy.get(account.id)!);
  const batches = () => fake.state.writes.filter((w) => w.method === METHOD);
  return { fake, rides, batches };
}

const start = (page: Page) => page.getByRole("button", { name: "批量标记", exact: true });
const bar = (page: Page) => page.getByTestId("batch-bar");
const card = (page: Page, code: string) => page.getByTestId(`line-${code}`);
const box = (page: Page, code: string) => card(page, code).getByRole("checkbox");
const save = (page: Page) => bar(page).getByRole("button", { name: "保存" }).click();
const noOverflow = (page: Page) => page.evaluate(() => document.documentElement.scrollWidth <= window.innerWidth);

test("lines are picked by their cards and saved together with one year, and /me follows", async ({ page }) => {
  const { rides, batches } = await open(page, { rides: { "sh-2": 2019 } });
  await start(page).click();
  // A line with a record shows it and cannot be picked; no card opens the single editor meanwhile.
  await expect(card(page, "sh-2")).toContainText("已坐过 · 2019 年");
  await expect(box(page, "sh-2")).toHaveCount(0);
  await expect(page.getByRole("button", { name: /标记坐过|编辑足迹/ })).toHaveCount(0);
  await expect(bar(page).getByRole("button", { name: "保存" })).toBeDisabled();

  // The whole card is the target, not only the box.
  await card(page, "sh-1").click({ position: { x: 60, y: 30 } });
  await expect(page.getByRole("checkbox", { name: "选择 1号线" })).toBeChecked();
  await box(page, "sh-3").check();
  await expect(bar(page)).toContainText("已选 2 条");
  await bar(page).getByLabel("乘坐年份（可选）").fill("2024");
  await save(page);

  await expect(page.getByTestId("batch-saved")).toHaveText("已标记 2 条线路。");
  await expect(page.getByTestId("batch-saved")).toBeFocused();
  await expect(bar(page)).toHaveCount(0);
  for (const code of ["sh-1", "sh-3"]) await expect(card(page, code)).toContainText("已坐过 · 2024 年");
  await expect(card(page, "sh-2")).toContainText("已坐过 · 2019 年");
  await expect(page.getByText("/ 3 条已坐过")).toBeVisible();
  // Nothing is left to mark, so there is no way into the mode.
  await expect(start(page)).toHaveCount(0);
  expect(rides()).toEqual({ "sh-1": 2024, "sh-2": 2019, "sh-3": 2024 });
  expect(batches().map((w) => w.body)).toEqual([{ lineCodes: ["sh-1", "sh-3"], riddenYear: 2024 }]);

  await page.goto("/me");
  await expect(page.getByRole("region", { name: "上海" })).toContainText("3 条");
});

test("a visitor has no way into the mode", async ({ page }) => {
  await setup(page);
  await page.goto("/cities/shanghai");
  await expect(card(page, "sh-1").getByRole("button", { name: "标记坐过" })).toBeEnabled();
  await expect(start(page)).toHaveCount(0);
});

test("a record another tab made in the meantime keeps its year", async ({ page }) => {
  const { fake, rides } = await open(page);
  await start(page).click();
  await page.getByRole("button", { name: "全选当前显示的 3 条" }).click();
  await bar(page).getByLabel("乘坐年份（可选）").fill("2024");
  fake.state.rides.set("sh-2", 2019);
  await save(page);
  await expect(page.getByTestId("batch-saved")).toHaveText("已标记 2 条线路；另有 1 条已有记录，保持不变。");
  await expect(card(page, "sh-2")).toContainText("已坐过 · 2019 年");
  expect(rides()).toEqual({ "sh-1": 2024, "sh-2": 2019, "sh-3": 2024 });
});

test("a line that can no longer be marked stops the whole batch and is named; without it the rest is saved", async ({ page }) => {
  const { fake, rides } = await open(page);
  await start(page).click();
  await page.getByRole("button", { name: "全选当前显示的 3 条" }).click();
  await bar(page).getByLabel("乘坐年份（可选）").fill("2024");
  fake.state.lines.find((l) => l.code === "sh-2")!.status = "LINE_STATUS_RETIRED";
  await save(page);
  await expect(bar(page).getByRole("alert")).toContainText("整批都没有保存：2号线。");
  expect(rides()).toEqual({});
  await expect(bar(page)).toContainText("已选 3 条");
  await expect(bar(page).getByLabel("乘坐年份（可选）")).toHaveValue("2024");
  await box(page, "sh-2").uncheck();
  await save(page);
  await expect(page.getByTestId("batch-saved")).toHaveText("已标记 2 条线路。");
  expect(rides()).toEqual({ "sh-1": 2024, "sh-3": 2024 });
});

for (const reached of [false, true]) {
  test(`a save that fails ${reached ? "after the service did it" : "on its way"} keeps the picks and the year, and the retry ends with one record each`, async ({ page }) => {
    const { fake, rides } = await open(page);
    let down = true;
    await page.route(`**/${METHOD}`, (route) => {
      if (!down) return route.fallback();
      down = false;
      if (reached) for (const code of ["sh-1", "sh-3"]) fake.state.rides.set(code, 2024);
      return route.abort("connectionreset");
    });
    await start(page).click();
    await box(page, "sh-1").check();
    await box(page, "sh-3").check();
    await bar(page).getByLabel("乘坐年份（可选）").fill("2024");
    await save(page);
    await expect(bar(page).getByRole("alert")).toContainText("没有保存成功");
    await expect(box(page, "sh-1")).toBeChecked();
    await expect(bar(page).getByLabel("乘坐年份（可选）")).toHaveValue("2024");
    await save(page);
    await expect(page.getByTestId("batch-saved")).toHaveText(reached ? "这 2 条线路都已有记录，没有重复添加。" : "已标记 2 条线路。");
    await expect(card(page, "sh-1")).toContainText("已坐过 · 2024 年");
    expect(rides()).toEqual({ "sh-1": 2024, "sh-3": 2024 });
  });
}

test("picks outlive a filter, and the bar says how many it hides", async ({ page }) => {
  await open(page);
  await start(page).click();
  await box(page, "sh-1").check();
  const search = page.getByLabel("搜索线路或站点");
  await search.fill("2号线");
  await expect(card(page, "sh-1")).toHaveCount(0);
  await expect(bar(page)).toContainText("其中 1 条不在当前筛选中");
  await page.getByRole("button", { name: "全选当前显示的 1 条" }).click();
  await expect(bar(page)).toContainText("已选 2 条");
  await page.getByRole("button", { name: "取消选择当前显示的 1 条" }).click();
  await expect(bar(page)).toContainText("已选 1 条");
  await search.fill("");
  await expect(box(page, "sh-1")).toBeChecked();
  await expect(box(page, "sh-2")).not.toBeChecked();
  await expect(bar(page)).not.toContainText("不在当前筛选中");
});

test("a year out of range is explained and not sent; leaving drops the picks and writes nothing", async ({ page }) => {
  const { batches } = await open(page);
  await start(page).click();
  await box(page, "sh-1").check();
  const year = bar(page).getByLabel("乘坐年份（可选）");
  await year.fill("1899");
  await save(page);
  await expect(bar(page)).toContainText("填写 1900 到");
  await expect(year).toBeFocused();
  await bar(page).getByRole("button", { name: "取消" }).click();
  await expect(bar(page)).toHaveCount(0);
  await expect(start(page)).toBeFocused();
  await expect(card(page, "sh-1").getByRole("button", { name: "标记坐过" })).toBeVisible();
  await start(page).click();
  await expect(box(page, "sh-1")).not.toBeChecked();
  expect(batches()).toEqual([]);
});

test("the bar stays in reach on a long list without covering the navigation, the last card or the focus", async ({ page }) => {
  await open(page, { extra: 16 });
  await start(page).click();
  const inView = async () => {
    const at = (await bar(page).boundingBox())!;
    // The phone's navigation is at the bottom; a wide screen has its own at the top.
    const nav = page.getByRole("navigation", { name: "底部导航" });
    expect(at.y).toBeGreaterThanOrEqual(0);
    expect(at.y + at.height).toBeLessThanOrEqual((await nav.count()) > 0 ? (await nav.boundingBox())!.y : page.viewportSize()!.height);
    return at;
  };
  await box(page, "sh-5").scrollIntoViewIfNeeded();
  await expect(async () => void (await inView())).toPass();
  // From the keyboard: every box that takes the focus is clear of the bar.
  await box(page, "sh-1").focus();
  for (let i = 0; i < 17; i++) {
    await page.keyboard.press("Tab");
    expect(await page.evaluate(() => (document.activeElement as HTMLInputElement).type)).toBe("checkbox");
    // The page scrolls smoothly, so the box gets there in a moment.
    await expect(async () => {
      const bottom = await page.evaluate(() => document.activeElement!.getBoundingClientRect().bottom);
      expect(bottom).toBeLessThanOrEqual((await inView()).y);
    }).toPass({ timeout: 3000 });
  }
  await page.keyboard.press("Space");
  await expect(bar(page)).toContainText("已选 1 条");
  // At the end of the list the bar comes after the last card instead of lying on it.
  await page.evaluate(() => window.scrollTo({ top: document.documentElement.scrollHeight, behavior: "instant" }));
  const last = (await card(page, "sh-18").boundingBox())!;
  expect(last.y + last.height).toBeLessThanOrEqual((await bar(page).boundingBox())!.y);
  expect(await noOverflow(page)).toBe(true);
  await page.setViewportSize({ width: 320, height: 640 });
  expect(await noOverflow(page)).toBe(true);
});
