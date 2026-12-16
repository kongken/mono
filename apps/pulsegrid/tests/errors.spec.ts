import { expect, test } from "@playwright/test";
import { expectAttribution, open, openReady, startMatch } from "./helpers.ts";
import { serve } from "./serve.ts";

test("no WebGL 2: a panel says so, the attribution stays, and no map server is asked", async ({ page, context }) => {
  await context.addInitScript(() => {
    const original = HTMLCanvasElement.prototype.getContext;
    HTMLCanvasElement.prototype.getContext = function (this: HTMLCanvasElement, kind: string, ...rest: unknown[]) {
      if (kind === "webgl2" || kind === "webgl" || kind === "experimental-webgl") return null;
      return (original as (...args: unknown[]) => unknown).call(this, kind, ...rest);
    } as typeof original;
  });
  const net = await open(page, context, "seed=7");
  await expect(page.getByTestId("panel-problem")).toBeVisible();
  await expect(page.getByTestId("problem-text")).toContainText("WebGL 2");
  await expect(page.getByTestId("problem-text")).toHaveAttribute("data-kind", "webgl");
  await expect(page.getByTestId("retry")).toHaveCount(0);
  await expect(page.locator(".maplibregl-canvas")).toHaveCount(0);
  await expect(page.getByTestId("start")).toHaveCount(0);
  await expectAttribution(page);
  expect(net.style + net.tilejson + net.tiles).toBe(0);
});

test("an invalid style address is named on the page and nothing is requested", async ({ page, context }, info) => {
  const badURL = String((info.config.metadata as { badURL: string }).badURL);
  const net = await serve(context);
  await page.goto(`${badURL}/?seed=7`);
  await expect(page.getByTestId("panel-problem")).toBeVisible();
  const text = page.getByTestId("problem-text");
  await expect(text).toHaveAttribute("data-kind", "config");
  await expect(text).toContainText("VITE_PULSEGRID_STYLE_URL");
  await expect(text).toContainText("地图样式地址配置无效");
  await expect(page.getByTestId("retry")).toHaveCount(0);
  await expect(page.locator(".maplibregl-canvas")).toHaveCount(0);
  await expectAttribution(page);
  expect(net.style + net.tilejson + net.tiles).toBe(0);
});

test("a style that cannot be loaded is a clear problem with a way to retry", async ({ page, context }) => {
  const net = await open(page, context, "seed=7", { style: "fail" });
  await expect(page.getByTestId("panel-problem")).toBeVisible();
  await expect(page.getByTestId("problem-text")).toHaveAttribute("data-kind", "style");
  await expect(page.getByTestId("problem-text")).toContainText("地图样式加载失败");
  await expect(page.getByTestId("retry")).toBeVisible();
  await expectAttribution(page);
  expect(net.style).toBeGreaterThan(0);
  // Retrying asks again.
  const asked = net.style;
  await page.getByTestId("retry").click();
  await expect.poll(() => net.style).toBeGreaterThan(asked);
  await expect(page.getByTestId("panel-problem")).toBeVisible();
});

test("tiles that all fail leave a warning and a playable board", async ({ page, context }, info) => {
  const net = await open(page, context, "seed=7&speed=8", { tiles: "fail" });
  await expect(page.getByTestId("warning")).toContainText("瓦片加载失败");
  await expect(page.getByTestId("panel-problem")).toHaveCount(0);
  await expect(page.getByTestId("map")).toHaveAttribute("data-ready", "true");
  await expectAttribution(page);
  await startMatch(page, info);
  await expect(page.getByTestId("poi-hub-peoples-square")).toHaveAttribute("data-owner", "player", { timeout: 30000 });
  expect(net.tiles).toBeGreaterThan(0);
  expect(net.other).toEqual([]);
});

test("Start waits for the map", async ({ page, context }) => {
  await openReady(page, context);
  await expect(page.getByTestId("start")).toBeEnabled();
});
