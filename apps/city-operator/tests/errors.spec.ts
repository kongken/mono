import { execFileSync } from "node:child_process";
import { mkdtempSync, rmSync } from "node:fs";
import { tmpdir } from "node:os";
import path from "node:path";
import { expect, test } from "@playwright/test";
import { serve } from "./serve.ts";
import { cash, ready } from "./support.ts";

const credits = (page: import("@playwright/test").Page) => page.getByLabel("地图署名");

test("without WebGL the page says so, asks no map server, and keeps the credits on screen", async ({ page, context }) => {
  const net = await serve(context);
  await page.addInitScript(() => {
    const original = HTMLCanvasElement.prototype.getContext;
    HTMLCanvasElement.prototype.getContext = function (this: HTMLCanvasElement, type: string, ...rest: unknown[]) {
      if (/webgl/i.test(type)) return null;
      return (original as (...args: unknown[]) => unknown).call(this, type, ...rest) as never;
    } as never;
  });
  await page.goto("/");
  await expect(page.getByRole("alert").filter({ hasText: "WebGL" })).toBeVisible();
  expect(net.style + net.tilejson + net.tiles).toBe(0);
  expect(net.other).toEqual([]);
  await expect(credits(page)).toBeVisible();
  await expect(credits(page).getByRole("link", { name: "OpenFreeMap" })).toBeVisible();
  await expect(credits(page)).toContainText("(ODbL)");
});

test("a style that cannot be fetched is said, with a retry that asks again", async ({ page, context }) => {
  const net = await serve(context, { style: "fail" });
  await page.goto("/");
  await expect(page.getByRole("alert").filter({ hasText: "地图样式加载失败" })).toBeVisible();
  await expect(credits(page)).toBeVisible();
  const asked = net.style;
  expect(asked).toBeGreaterThan(0);
  await page.getByRole("button", { name: "重试" }).click();
  await expect.poll(() => net.style).toBeGreaterThan(asked);
  await expect(page.getByRole("alert").filter({ hasText: "地图样式加载失败" })).toBeVisible();
});

test("a style host that is unreachable is said the same way", async ({ page, context }) => {
  await serve(context, { style: "abort" });
  await page.goto("/");
  await expect(page.getByRole("alert").filter({ hasText: "地图样式加载失败" })).toBeVisible();
  await expect(credits(page)).toBeVisible();
});

test("when every tile fails the page says the tiles are unavailable, offers a retry, and the game still runs", async ({ page, context }) => {
  const net = await serve(context, { tiles: "fail" });
  await page.goto("/");
  await expect(page.getByRole("alert").filter({ hasText: "地图瓦片加载失败" })).toBeVisible();
  expect(net.tiles).toBeGreaterThan(0);
  await expect(credits(page)).toBeVisible();
  // The hexagons are drawn by the game, not by the tiles, so playing goes on.
  await ready(page);
  await page.getByRole("button", { name: "推进下一日" }).click();
  await expect(page.getByTestId("hud-day")).toContainText("第 2 / 30 天");
  await expect(cash(page)).toHaveText("¥100,000");
  await page.getByRole("alert").getByRole("button", { name: "重试" }).click();
});

// The address of the base-map style is a build setting; a value that cannot be used stops the build and names the variable.
test("the build refuses an unusable style address and names the variable", async ({ browserName }, testInfo) => {
  void browserName;
  test.skip(testInfo.project.name !== "desktop", "one build check is enough");
  test.setTimeout(120_000);
  const out = mkdtempSync(path.join(tmpdir(), "city-operator-gate-"));
  try {
    for (const bad of ["liberty", "ftp://tiles.example.test/s", "https://tiles.example.test/s?key=abc", "https://user:pass@tiles.example.test/s"]) {
      let failure = "";
      try {
        execFileSync("npx", ["vite", "build", "--outDir", out, "--emptyOutDir"], { cwd: path.resolve(import.meta.dirname, ".."), env: { ...process.env, VITE_CITY_OPERATOR_STYLE_URL: bad }, stdio: "pipe" });
      } catch (error) {
        failure = String((error as { stderr?: Buffer }).stderr ?? "") + String((error as { stdout?: Buffer }).stdout ?? "");
      }
      expect(failure, `build with ${bad} must fail`).toContain("VITE_CITY_OPERATOR_STYLE_URL");
    }
  } finally {
    rmSync(out, { recursive: true, force: true });
  }
});
