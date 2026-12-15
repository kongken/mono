import { expect, test, type Locator, type Page } from "@playwright/test";
import { serve } from "./serve.ts";

// The look of the chrome (DESIGN.md, Lime Runway): colours, one pine card, capsules, touch size, focus, contrast and
// the way the cards stack. The map under them is the other specs' business.

const EXAMPLE = "#map=3.53/26.35/119.96";
const PINE = "rgb(14, 59, 46)";
const LIME = "rgb(198, 242, 106)";
const WHITE = "rgb(255, 255, 255)";

const ready = async (page: Page) => {
  await expect(page.locator(".maplibregl-canvas")).toBeVisible();
  await expect(page.getByText("地图加载中…")).toHaveCount(0);
};
const style = (locator: Locator, property: string) => locator.evaluate((element, name) => getComputedStyle(element).getPropertyValue(name), property);

type Rgba = [number, number, number, number];
const parse = (css: string): Rgba => {
  const numbers = css.match(/[\d.]+/g)!.map(Number);
  return [numbers[0], numbers[1], numbers[2], numbers[3] ?? 1];
};
const over = (top: Rgba, bottom: Rgba): Rgba => {
  const alpha = top[3] + bottom[3] * (1 - top[3]);
  return [0, 1, 2].map((i) => (top[i] * top[3] + bottom[i] * bottom[3] * (1 - top[3])) / alpha).concat(alpha) as Rgba;
};
const luminance = ([r, g, b]: Rgba) => {
  const [lr, lg, lb] = [r, g, b].map((value) => {
    const channel = value / 255;
    return channel <= 0.03928 ? channel / 12.92 : ((channel + 0.055) / 1.055) ** 2.4;
  });
  return 0.2126 * lr + 0.7152 * lg + 0.0722 * lb;
};
const ratio = (a: Rgba, b: Rgba) => {
  const [hi, lo] = [luminance(a), luminance(b)].sort((x, y) => y - x);
  return (hi + 0.05) / (lo + 0.05);
};
/** The contrast of an element's text on its own fill, composited over a known backdrop when the fill is translucent. */
async function contrastOf(text: Locator, fill: Locator = text, backdrop: Rgba = [255, 255, 255, 1]) {
  const color = parse(await style(text, "color"));
  const background = parse(await style(fill, "background-color"));
  const solid = over(background, backdrop);
  return ratio(over(color, solid), solid);
}

const overlap = (a: { x: number; y: number; width: number; height: number }, b: { x: number; y: number; width: number; height: number }) =>
  a.x < b.x + b.width && b.x < a.x + a.width && a.y < b.y + b.height && b.y < a.y + a.height;

test("the chrome wears Lime Runway: sage canvas, white capsules, a pine pill with a lime label", async ({ page, context }) => {
  await serve(context);
  await page.goto(`/${EXAMPLE}`);
  await ready(page);
  expect(await style(page.locator("body"), "background-color")).toBe("rgb(238, 240, 234)");
  const toolbar = page.locator(".toolbar");
  expect(await style(toolbar, "background-color")).toBe(WHITE);
  expect(await style(toolbar, "border-radius")).toBe("9999px");
  // A visitor with no saved choice opens the standard map.
  const selected = page.getByRole("button", { name: "标准地图" });
  expect(await style(selected, "background-color")).toBe(PINE);
  expect(await style(selected, "color")).toBe(LIME);
  expect(await style(selected, "border-radius")).toBe("9999px");
  const share = page.getByRole("button", { name: "分享当前视角" });
  expect(await style(share, "background-color")).toBe(WHITE);
  expect(await style(share, "border-radius")).toBe("9999px");
  // "Current position" is the labelled primary action: a pine capsule with a lime label.
  const locate = page.getByRole("button", { name: /当前位置/ });
  expect(await style(locate, "background-color")).toBe(PINE);
  expect(await style(locate, "color")).toBe(LIME);
  expect(await style(locate, "border-radius")).toBe("9999px");
  // The chrome is the same in both map themes.
  await page.getByRole("button", { name: "游戏地图" }).click();
  await ready(page);
  expect(await style(page.getByRole("button", { name: "游戏地图" }), "background-color")).toBe(PINE);
  expect(await style(toolbar, "background-color")).toBe(WHITE);
});

