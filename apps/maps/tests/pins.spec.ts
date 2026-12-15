import { expect, test, type Locator, type Page } from "@playwright/test";
import { serve } from "./serve.ts";

// Coordinate jump and pin sharing. Every test runs on the desktop project and on the phone project.
const EXAMPLE = "#map=3.53/26.35/119.96";
const EXAMPLE_PATTERN = new RegExp(`${EXAMPLE.replace(/\./g, "\\.")}$`);
/** The view after a jump to Beijing: street-level zoom, five decimals at that zoom, then the pin at six. */
const BEIJING_VIEW = "#map=14.00/39.90420/116.40740";
const BEIJING_LINK = `${BEIJING_VIEW}&pin=39.904200/116.407400`;
const BEIJING_COORDS = "39.90420, 116.40740";

const ready = async (page: Page) => {
  await expect(page.locator(".maplibregl-canvas")).toBeVisible();
  await expect(page.getByText("地图加载中…")).toHaveCount(0);
};
const centre = async (page: Page) => {
  const box = (await page.locator(".map").boundingBox())!;
  return { x: box.x + box.width / 2, y: box.y + box.height / 2 };
};
const noOverflow = (page: Page) => page.evaluate(() => document.documentElement.scrollWidth <= window.innerWidth);
const hash = (page: Page) => page.evaluate(() => location.hash);
const gotoButton = (page: Page) => page.getByRole("button", { name: "输入坐标跳转" });
const field = (page: Page) => page.getByLabel("纬度, 经度");
const form = (page: Page) => page.getByRole("form", { name: "坐标跳转" });
const pin = (page: Page) => page.locator(".pin");
const pickedCoords = (page: Page) => page.getByTestId("picked-coords");

/** A tap on a phone and a click on a desktop: what each visitor actually does. */
const press = (button: Locator) => (test.info().project.name === "mobile" ? button.tap() : button.click());

async function openForm(page: Page) {
  await press(gotoButton(page));
  await expect(form(page)).toBeVisible();
  await expect(field(page)).toBeFocused();
}

async function jumpTo(page: Page, text: string) {
  await openForm(page);
  await field(page).fill(text);
  await press(page.getByRole("button", { name: "前往" }));
}

test("coordinates typed into the form move the view and drop a pin that can be closed", async ({ page, context }) => {
  await serve(context);
  await page.goto(`/${EXAMPLE}`);
  await ready(page);
  await openForm(page);
  // The order is on screen, twice: the label of the field and the line under it.
  await expect(form(page).getByText("纬度, 经度", { exact: true })).toBeVisible();
  await expect(form(page)).toContainText("先写纬度，再写经度");
  await expect(field(page)).toHaveAttribute("placeholder", "26.35, 119.96");

  await field(page).fill("39.9042, 116.4074");
  await press(page.getByRole("button", { name: "前往" }));

  await expect(form(page)).toHaveCount(0);
  // Said to a screen reader, once; no message is put on the screen for the jump.
  const said = "已跳转到 39.90420, 116.40740，并放置了图钉。";
  await expect(page.getByRole("status").filter({ hasText: said })).toHaveCount(1);
  await expect(page.getByText(said)).toHaveCount(1);
  await expect(page.locator(".message").filter({ hasText: "已跳转" })).toHaveCount(0);
  await expect(pin(page)).toBeVisible();
  await expect(pickedCoords(page)).toHaveText(BEIJING_COORDS);
  expect(await hash(page)).toBe(BEIJING_LINK);

  // The pin's tip is the point the view was moved to: the middle of the map.
  const box = (await pin(page).boundingBox())!;
  const middle = await centre(page);
  expect(Math.abs(box.x + box.width / 2 - middle.x)).toBeLessThan(4);
  expect(Math.abs(box.y + box.height - middle.y)).toBeLessThan(4);

  // Closing the pin takes it off the map and out of the address; the view stays.
  await press(page.getByRole("button", { name: "关闭坐标" }));
  await expect(pin(page)).toHaveCount(0);
  await expect(pickedCoords(page)).toHaveCount(0);
  await expect.poll(() => hash(page)).toBe(BEIJING_VIEW);
});

