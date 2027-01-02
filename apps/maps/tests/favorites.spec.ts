import { expect, test, type Locator, type Page } from "@playwright/test";
import { serve, tilesSettled } from "./serve.ts";

// Saved places. Every test runs on the desktop project and on the phone project (touch taps there).
const EXAMPLE = "#map=3.53/26.35/119.96";
const KEY = "oz-maps-favorites-v1";
const BACKUP_KEY = "oz-maps-favorites-v1-unreadable";

const ready = async (page: Page) => {
  await expect(page.locator(".maplibregl-canvas")).toBeVisible();
  await expect(page.getByText("地图加载中…")).toHaveCount(0);
};
const press = (button: Locator) => (test.info().project.name === "mobile" ? button.tap() : button.click());
const hash = (page: Page) => page.evaluate(() => location.hash);
const stored = (page: Page) => page.evaluate((key) => localStorage.getItem(key), KEY);
const storedItems = async (page: Page) => (JSON.parse((await stored(page)) ?? '{"items":[]}') as { items: { name: string; note: string; group: string; lat: number; lng: number }[] }).items;

const search = (page: Page) => page.getByRole("combobox", { name: "搜索城市或机场" });
const pin = (page: Page) => page.locator(".pin");
const listButton = (page: Page) => page.getByRole("button", { name: "收藏夹", exact: true });
const panel = (page: Page) => page.getByRole("region", { name: "收藏的地点" });
const rows = (page: Page) => page.getByTestId("favorite");
const saveButton = (page: Page) => page.getByRole("button", { name: "收藏此地点" });
const savedLine = (page: Page) => page.getByTestId("picked-favorite");
const noOverflow = (page: Page) => page.evaluate(() => document.documentElement.scrollWidth <= window.innerWidth);

async function openList(page: Page) {
  await press(listButton(page));
  await expect(panel(page)).toBeVisible();
}

/** Choose a catalogue city in the search box: the map jumps there and the picked panel shows it. */
async function pickCity(page: Page, query: string, name: string) {
  await search(page).fill(query);
  await search(page).press("Enter");
  await expect(page.getByTestId("picked-place")).toContainText(name);
}

async function tapMapAt(page: Page, dx: number, dy: number) {
  const box = (await page.locator(".map").boundingBox())!;
  const x = box.x + box.width / 2 + dx;
  const y = box.y + box.height / 2 + dy;
  if (test.info().project.name === "mobile") await page.touchscreen.tap(x, y);
  else await page.mouse.click(x, y);
}