test("the picked point is the one pine card, and the share card beside it stays white", async ({ page, context }) => {
  await serve(context);
  await page.goto(`/${EXAMPLE}`);
  await ready(page);
  const box = (await page.locator(".map").boundingBox())!;
  await page.mouse.click(box.x + box.width / 2, box.y + box.height / 2);
  await page.getByRole("button", { name: "分享当前视角" }).click();
  const picked = page.getByLabel("所选位置");
  const share = page.getByLabel("分享视角");
  await expect(share).toBeVisible();
  expect(await style(picked, "background-color")).toBe(PINE);
  expect(await style(share, "background-color")).toBe(WHITE);
  const cards = await page.locator(".panel, .message, .overlay-card").evaluateAll((elements) =>
    elements.filter((element) => getComputedStyle(element).backgroundColor === "rgb(14, 59, 46)").length,
  );
  expect(cards).toBe(1);
  // Cards have no border; the primary button is a 56pt capsule, lime in the pine card and pine on white.
  expect(await style(picked, "border-top-width")).toBe("0px");
  const copy = picked.getByRole("button", { name: "复制坐标" });
  expect(await style(copy, "background-color")).toBe(LIME);
  expect(await style(copy, "color")).toBe(PINE);
  expect((await copy.boundingBox())!.height).toBeGreaterThanOrEqual(56);
  const again = share.getByRole("button", { name: "再次复制" });
  expect(await style(again, "background-color")).toBe(PINE);
  expect(await style(again, "color")).toBe(LIME);
  // Amounts are set in rounded numerals with tabular digits, the tail of each coordinate dimmed.
  const coords = page.getByTestId("picked-coords");
  expect(await style(coords, "font-variant-numeric")).toContain("tabular-nums");
  expect(await coords.locator(".dim").count()).toBe(2);
});

test("every control is at least 44 points and shows a keyboard focus ring", async ({ page, context }) => {
  await serve(context);
  await page.goto(`/${EXAMPLE}`);
  await ready(page);
  const box = (await page.locator(".map").boundingBox())!;
  await page.mouse.click(box.x + box.width / 2, box.y + box.height / 2);
  await page.getByRole("button", { name: "分享当前视角" }).click();
  const buttons = page.locator(".toolbar button, .controls button, .panel button");
  const count = await buttons.count();
  expect(count).toBeGreaterThanOrEqual(8);
  for (let index = 0; index < count; index++) {
    const size = (await buttons.nth(index).boundingBox())!;
    expect(size.width, await buttons.nth(index).innerText()).toBeGreaterThanOrEqual(44);
    expect(size.height).toBeGreaterThanOrEqual(44);
  }
  // Tabbing reaches the first control with a visible 3px ring.
  await page.evaluate(() => (document.activeElement as HTMLElement | null)?.blur());
  await page.keyboard.press("Tab");
  const focused = page.locator(":focus-visible");
  await expect(focused).toHaveCount(1);
  expect(await style(focused, "outline-style")).toBe("solid");
  expect(await style(focused, "outline-width")).toBe("3px");
  // Inside the pine card the ring is lime, which stays visible on pine.
  await page.getByRole("button", { name: "关闭坐标" }).focus();
  expect(await style(page.getByRole("button", { name: "关闭坐标" }), "outline-color")).toBe(LIME);
});