test("the field takes the formats people paste: separators, hemisphere letters, full-width characters", async ({ page, context }) => {
  await serve(context);
  await page.goto(`/${EXAMPLE}`);
  await ready(page);
  const cases: [string, string, string][] = [
    ["-33.8688 151.2093", "-33.86880, 151.20930", "&pin=-33.868800/151.209300"],
    ["33.8688 S, 151.2093 E", "-33.86880, 151.20930", "&pin=-33.868800/151.209300"],
    ["（40.7128，－74.0060）", "40.71280, -74.00600", "&pin=40.712800/-74.006000"],
    ["N 51.5074; W 0.1278", "51.50740, -0.12780", "&pin=51.507400/-0.127800"],
  ];
  for (const [typed, shown, parameter] of cases) {
    await jumpTo(page, typed);
    await expect(pickedCoords(page), typed).toHaveText(shown);
    expect(await hash(page), typed).toContain(parameter);
  }
});

test("a link with a pin brings the view and the pin back in a new page and after a refresh", async ({ page, context }) => {
  await serve(context);
  await context.grantPermissions(["clipboard-read", "clipboard-write"]);
  await page.goto(`/${EXAMPLE}`);
  await ready(page);
  await jumpTo(page, "39.9042, 116.4074");
  await expect(pin(page)).toBeVisible();

  // Sharing is the visitor's own action, and the panel says what the link carries.
  await press(page.getByRole("button", { name: "分享当前视角" }));
  const panel = page.getByLabel("分享视角");
  await expect(panel).toContainText("分享当前视角和图钉");
  await expect(panel).toContainText("链接已复制，打开它会还原这个视角和图钉");
  const link = await page.getByLabel("分享链接").inputValue();
  expect(link).toBe(page.url());
  expect(new URL(link).hash).toBe(BEIJING_LINK);
  expect(await page.evaluate(() => navigator.clipboard.readText())).toBe(link);

  // A new page restores both, and so does a refresh of it.
  const other = await context.newPage();
  await other.goto(link);
  await ready(other);
  await expect(pin(other)).toBeVisible();
  await expect(pickedCoords(other)).toHaveText(BEIJING_COORDS);
  expect(await hash(other)).toBe(BEIJING_LINK);
  await other.reload();
  await ready(other);
  await expect(pin(other)).toBeVisible();
  await expect(pickedCoords(other)).toHaveText(BEIJING_COORDS);
  expect(await hash(other)).toBe(BEIJING_LINK);

  // And the page that made the link keeps its own pin through a refresh.
  await page.reload();
  await ready(page);
  await expect(pin(page)).toBeVisible();
  await expect(pickedCoords(page)).toHaveText(BEIJING_COORDS);
  expect(await hash(page)).toBe(BEIJING_LINK);
});

