import { expect, test } from "@playwright/test";
import { ATTRIBUTION, box, type Box, expectAttribution, freeNode, isMobile, openReady, overlaps, press, scoreOf, startMatch } from "./helpers.ts";

test("first render: the map, the road network, the HUD and the attribution", async ({ page, context }) => {
  const net = await openReady(page, context);
  // The board is a WebGL map: a canvas with size.
  const canvas = page.locator(".maplibregl-canvas");
  await expect(canvas).toBeVisible();
  expect((await box(canvas)).width).toBeGreaterThan(300);
  await expect(page.getByTestId("clock")).toHaveText("5:00");
  await expect(page.getByTestId("total-player")).toHaveText("0");
  await expect(page.getByTestId("total-ai")).toHaveText("0");
  await expect(page.getByTestId("energy-value")).toHaveText("40");
  // 20 landmarks and the four units, all on the board.
  await expect(page.locator(".poi")).toHaveCount(20);
  await expect(page.locator(".unit")).toHaveCount(4);
  await expect(page.getByTestId("start")).toBeEnabled();
  await expectAttribution(page);
  // The style, its TileJSON and vector tiles came from the example host, and nothing else was asked for.
  expect(net.style).toBeGreaterThan(0);
  expect(net.tilejson).toBeGreaterThan(0);
  expect(net.tiles).toBeGreaterThan(0);
  expect(net.other).toEqual([]);
  // The road network is drawn by the page's own layers on top of the base map.
  const layers = await page.evaluate(() => (window as unknown as { __pulsegrid: { map: { getStyle(): { layers: { id: string }[] } } } }).__pulsegrid.map.getStyle().layers.map((layer) => layer.id));
  for (const id of ["pg-water", "pg-bridge", "pg-edge", "pg-owned", "pg-route", "pg-preview", "pg-jam-fill"]) expect(layers).toContain(id);
  expect(layers.indexOf("pg-edge")).toBeGreaterThan(layers.indexOf("pg-bridge"));
});

test("the camera stays flat and inside the zoom range", async ({ page, context }, info) => {
  await openReady(page, context);
  const state = () =>
    page.evaluate(() => {
      const map = (window as unknown as { __pulsegrid: { map: { getZoom(): number; getBearing(): number; getPitch(): number; setZoom(z: number): void; getMinZoom(): number; getMaxZoom(): number } } }).__pulsegrid.map;
      return { zoom: map.getZoom(), bearing: map.getBearing(), pitch: map.getPitch(), min: map.getMinZoom(), max: map.getMaxZoom() };
    });
  const start = await state();
  expect(start.min).toBe(13.5);
  expect(start.max).toBe(17.5);
  expect(start.zoom).toBeGreaterThanOrEqual(13.5);
  expect(start.bearing).toBe(0);
  expect(start.pitch).toBe(0);
  await page.evaluate(() => (window as unknown as { __pulsegrid: { map: { setZoom(z: number): void } } }).__pulsegrid.map.setZoom(25));
  expect((await state()).zoom).toBeLessThanOrEqual(17.5);
  await page.evaluate(() => (window as unknown as { __pulsegrid: { map: { setZoom(z: number): void } } }).__pulsegrid.map.setZoom(2));
  expect((await state()).zoom).toBeGreaterThanOrEqual(13.5);
  if (!isMobile(info)) {
    // A right-button drag (rotate, tilt) does nothing to the bearing or pitch.
    const map = await box(page.getByTestId("map"));
    await page.mouse.move(map.x + map.width / 2, map.y + map.height / 2);
    await page.mouse.down({ button: "right" });
    await page.mouse.move(map.x + map.width / 2 + 120, map.y + map.height / 2 - 90, { steps: 8 });
    await page.mouse.up({ button: "right" });
    const after = await state();
    expect(after.bearing).toBe(0);
    expect(after.pitch).toBe(0);
  }
});