test("text on every surface clears WCAG AA", async ({ page, context }) => {
  await serve(context);
  await context.grantPermissions(["clipboard-read", "clipboard-write"]);
  await page.goto(`/${EXAMPLE}`);
  await ready(page);
  const box = (await page.locator(".map").boundingBox())!;
  await page.mouse.click(box.x + box.width / 2, box.y + box.height / 2);
  await page.getByRole("button", { name: "分享当前视角" }).click();
  await expect(page.getByText("链接已复制")).toBeVisible();
  const pine: Rgba = [14, 59, 46, 1];
  const picked = page.getByLabel("所选位置");
  const share = page.getByLabel("分享视角");
  const checks: [string, number][] = [
    ["selected theme", await contrastOf(page.getByRole("button", { name: "标准地图" }))],
    ["other theme", await contrastOf(page.getByRole("button", { name: "游戏地图" }))],
    ["current position", await contrastOf(page.getByRole("button", { name: /当前位置/ }))],
    ["brand", await contrastOf(page.locator(".brand"), page.locator(".toolbar"))],
    ["coordinates", await contrastOf(page.getByTestId("picked-coords"), picked)],
    ["hint on pine", await contrastOf(picked.locator(".hint"), picked, pine)],
    ["status pill", await contrastOf(picked.locator(".status-pill"), picked)],
    ["lime button", await contrastOf(picked.getByRole("button", { name: "复制坐标" }))],
    ["pine button", await contrastOf(share.getByRole("button", { name: "再次复制" }))],
    ["share title", await contrastOf(share.locator("strong"), share)],
    ["share link", await contrastOf(share.getByLabel("分享链接"))],
    ["verdict", await contrastOf(share.locator(".verdict"))],
    ["credits", await contrastOf(page.getByLabel("地图署名"))],
    ["credit link", await contrastOf(page.getByLabel("地图署名").getByRole("link").first(), page.getByLabel("地图署名"))],
  ];
  for (const [name, value] of checks) expect(value, name).toBeGreaterThanOrEqual(4.5);
  // The dimmed tail of a coordinate is large text and needs 3:1.
  const dim = parse(await style(page.getByTestId("picked-coords").locator(".dim").first(), "color"));
  expect(ratio(over(dim, pine), pine)).toBeGreaterThanOrEqual(3);
});

test("trouble is peach, never red, and every message has its own pine action", async ({ page, context }) => {
  await serve(context, { tiles: "fail" });
  await page.goto(`/${EXAMPLE}`);
  const warning = page.getByRole("alert").filter({ hasText: "地图瓦片加载失败" });
  await expect(warning).toBeVisible();
  expect(await style(warning, "background-color")).toBe("rgb(255, 228, 212)");
  expect(await style(warning, "color")).toBe("rgb(138, 58, 16)");
  expect(await contrastOf(warning)).toBeGreaterThanOrEqual(4.5);
  const retry = warning.getByRole("button", { name: "重试" });
  expect(await style(retry, "background-color")).toBe(PINE);
  expect(await contrastOf(retry)).toBeGreaterThanOrEqual(4.5);
  // No element of the chrome is red.
  const red = await page.locator(".app *:not(.maplibregl-canvas)").evaluateAll((elements) =>
    elements.filter((element) => {
      const style = getComputedStyle(element);
      return [style.color, style.backgroundColor, style.borderTopColor].some((value) => {
        const [r, g, b, a = 1] = (value.match(/[\d.]+/g) ?? []).map(Number);
        return a > 0 && r > 180 && g < 90 && b < 90;
      });
    }).length,
  );
  expect(red).toBe(0);
});