test("a tapped point is a pin too: a refresh keeps it, closing it forgets it", async ({ page, context }) => {
  await serve(context);
  await page.goto(`/${EXAMPLE}`);
  await ready(page);
  const { x, y } = await centre(page);
  await page.mouse.click(x, y);
  await expect(pin(page)).toBeVisible();
  const shown = await pickedCoords(page).innerText();
  const written = (await hash(page)).match(/^#map=3\.53\/26\.35\/119\.96&pin=(-?\d+\.\d{6})\/(-?\d+\.\d{6})$/);
  expect(written).not.toBeNull();
  expect(`${Number(written![1]).toFixed(5)}, ${Number(written![2]).toFixed(5)}`).toBe(shown);

  await page.reload();
  await ready(page);
  await expect(pin(page)).toBeVisible();
  await expect(pickedCoords(page)).toHaveText(shown);

  await press(page.getByRole("button", { name: "关闭坐标" }));
  await expect.poll(() => hash(page)).toBe(EXAMPLE);
  await page.reload();
  await ready(page);
  await expect(pin(page)).toHaveCount(0);
  await expect(pickedCoords(page)).toHaveCount(0);
});

test("without a pin the link is the view link it always was, also after a pin has come and gone", async ({ page, context }) => {
  await serve(context);
  await context.grantPermissions(["clipboard-read", "clipboard-write"]);
  await page.goto("/#map=9.5/39.9/116.4");
  await ready(page);
  await press(page.getByRole("button", { name: "分享当前视角" }));
  await expect(page.getByLabel("分享视角")).toContainText("链接已复制，打开它会还原这个视角。");
  expect(new URL(await page.getByLabel("分享链接").inputValue()).hash).toBe("#map=9.50/39.900/116.400");

  // Place a pin and take it away again: the link is view-only once more.
  await jumpTo(page, "39.9042, 116.4074");
  await press(page.getByRole("button", { name: "关闭坐标" }));
  await press(page.getByRole("button", { name: "分享当前视角" }));
  await expect(page.getByLabel("分享视角")).toContainText("分享当前视角");
  await expect(page.getByLabel("分享视角")).not.toContainText("图钉");
  expect(new URL(await page.getByLabel("分享链接").inputValue()).hash).toBe(BEIJING_VIEW);
});

test("input that cannot be used is explained and the view and the pin stay where they were", async ({ page, context }) => {
  await serve(context);
  await page.goto(`/${EXAMPLE}`);
  await ready(page);
  await openForm(page);
  const refusals: [string, RegExp][] = [
    ["", /请输入坐标/],
    ["abc", /无法识别/],
    ["26.35", /只找到一个数/],
    ["1, 2, 3", /找到了 3 个数/],
    ["26,35 119,96", /找到了 4 个数/],
    ["91, 10", /纬度必须在 -85\.0511 到 85\.0511 之间/],
    ["10, 181", /经度必须在 -180 到 180 之间/],
    ["119.96, 26.35", /先写纬度、后写经度/],
    ["26°21′N 119°57′E", /暂不支持度分秒/],
    ["26.35 E, 119.96 N", /方位字母/],
  ];
  for (const [typed, message] of refusals) {
    await field(page).fill(typed);
    await field(page).press("Enter");
    const alert = form(page).getByRole("alert");
    await expect(alert, typed).toHaveText(message);
    await expect(field(page), typed).toHaveAttribute("aria-invalid", "true");
    // The form is still there with what was typed, nothing moved and no pin appeared.
    await expect(field(page), typed).toHaveValue(typed);
    await expect(pin(page), typed).toHaveCount(0);
    expect(await hash(page), typed).toBe(EXAMPLE);
    // Typing again takes the message away.
    await field(page).press("End");
    await field(page).pressSequentially("0");
    await expect(alert, typed).toHaveCount(0);
    await expect(field(page), typed).toHaveAttribute("aria-invalid", "false");
  }

  // The same with a pin already on the map: neither it nor the view is touched.
  await field(page).fill("39.9042, 116.4074");
  await field(page).press("Enter");
  await expect(pin(page)).toBeVisible();
  expect(await hash(page)).toBe(BEIJING_LINK);
  await openForm(page);
  await field(page).fill("95, 10");
  await field(page).press("Enter");
  await expect(form(page).getByRole("alert")).toBeVisible();
  await expect(pickedCoords(page)).toHaveText(BEIJING_COORDS);
  expect(await hash(page)).toBe(BEIJING_LINK);
});

test("the form closes with its button, with Escape and with the button that opened it, and the focus goes back", async ({ page, context }) => {
  await serve(context);
  await page.goto(`/${EXAMPLE}`);
  await ready(page);
  await openForm(page);
  await press(page.getByRole("button", { name: "关闭跳转面板" }));
  await expect(form(page)).toHaveCount(0);
  await expect(gotoButton(page)).toBeFocused();
  await expect(gotoButton(page)).toHaveAttribute("aria-expanded", "false");

  await openForm(page);
  await expect(gotoButton(page)).toHaveAttribute("aria-expanded", "true");
  await press(gotoButton(page));
  await expect(form(page)).toHaveCount(0);

  if (test.info().project.name === "desktop") {
    await openForm(page);
    await field(page).press("Escape");
    await expect(form(page)).toHaveCount(0);
    await expect(gotoButton(page)).toBeFocused();
  }
  expect(await hash(page)).toBe(EXAMPLE);
});

test("editing the address moves the pin with the view, and an address without a valid pin has none", async ({ page, context }) => {
  await serve(context);
  await page.goto("/");
  await ready(page);
  await page.evaluate(() => (location.hash = "#map=6/48.85/2.35&pin=48.8566/2.3522"));
  await expect.poll(() => hash(page)).toBe("#map=6.00/48.85/2.35&pin=48.856600/2.352200");
  await expect(pin(page)).toBeVisible();
  await expect(pickedCoords(page)).toHaveText("48.85660, 2.35220");

  // A new address without a pin takes the pin away.
  await page.evaluate(() => (location.hash = "#map=6/48.85/2.35"));
  await expect.poll(() => hash(page)).toBe("#map=6.00/48.85/2.35");
  await expect(pin(page)).toHaveCount(0);

  // A bad view still falls back to the default view, and a good pin is still shown.
  await page.evaluate(() => (location.hash = "#map=bad&pin=48.8566/2.3522"));
  await expect.poll(() => hash(page)).toBe("#map=3.50/30.00/105.00&pin=48.856600/2.352200");
  await expect(pin(page)).toBeVisible();

  // A bad pin is dropped without costing the view.
  await page.evaluate(() => (location.hash = "#map=7/31.23/121.47&pin=91/10"));
  await expect.poll(() => hash(page)).toBe("#map=7.00/31.23/121.47");
  await expect(pin(page)).toHaveCount(0);
});

test("links with a damaged pin open the view and no pin; an old link opens as before", async ({ page, context }) => {
  await serve(context);
  for (const bad of ["nope", "91/10", "10/181", "1/2/3", "1,2", "1e1/2", "/", ""]) {
    // A fresh page each time, so this is a first load and not an edit of the address.
    await page.goto("about:blank");
    await page.goto(`/${EXAMPLE}&pin=${bad}`);
    await ready(page);
    await expect(page, bad).toHaveURL(EXAMPLE_PATTERN);
    await expect(pin(page), bad).toHaveCount(0);
    await expect(pickedCoords(page), bad).toHaveCount(0);
  }
  await page.goto("about:blank");
  await page.goto(`/${EXAMPLE}`);
  await ready(page);
  await expect(page).toHaveURL(EXAMPLE_PATTERN);
  await expect(pin(page)).toHaveCount(0);
});

test("the location marker is not a pick: it is never a pin in the address or in the shared link", async ({ page, context }) => {
  await serve(context);
  await context.grantPermissions(["geolocation", "clipboard-read", "clipboard-write"]);
  await context.setGeolocation({ latitude: 31.2304, longitude: 121.4737, accuracy: 25 });
  await page.goto(`/${EXAMPLE}`);
  await ready(page);
  await press(page.getByRole("button", { name: "定位到我的位置" }));
  await expect(page.getByText(/已定位到你的位置/)).toBeVisible();
  await expect(page.locator(".me")).toBeVisible();
  // The view moves to the position; the address names that view and nothing else.
  await expect.poll(() => hash(page), { timeout: 15000 }).toBe("#map=12.00/31.2304/121.4737");
  await expect(pin(page)).toHaveCount(0);
  await expect(pickedCoords(page)).toHaveCount(0);
  await press(page.getByRole("button", { name: "分享当前视角" }));
  await expect(page.getByLabel("分享视角")).not.toContainText("图钉");
  expect(new URL(await page.getByLabel("分享链接").inputValue()).hash).toBe("#map=12.00/31.2304/121.4737");

  // With a pin of the visitor's own, the link carries exactly that pin: not the position of the blue dot.
  await jumpTo(page, "39.9042, 116.4074");
  await press(page.getByRole("button", { name: "定位到我的位置" }));
  await expect.poll(() => hash(page), { timeout: 15000 }).toBe("#map=14.00/31.23040/121.47370&pin=39.904200/116.407400");
  await press(page.getByRole("button", { name: "分享当前视角" }));
  expect(new URL(await page.getByLabel("分享链接").inputValue()).hash).toBe("#map=14.00/31.23040/121.47370&pin=39.904200/116.407400");
  await expect(pin(page)).toHaveCount(1);
  await expect(page.locator(".me")).toBeVisible();
});

test("the form fits the screen, clear of the buttons and the other panels, and is easy to use with a thumb", async ({ page, context }) => {
  await serve(context);
  await context.grantPermissions(["clipboard-read", "clipboard-write"]);
  await page.goto(`/${EXAMPLE}`);
  await ready(page);
  const { x, y } = await centre(page);
  await page.mouse.click(x, y);
  await press(page.getByRole("button", { name: "分享当前视角" }));
  await openForm(page);
  // The longest message is on screen too.
  await field(page).fill("119.296494,26.074508");
  await field(page).press("Enter");
  await expect(form(page).getByRole("alert")).toBeVisible();

  expect(await noOverflow(page)).toBe(true);
  const viewport = page.viewportSize()!;
  const within = (b: { x: number; y: number; width: number; height: number }) => {
    expect(b.x).toBeGreaterThanOrEqual(0);
    expect(b.x + b.width).toBeLessThanOrEqual(viewport.width);
    expect(b.y).toBeGreaterThanOrEqual(0);
    expect(b.y + b.height).toBeLessThanOrEqual(viewport.height);
  };
  const goto = (await form(page).boundingBox())!;
  const picked = (await page.getByLabel("所选位置", { exact: true }).boundingBox())!;
  const share = (await page.getByLabel("分享视角", { exact: true }).boundingBox())!;
  for (const b of [goto, picked, share]) within(b);
  // The form is above the panels and left of the column of buttons, so nothing covers anything.
  expect(goto.y + goto.height).toBeLessThanOrEqual(Math.min(picked.y, share.y) + 1);
  for (const name of ["放大地图", "缩小地图", "定位到我的位置", "分享当前视角", "输入坐标跳转"]) {
    const b = (await page.getByRole("button", { name }).boundingBox())!;
    within(b);
    // Clear of the button by a gap, not touching it.
    expect(goto.x + goto.width + 8, name).toBeLessThanOrEqual(b.x);
    // Every button is a target a thumb can hit.
    expect(b.width, name).toBeGreaterThanOrEqual(44);
    expect(b.height, name).toBeGreaterThanOrEqual(44);
  }
  const submit = (await page.getByRole("button", { name: "前往" }).boundingBox())!;
  const typed = (await field(page).boundingBox())!;
  const reason = (await form(page).getByRole("alert").boundingBox())!;
  expect(submit.height).toBeGreaterThanOrEqual(44);
  expect(typed.height).toBeGreaterThanOrEqual(44);
  if (viewport.width <= 480) {
    // Little width beside the buttons: the field takes all the form has, the reason is right under it, the button is last.
    expect(typed.width).toBeGreaterThanOrEqual(goto.width - 2 * (12 + 2) - 1);
    expect(reason.y).toBeGreaterThanOrEqual(typed.y + typed.height);
    expect(submit.y).toBeGreaterThanOrEqual(reason.y + reason.height);
  } else {
    // Room enough: the field and the button are on one line, the reason is under both.
    expect(submit.x).toBeGreaterThanOrEqual(typed.x + typed.width);
    expect(Math.abs(submit.y - typed.y)).toBeLessThan(2);
    expect(reason.y).toBeGreaterThanOrEqual(typed.y + typed.height);
  }
  if (test.info().project.name === "mobile") {
    const close = (await page.getByRole("button", { name: "关闭跳转面板" }).boundingBox())!;
    expect(close.width).toBeGreaterThanOrEqual(44);
    expect(close.height).toBeGreaterThanOrEqual(44);
  }
  // 16px or more, or iOS zooms the page in when the field is focused.
  expect(await field(page).evaluate((element) => parseFloat(getComputedStyle(element).fontSize))).toBeGreaterThanOrEqual(16);
});
