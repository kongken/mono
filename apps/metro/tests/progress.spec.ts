import { expect, test, type Page } from "@playwright/test";
import { PASSWORD, refocus, setup } from "./support";

// A rider's progress on the start page's city cards (docs/metro/features.md), against the fake BFF.

const LIST = "bff.metro.v1.RiderService/ListMyLines";
const card = (page: Page, name: string) => page.getByRole("listitem").filter({ has: page.getByRole("heading", { level: 3, name, exact: true }) });
const progress = (page: Page, name: string) => card(page, name).getByTestId("city-progress");

/** Shanghai with two operating lines and a retired one, and Beijing with one. */
async function prepare(page: Page, signedIn = true) {
  const s = await setup(page, { signedIn });
  const { cities, lines } = s.fake.state;
  cities.push({ ...cities[0]!, id: "c2", slug: "beijing", name: "北京" });
  lines.push(
    { ...lines[0]!, id: "x1", code: "sh-old", name: "旧线", number: 9, status: "LINE_STATUS_RETIRED" },
    { ...lines[0]!, id: "x2", code: "bj-1", citySlug: "beijing", name: "1号线" },
  );
  return s;
}

test("a card shows how many of the city's operating lines were ridden, the same number as the city's page", async ({ page }) => {
  const { fake, account } = await prepare(page);
  fake.state.ridesBy.set(account.id, new Map([["sh-1", 2019], ["sh-old", 2001]]));
  await page.goto("/");
  await expect(progress(page, "上海")).toHaveText("坐过 1 / 2 条");
  // A city never ridden in keeps its plain card.
  await expect(card(page, "北京")).toBeVisible();
  await expect(progress(page, "北京")).toHaveCount(0);
  // Side by side, both cards have their figures at the same height whether or not there is progress below them.
  const figures = async (name: string) => (await card(page, name).getByText("里程").boundingBox())!.y - (await card(page, name).boundingBox())!.y;
  expect(Math.abs((await figures("上海")) - (await figures("北京")))).toBeLessThan(1);
  // Searching and filtering go on as before, with the progress on what is left.
  await page.getByLabel("搜索城市或线路").fill("上海");
  await expect(card(page, "北京")).toHaveCount(0);
  await expect(progress(page, "上海")).toBeVisible();
  expect(await page.evaluate(() => document.documentElement.scrollWidth <= window.innerWidth)).toBe(true);

  await card(page, "上海").getByRole("link").click();
  await expect(page.getByText("/ 2 条已坐过")).toBeVisible();
  await expect(page.getByRole("img", { name: "已坐过 1 条，共 2 条" })).toBeVisible();
});

test("a visitor's cards are plain and nobody's records are asked for", async ({ page }) => {
  const { fake } = await prepare(page, false);
  await page.goto("/");
  await expect(card(page, "上海")).toBeVisible();
  await expect(page.getByRole("button", { name: "登录", exact: true })).toBeVisible();
  await expect(page.getByTestId("city-progress")).toHaveCount(0);
  expect(fake.state.calls).not.toContain(LIST);
});

test("records that cannot be read are said to be missing, not shown as never ridden, and can be read again", async ({ page }) => {
  const { fake, account } = await prepare(page);
  fake.state.ridesBy.set(account.id, new Map([["sh-1", 0]]));
  let down = true;
  await page.route(`**/${LIST}`, (r) => (down ? r.fulfill({ status: 503, contentType: "application/json", body: '{"code":"unavailable","message":"down"}' }) : r.fallback()));
  await page.goto("/");
  await expect(page.getByText("你的乘坐记录没有加载成功")).toBeVisible();
  await expect(card(page, "上海")).toBeVisible();
  await expect(page.getByTestId("city-progress")).toHaveCount(0);
  down = false;
  await page.getByRole("button", { name: "重新加载" }).click();
  await expect(progress(page, "上海")).toHaveText("坐过 1 / 2 条");
  await expect(page.getByText("你的乘坐记录没有加载成功")).toHaveCount(0);
});

test("another account signed in elsewhere brings its own progress, and signing out takes it away", async ({ page }) => {
  await page.clock.install();
  const { accounts, account, fake } = await prepare(page);
  const b = accounts.addAccount({ email: "other@example.com", password: PASSWORD, displayName: "另一位骑行者" });
  fake.state.ridesBy.set(account.id, new Map([["sh-1", 0]]));
  fake.state.ridesBy.set(b.id, new Map([["bj-1", 0]]));
  await page.goto("/");
  await expect(progress(page, "上海")).toBeVisible();
  accounts.signIn(b);
  await refocus(page);
  await expect(progress(page, "北京")).toHaveText("坐过 1 / 1 条");
  await expect(progress(page, "上海")).toHaveCount(0);
  accounts.signOut();
  await refocus(page);
  await expect(page.getByRole("button", { name: "登录", exact: true })).toBeVisible();
  await expect(page.getByTestId("city-progress")).toHaveCount(0);
  await expect(card(page, "北京")).toBeVisible();
});