test("select a unit, send it to a landmark and to a junction, with a route preview", async ({ page, context }, info) => {
  await openReady(page, context);
  await startMatch(page, info);
  await press(page.getByTestId("select-patrol"), info);
  await expect(page.getByTestId("select-patrol")).toHaveAttribute("aria-pressed", "true");
  await expect(page.getByTestId("unit-p-patrol")).toHaveAttribute("data-selected", "true");
  await expect(page.getByTestId("unit-p-courier")).toHaveAttribute("data-selected", "false");
  await expect(page.getByTestId("unit-p-patrol")).toHaveAttribute("data-moving", "false");

  // A landmark marker is a destination.
  await press(page.getByTestId("poi-shop-nanjing-road"), info);
  await expect(page.getByTestId("unit-p-patrol")).toHaveAttribute("data-moving", "true");
  const route = page.getByTestId("route-preview");
  await expect(route).toHaveAttribute("data-mode", "route");
  await expect(route).toContainText("南京路");
  await expect(page.getByTestId("route-eta")).toHaveText(/\d+ 秒|\d+ 分/);
  // The other unit did not move.
  await expect(page.getByTestId("unit-p-courier")).toHaveAttribute("data-moving", "false");

  // Move on the map itself: the nearest junction to the click or tap.
  await press(page.getByTestId("select-courier"), info);
  const node = await freeNode(page);
  const map = await box(page.getByTestId("map"));
  if (isMobile(info)) {
    // A tap a few pixels off the junction still means the junction.
    await page.touchscreen.tap(map.x + node.x + 9, map.y + node.y + 7);
  } else {
    await page.mouse.move(map.x + node.x + 6, map.y + node.y + 4);
    // On desktop, hovering previews the route before the click commits to it.
    await expect(route).toHaveAttribute("data-mode", "preview");
    await expect(page.getByTestId("route-eta")).toHaveText(/\d+ 秒|\d+ 分/);
    await page.mouse.down();
    await page.mouse.up();
  }
  await expect(page.getByTestId("unit-p-courier")).toHaveAttribute("data-moving", "true");
  const destination = await page.evaluate(() => (window as unknown as { __pulsegrid: { game: { state: { units: { id: string; dest: number | null }[] } } } }).__pulsegrid.game.state.units.find((unit) => unit.id === "p-courier")!.dest);
  expect(destination).toBe(node.index);
});

test("holding a landmark scores: capture meter, rate and total rise", async ({ page, context }, info) => {
  await openReady(page, context, "seed=7&speed=8");
  await startMatch(page, info);
  // Both units start on a hub; they take it, and the hub pays.
  await expect(page.getByTestId("poi-hub-peoples-square")).toHaveAttribute("data-owner", "player", { timeout: 30000 });
  await expect(page.getByTestId("poi-hub-nanjing-east")).toHaveAttribute("data-owner", "player");
  await expect(page.getByTestId("poi-hub-yuyuan")).toHaveAttribute("data-owner", "ai");
  await expect.poll(() => scoreOf(page, "player"), { timeout: 30000 }).toBeGreaterThan(0);
  await expect.poll(() => scoreOf(page, "ai")).toBeGreaterThan(0);
  await expect(page.getByTestId("rate-player")).toHaveText(/\+[1-9]\d*\.\d\/秒/);
  const before = await scoreOf(page, "player");
  await expect.poll(() => scoreOf(page, "player")).toBeGreaterThan(before);
  await expect(page.getByTestId("score-player")).toContainText("地标 2");
});

