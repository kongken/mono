import assert from "node:assert/strict";
import { readdirSync, readFileSync, statSync } from "node:fs";
import { join } from "node:path";
import { fileURLToPath } from "node:url";
import { test } from "node:test";
import {
  airportReferencePoint,
  anonymousRequest,
  hasMapPosition,
  MAP_INITIAL_ZOOM,
  MAP_KEYBOARD_HELP,
  MAP_MAX_ZOOM,
  MAP_MIN_ZOOM,
  mapAriaLabel,
  mapLocale,
  referencePointNote,
} from "./airport-map.ts";

const HKG = { iataCode: "HKG", icaoCode: "VHHH", name: "Hong Kong International Airport", latitudeDeg: 22.308, longitudeDeg: 113.9185 };

test("the overlay is one GeoJSON point in [longitude, latitude] order", () => {
  const collection = airportReferencePoint(HKG);
  assert.equal(collection.type, "FeatureCollection");
  assert.equal(collection.features.length, 1);
  assert.deepEqual(collection.features[0].geometry, { type: "Point", coordinates: [113.9185, 22.308] });
  assert.deepEqual(collection.features[0].properties, { iata: "HKG", icao: "VHHH", name: "Hong Kong International Airport" });
});

test("southern and western positions keep their signs", () => {
  const point = airportReferencePoint({ ...HKG, latitudeDeg: -34.5592, longitudeDeg: -58.4156 });
  assert.deepEqual(point.features[0].geometry.coordinates, [-58.4156, -34.5592]);
});

test("the zoom limits never imply a terminal-level position", () => {
  assert.ok(MAP_MAX_ZOOM <= 13);
  assert.ok(MAP_MIN_ZOOM < MAP_INITIAL_ZOOM && MAP_INITIAL_ZOOM <= MAP_MAX_ZOOM);
});

test("only a finite, in-range position can be drawn", () => {
  assert.equal(hasMapPosition(HKG), true);
  assert.equal(hasMapPosition({ latitudeDeg: 0, longitudeDeg: 0 }), true);
  assert.equal(hasMapPosition({ latitudeDeg: Number.NaN, longitudeDeg: 1 }), false);
  assert.equal(hasMapPosition({ latitudeDeg: 91, longitudeDeg: 1 }), false);
  assert.equal(hasMapPosition({ latitudeDeg: 1, longitudeDeg: -181 }), false);
  assert.equal(hasMapPosition({ latitudeDeg: 1, longitudeDeg: Number.POSITIVE_INFINITY }), false);
});

test("the map is named, and the note says it is a reference point, not a terminal", () => {
  assert.equal(mapAriaLabel(HKG), "Hong Kong International Airport（HKG）机场参考点地图");
  const note = referencePointNote(HKG);
  assert.match(note, /机场参考点/);
  assert.match(note, /22\.3080° 北纬，113\.9185° 东经/);
  assert.match(note, /不代表航站楼、跑道或登机口/);
  assert.match(note, new RegExp(`${MAP_MAX_ZOOM} 级`));
  assert.match(MAP_KEYBOARD_HELP, /方向键/);
});

test("the map's built-in text is Chinese and the title is the accessible name", () => {
  const locale = mapLocale(HKG);
  assert.equal(locale["Map.Title"], mapAriaLabel(HKG));
  assert.match(locale["CooperativeGesturesHandler.MobileHelpText"]!, /两根手指/);
});

test("every map request is anonymous: credentials are omitted and nothing else is added", () => {
  const request = anonymousRequest("https://tiles.example.test/planet/v1/11/1688/898.pbf");
  assert.deepEqual(request, { url: "https://tiles.example.test/planet/v1/11/1688/898.pbf", credentials: "omit" });
  assert.deepEqual(Object.keys(request).sort(), ["credentials", "url"]);
});

// The look comes from the token file alone (DESIGN.md, src/styles/tokens.css): a component that wrote a colour of
// its own would drift from the tokens and from the dark scheme.
test("no component writes a colour value of its own", () => {
  const root = fileURLToPath(new URL("../components", import.meta.url));
  const files: string[] = [];
  const walk = (dir: string) => {
    for (const name of readdirSync(dir)) {
      const path = join(dir, name);
      if (statSync(path).isDirectory()) walk(path);
      else if (/\.(tsx?|css)$/.test(name)) files.push(path);
    }
  };
  walk(root);
  assert.ok(files.length > 5);
  const literal = /#[0-9a-fA-F]{3,8}\b|\b(?:rgb|rgba|hsl|hsla|oklch|oklab|lab|lch|hwb|color)\(/;
  for (const file of files) {
    for (const [index, line] of readFileSync(file, "utf8").split("\n").entries()) {
      // `color-mix(` and `var(--pm-…)` are token plumbing, not values.
      assert.ok(!literal.test(line.replace(/color-mix\(/g, "")), `${file}:${index + 1} writes a colour value: ${line.trim()}`);
    }
  }
});