test("a failing style is one white card on the canvas, and the theme switch stays reachable", async ({ page, context }) => {
  await serve(context, { style: "fail" });
  await page.goto(`/${EXAMPLE}`);
  const alert = page.getByRole("alert").filter({ hasText: "地图样式加载失败" });
  await expect(alert).toBeVisible();
  const card = alert.locator(".overlay-card");
  expect(await style(card, "background-color")).toBe(WHITE);
  expect(await style(card, "border-top-width")).toBe("0px");
  await expect(page.getByRole("button", { name: "游戏地图" })).toBeVisible();
  await expect(page.getByLabel("地图署名")).toBeVisible();
  // The overlay does not dim or cover the credits.
  expect(await page.getByLabel("地图署名").evaluate((element) => {
    const box = element.getBoundingClientRect();
    return element.contains(document.elementFromPoint(box.x + 12, box.y + box.height / 2));
  })).toBe(true);
  const retry = (await alert.getByRole("button", { name: "重试" }).boundingBox())!;
  const toolbar = (await page.locator(".toolbar").boundingBox())!;
  expect(overlap(retry, toolbar)).toBe(false);
});

test("nothing covers the credits or the map controls, with every panel and message open", async ({ page, context }) => {
  await serve(context, { tiles: "fail" });
  await context.grantPermissions(["clipboard-read", "clipboard-write"]);
  await page.goto(`/${EXAMPLE}`);
  await expect(page.getByRole("alert").filter({ hasText: "地图瓦片加载失败" })).toBeVisible();
  const box = (await page.locator(".map").boundingBox())!;
  await page.mouse.click(box.x + box.width / 2, box.y + box.height / 2);
  await page.getByRole("button", { name: "分享当前视角" }).click();
  await expect(page.getByLabel("分享视角")).toBeVisible();
  const rect = async (locator: Locator) => (await locator.boundingBox())!;
  const credits = await rect(page.getByLabel("地图署名"));
  const toolbar = await rect(page.locator(".toolbar"));
  const controls = await rect(page.locator(".controls"));
  const picked = await rect(page.getByLabel("所选位置"));
  const share = await rect(page.getByLabel("分享视角"));
  const message = await rect(page.getByRole("alert").filter({ hasText: "地图瓦片加载失败" }));
  expect(overlap(toolbar, controls)).toBe(false);
  expect(overlap(message, controls)).toBe(false);
  expect(overlap(message, toolbar)).toBe(false);
  for (const card of [picked, share]) {
    expect(overlap(card, credits)).toBe(false);
    expect(overlap(card, controls)).toBe(false);
    expect(overlap(card, toolbar)).toBe(false);
  }
  expect(overlap(picked, share)).toBe(false);
  expect(overlap(message, picked)).toBe(false);
  expect(await page.evaluate(() => document.documentElement.scrollWidth <= window.innerWidth)).toBe(true);
});

test("the coordinate form, the picked point and the share link fit together, with the longest reason showing", async ({ page, context }) => {
  await serve(context);
  await context.grantPermissions(["clipboard-read", "clipboard-write"]);
  await page.goto(`/${EXAMPLE}`);
  await ready(page);
  const box = (await page.locator(".map").boundingBox())!;
  await page.mouse.click(box.x + box.width / 2, box.y + box.height / 2);
  await page.getByRole("button", { name: "分享当前视角" }).click();
  await page.getByRole("button", { name: "输入坐标跳转" }).click();
  await page.getByLabel("纬度, 经度").fill("119.296494,26.074508");
  await page.getByLabel("纬度, 经度").press("Enter");
  const form = page.getByRole("form", { name: "坐标跳转" });
  await expect(form.getByRole("alert")).toBeVisible();
  const rect = async (locator: Locator) => (await locator.boundingBox())!;
  const others = [await rect(page.locator(".controls")), await rect(page.getByLabel("所选位置")), await rect(page.getByLabel("分享视角")), await rect(page.getByLabel("地图署名"))];
  const mine = await rect(form);
  for (const other of others) expect(overlap(mine, other)).toBe(false);
  // The reason is the peach tile of the card, not a red line.
  expect(await style(form.getByRole("alert"), "background-color")).toBe("rgb(255, 228, 212)");
  expect(await contrastOf(form.getByRole("alert"))).toBeGreaterThanOrEqual(4.5);
});