test("skills: boost spends energy and cools down; a skill that cannot be used says why", async ({ page, context }, info) => {
  await openReady(page, context);
  await startMatch(page, info);
  const energy = () => page.evaluate(() => (window as unknown as { __pulsegrid: { game: { state: { energy: { player: number } } } } }).__pulsegrid.game.state.energy.player);
  const boost = page.getByTestId("skill-boost");
  await expect(boost).toHaveAttribute("data-ready", "true");
  const before = await energy();
  await press(boost, info);
  await expect(page.getByTestId("unit-p-courier")).toHaveAttribute("data-boost", "true");
  await expect(boost).toHaveAttribute("data-ready", "false");
  expect(await energy()).toBeLessThan(before - 10);
  await expect(boost).toContainText("秒");
  // A second press during the cooldown is refused with a reason.
  await press(boost, info, true);
  await expect(page.getByTestId("route-preview")).toContainText("冷却中");
  // Jam needs the patrol near a junction and 30 energy: it is there at the start (the patrol stands on a hub).
  await expect.poll(energy, { timeout: 30000 }).toBeGreaterThanOrEqual(30);
  await press(page.getByTestId("skill-jam"), info);
  await expect(page.getByTestId("skill-jam")).toHaveAttribute("data-ready", "false");
  const jams = await page.evaluate(() => (window as unknown as { __pulsegrid: { game: { state: { jams: unknown[] } } } }).__pulsegrid.game.state.jams.length);
  expect(jams).toBe(1);
});

test("pause freezes the clock, restart goes back to the start panel", async ({ page, context }, info) => {
  await openReady(page, context, "seed=7&speed=4");
  await startMatch(page, info);
  await expect(page.getByTestId("clock")).not.toHaveText("5:00");
  await press(page.getByTestId("pause"), info);
  await expect(page.getByTestId("panel-paused")).toBeVisible();
  await expectAttribution(page);
  const frozen = await page.getByTestId("clock").innerText();
  const score = await scoreOf(page, "player");
  await page.waitForTimeout(1500);
  expect(await page.getByTestId("clock").innerText()).toBe(frozen);
  expect(await scoreOf(page, "player")).toBe(score);
  await press(page.getByTestId("resume"), info);
  await expect(page.getByTestId("panel-paused")).toHaveCount(0);
  await expect.poll(() => page.getByTestId("clock").innerText()).not.toBe(frozen);
  await press(page.getByTestId("restart"), info);
  await expect(page.getByTestId("panel-start")).toBeVisible();
  await expect(page.getByTestId("clock")).toHaveText("5:00");
  await expect(page.getByTestId("total-player")).toHaveText("0");
  await expect(page.getByTestId("poi-hub-peoples-square")).toHaveAttribute("data-owner", "neutral");
  // And it plays again.
  await startMatch(page, info);
  await expect(page.getByTestId("poi-hub-peoples-square")).toHaveAttribute("data-owner", "player", { timeout: 30000 });
});

test("the end panel reports both sides and \"再来一局\" starts a new match", async ({ page, context }, info) => {
  await openReady(page, context, "seed=7");
  await startMatch(page, info);
  // Skip ahead to the last second (the match itself is covered by the unit tests and the capture spec).
  await page.evaluate(() => {
    const game = (window as unknown as { __pulsegrid: { game: { advance(s: number): number; state: { time: number } } } }).__pulsegrid.game;
    for (let i = 0; i < 1190 && game.state.time < 299; i++) game.advance(0.25);
  });
  await expect(page.getByTestId("panel-end")).toBeVisible({ timeout: 30000 });
  await expect(page.getByTestId("clock")).toHaveText("0:00");
  const total = await scoreOf(page, "player");
  expect(total).toBeGreaterThan(0);
  await expect(page.getByTestId("end-total-player")).toHaveText(String(total));
  const control = Number(await page.getByTestId("end-control-player").innerText());
  const delivery = Number(await page.getByTestId("end-delivery-player").innerText());
  expect(control + delivery).toBe(total);
  await expect(page.getByTestId("end-headline")).toHaveText(/你赢了|对手获胜|平局/);
  for (const side of ["player", "ai"]) {
    await expect(page.getByTestId(`end-intercepts-${side}`)).toHaveText(/^\d+$/);
    await expect(page.getByTestId(`end-pois-${side}`)).toHaveText(/^\d+$/);
  }
  await expectAttribution(page);
  await press(page.getByTestId("again"), info);
  await expect(page.getByTestId("panel-end")).toHaveCount(0);
  await expect(page.getByTestId("total-player")).toHaveText("0");
  await expect(page.getByTestId("clock")).not.toHaveText("0:00");
  await expect(page.getByTestId("pause")).toBeEnabled();
});