test("a place chosen in the search is saved with its name, listed, kept after a refresh and found again from the list", async ({ page, context }) => {
  await serve(context);
  await page.goto(`/${EXAMPLE}`);
  await ready(page);
  await openList(page);
  await expect(page.getByTestId("favorites-empty")).toBeVisible();
  await press(page.getByRole("button", { name: "关闭收藏夹" }));
  await expect(panel(page)).toHaveCount(0);

  await pickCity(page, "上海", "上海");
  await press(saveButton(page));
  await expect(savedLine(page)).toContainText("已收藏：上海");
  await expect(saveButton(page)).toHaveCount(0);
  // Saving moves nothing and writes nothing into the address.
  expect(await hash(page)).toMatch(/^#map=10\.00\/31\.2\d+\/121\.4\d+&pin=31\.22\d+\/121\.45\d+$/);

  await openList(page);
  await expect(rows(page)).toHaveCount(1);
  await expect(rows(page).first()).toContainText("上海");
  await expect(rows(page).first()).toContainText("城市");
  await expect(rows(page).first()).toContainText("31.22");
  await expect(panel(page)).toContainText("不会上传");

  // In a fresh page (a different address, so a real navigation) the list is still there, and the map is elsewhere.
  await page.goto("about:blank");
  await page.goto(`/${EXAMPLE}`);
  await ready(page);
  await expect(pin(page)).toHaveCount(0);
  await openList(page);
  await expect(rows(page)).toHaveCount(1);
  await press(page.getByRole("button", { name: "回到地图：上海" }));
  // The list closes, the map is at the place, the pin is on it, and the address names both.
  await expect(panel(page)).toHaveCount(0);
  await expect(pin(page)).toBeVisible();
  await expect.poll(() => hash(page)).toMatch(/^#map=10\.00\/31\.2\d+\/121\.4\d+&pin=31\.22\d+\/121\.45\d+$/);
  await expect(page.getByTestId("picked-coords")).toContainText("31.22");
  await expect(savedLine(page)).toContainText("已收藏：上海");
  await expect(page.getByRole("status").filter({ hasText: "已回到收藏的地点上海，并放置了图钉。" })).toHaveCount(1);
  await expect(listButton(page)).toBeFocused();
});

test("a tapped point is saved under its coordinates, once, and the list shows the newest first", async ({ page, context }) => {
  await serve(context);
  await page.goto(`/${EXAMPLE}`);
  await ready(page);
  await tapMapAt(page, 0, 0);
  await expect(pin(page)).toBeVisible();
  const coords = (await page.getByTestId("picked-coords").innerText()).trim();
  await press(saveButton(page));
  await expect(savedLine(page)).toContainText(`已收藏：${coords}`);
  expect((await storedItems(page)).map((item) => item.name)).toEqual([coords]);

  // The same point is not saved twice: there is no button to press, and the list has one row.
  await expect(saveButton(page)).toHaveCount(0);
  await press(page.getByRole("button", { name: "查看收藏夹" }));
  await expect(rows(page)).toHaveCount(1);
  await press(page.getByRole("button", { name: "关闭收藏夹" }));

  await pickCity(page, "tokyo", "东京");
  await press(saveButton(page));
  await openList(page);
  await expect(rows(page)).toHaveCount(2);
  await expect(rows(page).first()).toContainText("东京");
  await expect(rows(page).nth(1)).toContainText(coords);
  // The panels of the picked place and of the list never share the screen.
  await expect(page.getByLabel("所选位置")).toHaveCount(0);
});

test("a saved place is renamed, given a note and a group, filtered by group, and the changes last", async ({ page, context }) => {
  await serve(context);
  await page.goto(`/${EXAMPLE}`);
  await ready(page);
  for (const [query, name] of [
    ["上海", "上海"],
    ["paris", "巴黎"],
    ["tokyo", "东京"],
  ]) {
    await pickCity(page, query, name);
    await press(saveButton(page));
    await expect(savedLine(page)).toBeVisible();
  }
  await openList(page);
  await expect(rows(page)).toHaveCount(3);
  // No groups yet, so no filter.
  await expect(page.getByRole("group", { name: "按分组筛选" })).toHaveCount(0);

  const edit = async (name: string, fields: { name?: string; group?: string; note?: string }) => {
    await press(page.getByRole("button", { name: `编辑 ${name}`, exact: true }));
    const form = page.getByRole("form", { name: `编辑 ${name}` });
    await expect(form.getByLabel("名称")).toBeFocused();
    if (fields.name !== undefined) await form.getByLabel("名称").fill(fields.name);
    if (fields.group !== undefined) await form.getByLabel("分组（可留空）").fill(fields.group);
    if (fields.note !== undefined) await form.getByLabel("备注（可留空）").fill(fields.note);
    await press(form.getByRole("button", { name: "保存" }));
    await expect(form).toHaveCount(0);
  };

  await edit("上海", { name: "  出差  上海 ", group: "出差", note: "外滩\n住在人民广场" });
  await edit("东京", { group: "想去", note: "樱花季" });
  await edit("巴黎", { group: "想去" });

  // Saving brings focus back to the edit button of the row that was edited last.
  await expect(page.getByRole("button", { name: "编辑 巴黎" })).toBeFocused();
  const shanghai = rows(page).filter({ hasText: "出差 上海" });
  await expect(shanghai).toContainText("出差");
  await expect(shanghai).toContainText("外滩");
  await expect(shanghai).toContainText("住在人民广场");

  const filter = page.getByRole("group", { name: "按分组筛选" });
  await expect(filter.getByRole("button", { name: "全部（3）" })).toHaveAttribute("aria-pressed", "true");
  await press(filter.getByRole("button", { name: "想去（2）" }));
  await expect(rows(page)).toHaveCount(2);
  await expect(panel(page)).not.toContainText("出差 上海");
  await press(filter.getByRole("button", { name: "出差（1）" }));
  await expect(rows(page)).toHaveCount(1);
  await expect(rows(page).first()).toContainText("出差 上海");
  await press(filter.getByRole("button", { name: "全部（3）" }));
  await expect(rows(page)).toHaveCount(3);

  // What is kept is what was typed, normalised; nothing about it is in the address.
  const kept = await storedItems(page);
  expect(kept.map((item) => [item.name, item.group, item.note])).toEqual([
    ["出差 上海", "出差", "外滩\n住在人民广场"],
    ["巴黎", "想去", ""],
    ["东京", "想去", "樱花季"],
  ]);
  expect(decodeURIComponent(await hash(page))).not.toMatch(/出差|想去|樱花/);

  await page.reload();
  await ready(page);
  await openList(page);
  await expect(rows(page)).toHaveCount(3);
  await expect(rows(page).filter({ hasText: "出差 上海" })).toContainText("住在人民广场");
  await expect(filter.getByRole("button", { name: "想去（2）" })).toBeVisible();

  // A renamed place is the one that is gone back to.
  await press(page.getByRole("button", { name: "回到地图：出差 上海" }));
  await expect(savedLine(page)).toContainText("已收藏：出差 上海");
});

test("an edit that cannot be saved says why and keeps what was typed; Esc and cancel leave the place alone", async ({ page, context }) => {
  await serve(context);
  await page.goto(`/${EXAMPLE}`);
  await ready(page);
  await pickCity(page, "paris", "巴黎");
  await press(saveButton(page));
  await openList(page);

  await press(page.getByRole("button", { name: "编辑 巴黎" }));
  const form = page.getByRole("form", { name: "编辑 巴黎" });
  await form.getByLabel("名称").fill("   ");
  await form.getByLabel("备注（可留空）").fill("留着");
  await press(form.getByRole("button", { name: "保存" }));
  await expect(form.getByRole("alert")).toHaveText("名称不能为空。");
  await expect(form.getByLabel("名称")).toHaveAttribute("aria-invalid", "true");
  await expect(form.getByLabel("名称")).toBeFocused();
  await expect(form.getByLabel("备注（可留空）")).toHaveValue("留着");
  await form.getByLabel("名称").fill("巴黎铁塔");
  await expect(form.getByRole("alert")).toHaveCount(0);

  // Esc closes the edit only, and changes nothing.
  await form.getByLabel("名称").press("Escape");
  await expect(form).toHaveCount(0);
  await expect(panel(page)).toBeVisible();
  await expect(rows(page).first()).toContainText("巴黎");
  await expect(rows(page).first()).not.toContainText("铁塔");

  await press(page.getByRole("button", { name: "编辑 巴黎" }));
  await page.getByRole("form", { name: "编辑 巴黎" }).getByLabel("名称").fill("别的");
  await press(page.getByRole("form", { name: "编辑 巴黎" }).getByRole("button", { name: "取消" }));
  await expect(rows(page).first()).toContainText("巴黎");
  expect((await storedItems(page)).map((item) => item.name)).toEqual(["巴黎"]);
});

test("deleting asks first; cancel keeps the place, confirming removes it for good", async ({ page, context }) => {
  await serve(context);
  await page.goto(`/${EXAMPLE}`);
  await ready(page);
  for (const [query, name] of [
    ["上海", "上海"],
    ["paris", "巴黎"],
  ]) {
    await pickCity(page, query, name);
    await press(saveButton(page));
  }
  await openList(page);
  await press(page.getByRole("button", { name: "删除 上海" }));
  await expect(page.getByRole("group", { name: "删除 上海" })).toContainText("删除“上海”？");
  await press(page.getByRole("button", { name: "取消" }));
  await expect(rows(page)).toHaveCount(2);

  await press(page.getByRole("button", { name: "删除 上海" }));
  await press(page.getByRole("button", { name: "确认删除" }));
  await expect(rows(page)).toHaveCount(1);
  await expect(panel(page)).not.toContainText("上海");
  await expect(panel(page)).toBeFocused();
  expect((await storedItems(page)).map((item) => item.name)).toEqual(["巴黎"]);
  await page.reload();
  await ready(page);
  await openList(page);
  await expect(rows(page)).toHaveCount(1);

  await press(page.getByRole("button", { name: "删除 巴黎" }));
  await press(page.getByRole("button", { name: "确认删除" }));
  await expect(page.getByTestId("favorites-empty")).toBeVisible();
  expect(await storedItems(page)).toEqual([]);

  // A deleted place can be saved again from its pin.
  await press(page.getByRole("button", { name: "关闭收藏夹" }));
  await expect(saveButton(page)).toBeVisible();
});

test("saving needs no network and nothing leaves the page: no request, no address change, no share link", async ({ page, context }) => {
  const net = await serve(context);
  await context.grantPermissions(["clipboard-read", "clipboard-write"]);
  await page.goto(`/${EXAMPLE}`);
  await ready(page);
  await tilesSettled(page, net);
  const opened = net.tiles;
  await pickCity(page, "上海", "上海");
  // The map has moved there: its tiles are the last thing asked for before the place is saved.
  await tilesSettled(page, net, opened);
  const before = await hash(page);
  const requests: string[] = [];
  page.on("request", (request) => requests.push(request.url()));
  await press(saveButton(page));
  await expect(savedLine(page)).toBeVisible();
  await openList(page);
  await press(page.getByRole("button", { name: "编辑 上海" }));
  await page.getByRole("form", { name: "编辑 上海" }).getByLabel("备注（可留空）").fill("私人备注");
  await press(page.getByRole("form", { name: "编辑 上海" }).getByRole("button", { name: "保存" }));
  await press(page.getByRole("button", { name: "关闭收藏夹" }));
  expect(requests).toEqual([]);
  expect(await hash(page)).toBe(before);
  expect(net.other.filter((path) => !path.startsWith("/sprites/"))).toEqual([]);

  await press(page.getByRole("button", { name: "分享当前视角" }));
  const link = await page.getByLabel("分享链接").inputValue();
  expect(decodeURIComponent(link)).not.toMatch(/私人备注|上海/);
  expect(link).toBe(page.url());
});

test("when the browser will not keep the places the visitor is told, and the list still works for the visit", async ({ page, context }) => {
  await serve(context);
  await page.addInitScript(() => {
    const original = Storage.prototype.setItem;
    Storage.prototype.setItem = function (key: string, value: string) {
      if (key === "oz-maps-favorites-v1") throw new DOMException("quota", "QuotaExceededError");
      return original.call(this, key, value);
    };
  });
  await page.goto(`/${EXAMPLE}`);
  await ready(page);
  await pickCity(page, "上海", "上海");
  await press(saveButton(page));
  await expect(page.getByRole("alert").filter({ hasText: "收藏没有保存成功" })).toBeVisible();
  // It is saved for now: the line says so, and the list has it, with the same warning.
  await expect(savedLine(page)).toContainText("已收藏：上海");
  await openList(page);
  await expect(rows(page)).toHaveCount(1);
  await expect(panel(page).getByRole("alert")).toContainText("刷新后会丢失");
  expect(await stored(page)).toBeNull();
  await page.reload();
  await ready(page);
  await openList(page);
  await expect(rows(page)).toHaveCount(0);
});

test("with storage switched off the places work for the visit and the list says they will not last", async ({ page, context }) => {
  await serve(context);
  await page.addInitScript(() => {
    Object.defineProperty(window, "localStorage", {
      get() {
        throw new DOMException("denied", "SecurityError");
      },
    });
  });
  await page.goto(`/${EXAMPLE}`);
  await ready(page);
  // Nothing is said at start: storage that is merely off is not an error until it matters.
  await expect(page.getByRole("alert").filter({ hasText: /收藏|存储/ })).toHaveCount(0);
  await pickCity(page, "tokyo", "东京");
  await press(saveButton(page));
  await expect(savedLine(page)).toContainText("已收藏：东京");
  await openList(page);
  await expect(rows(page)).toHaveCount(1);
  await expect(panel(page).getByRole("alert")).toContainText("存储不可用");
  // The map and the other tools are unaffected.
  await press(page.getByRole("button", { name: "游戏地图" }));
  await ready(page);
  await expect(page.locator(".app")).toHaveAttribute("data-theme", "game");
});

test("an unreadable saved value is reported, kept as a backup and never silently replaced", async ({ page, context }) => {
  await serve(context);
  await page.addInitScript(([key]) => {
    if (!sessionStorage.getItem("seeded")) {
      sessionStorage.setItem("seeded", "1");
      localStorage.setItem(key, "{broken");
    }
  }, [KEY]);
  await page.goto(`/${EXAMPLE}`);
  await ready(page);
  await expect(page.getByRole("alert").filter({ hasText: "收藏无法读取" })).toBeVisible();
  expect(await stored(page)).toBe("{broken");
  expect(await page.evaluate((key) => localStorage.getItem(key), BACKUP_KEY)).toBe("{broken");
  await openList(page);
  await expect(panel(page).getByRole("alert")).toContainText("无法读取");
  await expect(rows(page)).toHaveCount(0);
  // The visitor can go on: a new place is saved, the bad value is replaced, the backup stays.
  await press(page.getByRole("button", { name: "关闭收藏夹" }));
  await pickCity(page, "paris", "巴黎");
  await press(saveButton(page));
  await expect(savedLine(page)).toBeVisible();
  expect((await storedItems(page)).map((item) => item.name)).toEqual(["巴黎"]);
  expect(await page.evaluate((key) => localStorage.getItem(key), BACKUP_KEY)).toBe("{broken");
  await openList(page);
  await expect(panel(page).getByRole("alert")).toHaveCount(0);
});

test("one bad entry among good ones costs only that entry", async ({ page, context }) => {
  await serve(context);
  const good = { id: "a", name: "北京", note: "", group: "", lat: 39.9042, lng: 116.4074, createdAt: 1 };
  await page.addInitScript(
    ([key, value]) => {
      if (!sessionStorage.getItem("seeded")) {
        sessionStorage.setItem("seeded", "1");
        localStorage.setItem(key, value);
      }
    },
    [KEY, JSON.stringify({ version: 1, items: [good, { ...good, id: "b", lat: 999 }] })],
  );
  await page.goto(`/${EXAMPLE}`);
  await ready(page);
  await expect(page.getByRole("alert").filter({ hasText: "1 条已保存的收藏无法读取" })).toBeVisible();
  await openList(page);
  await expect(rows(page)).toHaveCount(1);
  await expect(rows(page).first()).toContainText("北京");
});

test("the list fits the screen in both themes, hides the panels it would cover, and its controls are big enough to touch", async ({ page, context }) => {
  await serve(context);
  await page.goto(`/${EXAMPLE}`);
  await ready(page);
  for (const [query, name] of [
    ["上海", "上海"],
    ["paris", "巴黎"],
    ["tokyo", "东京"],
    ["london", "伦敦"],
    ["sydney", "悉尼"],
    ["beijing", "北京"],
  ]) {
    await pickCity(page, query, name);
    await press(saveButton(page));
  }
  // A long note and name wrap inside the panel instead of overflowing it.
  await openList(page);
  await press(page.getByRole("button", { name: "编辑 北京" }));
  const form = page.getByRole("form", { name: "编辑 北京" });
  const size = await form.getByLabel("名称").evaluate((input) => parseFloat(getComputedStyle(input).fontSize));
  expect(size).toBeGreaterThanOrEqual(16);
  await form.getByLabel("名称").fill("很长很长的名字".repeat(8));
  await form.getByLabel("备注（可留空）").fill("备注".repeat(200));
  await press(form.getByRole("button", { name: "保存" }));

  const viewport = page.viewportSize()!;
  for (const theme of ["标准地图", "游戏地图"]) {
    await press(page.getByRole("button", { name: theme }));
    await ready(page);
    await expect(panel(page)).toBeVisible();
    const box = (await panel(page).boundingBox())!;
    expect(box.x).toBeGreaterThanOrEqual(0);
    expect(box.x + box.width).toBeLessThanOrEqual(viewport.width);
    expect(box.y).toBeGreaterThan(0);
    expect(box.y + box.height).toBeLessThanOrEqual(viewport.height);
    expect(await noOverflow(page)).toBe(true);
    // It stays below the buttons of the right-hand column that it could reach; the one that closes it is the panel's own.
    const toolbar = (await page.locator(".toolbar").boundingBox())!;
    expect(box.y).toBeGreaterThanOrEqual(toolbar.y + toolbar.height);
    // Taller than it is allowed to be, it scrolls inside itself.
    expect(box.height).toBeLessThanOrEqual(Math.min(viewport.height * 0.5, 440) + 1);
  }

  for (const control of [page.getByRole("button", { name: "回到地图：悉尼" }), page.getByRole("button", { name: "编辑 悉尼" }), page.getByRole("button", { name: "删除 悉尼" })]) {
    await control.scrollIntoViewIfNeeded();
    const box = (await control.boundingBox())!;
    expect(box.height).toBeGreaterThanOrEqual(44);
    expect(box.width).toBeGreaterThanOrEqual(44);
  }

  // Closing it brings the picked place back; the map's own buttons were never covered.
  await press(page.getByRole("button", { name: "关闭收藏夹" }));
  await expect(page.getByLabel("所选位置")).toBeVisible();
});

test("the other tools and the list work with the other tools: theme, coordinate jump and Esc", async ({ page, context }) => {
  await serve(context);
  await page.goto(`/${EXAMPLE}`);
  await ready(page);
  await pickCity(page, "上海", "上海");
  await press(saveButton(page));
  await press(page.getByRole("button", { name: "游戏地图" }));
  await ready(page);
  await openList(page);
  await expect(rows(page)).toHaveCount(1);
  // The button toggles the list and keeps its label for assistive technology.
  await expect(listButton(page)).toHaveAttribute("aria-expanded", "true");
  await press(listButton(page));
  await expect(panel(page)).toHaveCount(0);
  await expect(listButton(page)).toHaveAttribute("aria-expanded", "false");
  // The coordinate form's pin is a pin like any other and can be saved too.
  await press(page.getByRole("button", { name: "输入坐标跳转" }));
  await page.getByLabel("纬度, 经度").fill("39.9042, 116.4074");
  await press(page.getByRole("button", { name: "前往" }));
  await press(saveButton(page));
  await expect(savedLine(page)).toContainText("39.90420, 116.40740");
  // Esc closes the list from inside it.
  await openList(page);
  await expect(rows(page)).toHaveCount(2);
  await panel(page).press("Escape");
  await expect(panel(page)).toHaveCount(0);
});
