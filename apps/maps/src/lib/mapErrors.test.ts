import assert from "node:assert/strict";
import test from "node:test";
import { classifyMapError } from "./mapErrors.ts";

const url = "https://tiles.example.test/styles/liberty";
const state = (patch: Partial<Parameters<typeof classifyMapError>[1]> = {}) => ({ styleReady: true, theme: "standard" as const, styleUrl: url, ...patch });
const ajax = (target: string) => ({ status: 503, url: target });

test("a style that fails before it is ready is a style failure", () => {
  assert.equal(classifyMapError(ajax(url), state({ styleReady: false })), "style");
  assert.equal(classifyMapError(new Error("invalid style"), state({ styleReady: false })), "style");
  assert.equal(classifyMapError(ajax(url), state({ styleReady: false, theme: "game" })), "ignore");
});

test("a font or icon that fails after the style loaded is a resource failure", () => {
  assert.equal(classifyMapError(ajax("https://tiles.example.test/fonts/x/0-255.pbf"), state()), "resource");
  assert.equal(classifyMapError(ajax("https://tiles.example.test/fonts/x/0-255.pbf"), state({ theme: "game" })), "resource");
});

test("a late failure of the standard style is ignored while the game theme is drawn", () => {
  assert.equal(classifyMapError(ajax(url), state({ theme: "game" })), "ignore");
});

test("a diagnostic that is not a failed request is not a resource failure once the style loaded", () => {
  assert.equal(classifyMapError(new Error('Source layer "place" does not exist on source "openmaptiles"'), state({ theme: "game" })), "ignore");
  assert.equal(classifyMapError(undefined, state()), "ignore");
});