test("nothing overlaps or overflows in any state", async ({ page, context }, info) => {
  await openReady(page, context, "seed=7&speed=8");
  const viewport = page.viewportSize()!;
  const check = async (label: string) => {
    // No page scroll in either direction.
    const scroll = await page.evaluate(() => ({ w: document.documentElement.scrollWidth, h: document.documentElement.scrollHeight }));
    expect(scroll.w, `${label}: horizontal overflow`).toBeLessThanOrEqual(viewport.width);
    expect(scroll.h, `${label}: vertical overflow`).toBeLessThanOrEqual(viewport.height);
    // The three bands (HUD, board, dock) tile the page without overlap.
    const bands = [await box(page.locator(".hud")), await box(page.getByTestId("stage")), await box(page.locator(".dock"))];
    expect(overlaps(bands[0], bands[1]), `${label}: hud over board`).toBe(false);
    expect(overlaps(bands[1], bands[2]), `${label}: board over dock`).toBe(false);
    expect(bands[2].y + bands[2].height).toBeLessThanOrEqual(viewport.height + 1);
    // The attribution never sits under a panel, an order, a toast or a banner.
    const attribution = await box(page.getByTestId("attribution"));
    // (A toast can fade away between listing it and measuring it; one that is gone has nothing to overlap.)
    for (const selector of [".card", ".orders", ".banner", ".toasts li"]) {
      for (const handle of await page.locator(selector).all()) {
        const found = await handle.boundingBox();
        if (found) expect(overlaps(attribution, found), `${label}: attribution under ${selector}`).toBe(false);
      }
    }
    // Orders and news never cover each other, and the panels stay inside the board.
    const stage = bands[1];
    for (const handle of await page.locator(".card").all()) {
      const card = await box(handle);
      expect(card.x).toBeGreaterThanOrEqual(stage.x - 1);
      expect(card.x + card.width).toBeLessThanOrEqual(stage.x + stage.width + 1);
      expect(card.y).toBeGreaterThanOrEqual(stage.y - 1);
      expect(card.y + card.height).toBeLessThanOrEqual(stage.y + stage.height + 1);
    }
    const top = [...(await page.locator(".orders").all()), ...(await page.locator(".banner").all()), ...(await page.locator(".toasts li").all())];
    const boxes = (await Promise.all(top.map((handle) => handle.boundingBox()))).filter((found): found is Box => found !== null);
    boxes.forEach((a, i) => boxes.slice(i + 1).forEach((b) => expect(overlaps(a, b), `${label}: top overlay items overlap`).toBe(false)));
    // Touch targets of the controls are at least 44 px.
    for (const selector of [".dock-button", ".icon-button", ".card button"]) {
      for (const handle of await page.locator(selector).all()) {
        const rect = await box(handle);
        expect(rect.width, `${label}: ${selector} width`).toBeGreaterThanOrEqual(43.5);
        expect(rect.height, `${label}: ${selector} height`).toBeGreaterThanOrEqual(43.5);
      }
    }
  };
  await check("start panel");
  await startMatch(page, info);
  // Let an order and some news appear.
  await expect(page.getByTestId("order").first()).toBeVisible({ timeout: 30000 });
  await check("running");
  await press(page.getByTestId("pause"), info);
  await check("paused");
  await press(page.getByTestId("resume"), info);
  await page.evaluate(() => {
    const game = (window as unknown as { __pulsegrid: { game: { advance(s: number): number; state: { time: number } } } }).__pulsegrid.game;
    for (let i = 0; i < 1190 && game.state.time < 299; i++) game.advance(0.25);
  });
  await expect(page.getByTestId("panel-end")).toBeVisible({ timeout: 30000 });
  await check("end panel");
  expect(ATTRIBUTION.length).toBe(3);
});
