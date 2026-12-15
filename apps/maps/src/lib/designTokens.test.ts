import assert from "node:assert/strict";
import { readFileSync } from "node:fs";
import { test } from "node:test";

/** The design card is the root DESIGN.md; the stylesheet's variables must keep saying what it says. */
const card = readFileSync(new URL("../../../../DESIGN.md", import.meta.url), "utf8");
const css = readFileSync(new URL("../index.css", import.meta.url), "utf8");
/** Every stylesheet of the app: the form for coordinates has its own. */
const allCss = [css, readFileSync(new URL("../CoordinateForm.css", import.meta.url), "utf8")];

const front = /^---\n([\s\S]*?)\n---\n/.exec(card)?.[1] ?? "";
const block = (name: string, indent: number): string => {
  const lines = front.split("\n");
  const start = lines.findIndex((line) => line === `${" ".repeat(indent)}${name}:`);
  if (start < 0) return "";
  const out: string[] = [];
  for (const line of lines.slice(start + 1)) {
    if (line.length - line.trimStart().length <= indent && line.trim() !== "") break;
    out.push(line);
  }
  return out.join("\n");
};
const cssVar = (name: string) => new RegExp(`--${name}:\\s*([^;]+);`).exec(css)?.[1]?.trim();

test("DESIGN.md is the Lime Runway card with its front matter", () => {
  assert.match(card, /^---\nversion: alpha\nname: Lime Runway\n/);
  assert.match(card, /# Design System: Lime Runway \(iOS\)/);
  assert.ok(front.includes("colors:") && front.includes("typography:") && front.includes("rounded:") && front.includes("spacing:"));
});

test("the light palette in index.css is the card's light palette", () => {
  const light = block("light", 2);
  const palette = [...light.matchAll(/^\s+([a-z-]+): "(#[0-9A-Fa-f]{6})"/gm)].map((match) => [match[1], match[2].toLowerCase()] as const);
  // The names the chrome uses; the rest of the card's palette is content colour for other products.
  const used = ["canvas", "surface", "well", "hairline", "pine", "pine-soft", "lime", "lime-soft", "lime-ink", "peach", "peach-soft", "peach-ink", "ink", "secondary", "tertiary"];
  for (const name of used) {
    const expected = palette.find(([key]) => key === name)?.[1];
    assert.ok(expected, `${name} is in the card`);
    assert.equal(cssVar(name)?.toLowerCase(), expected, `--${name}`);
  }
});

test("radii and spacing follow the card", () => {
  const rounded = block("rounded", 0);
  const spacing = block("spacing", 0);
  const px = (text: string, key: string) => new RegExp(`^\\s+${key}: (\\d+)px`, "m").exec(text)?.[1];
  assert.equal(cssVar("radius-glyph"), `${px(rounded, "glyph-tile")}px`);
  assert.equal(cssVar("radius-tile"), `${px(rounded, "tile")}px`);
  assert.equal(cssVar("radius-card"), `${px(rounded, "card")}px`);
  assert.equal(cssVar("card-padding"), `${px(spacing, "card-padding")}px`);
  assert.equal(cssVar("gap"), `${px(spacing, "card-gap")}px`);
  assert.equal(cssVar("button-height"), `${px(spacing, "button-height")}px`);
});

test("the stylesheet fetches no font and uses no red", () => {
  for (const sheet of allCss) {
    const code = sheet.replace(/\/\*[\s\S]*?\*\//g, "");
    assert.doesNotMatch(code, /@font-face|@import|url\(/);
    assert.doesNotMatch(code, /\bred\b|#f00\b|#ff0000|#b42318/i);
    // The old per-theme variables are gone: every colour comes from the Lime Runway variables.
    assert.doesNotMatch(code, /var\(--(panel|panel-text|panel-border|panel-radius|panel-shadow|accent|accent-text|pressed|warn)\)/);
  }
});
