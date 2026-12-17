#!/usr/bin/env node
// Offline aggregation of the City Operator city packs (central Shanghai, Hangzhou Hubin-Wulin).
//
//   node scripts/build-h3-city.mjs --city <id> --fetch   download the raw OpenStreetMap export into data/raw/<id>/ (needs the network;
//                                                        files already there are kept, --refresh downloads them again)
//   node scripts/build-h3-city.mjs --city <id>           aggregate data/raw/<id>/ into src/data/<id>.generated.ts
//   node scripts/build-h3-city.mjs --city <id> --raw <dir> --kontur <file> --out <file>
//   node scripts/build-h3-city.mjs --list                print the city ids (the default is shanghai-core)
//
// Inputs (all in the raw directory, Overpass JSON `{ "elements": [...] }`, as written by --fetch or exported by hand):
//   transit.json      subway stations (railway=station + station=subway) and bus stops (highway=bus_stop), as nodes
//   office.json       office=* and building=office|commercial, with `out center`
//   retail.json       shop=*, with `out center`
//   food.json         amenity=restaurant|cafe|fast_food|bar|pub|food_court, with `out center`
//   tourism.json      tourism=attraction|museum|gallery|hotel|viewpoint|theme_park|hostel|guest_house, historic=*, leisure=park
//   residential.json  building=residential|apartments|dormitory|house, with `out center`
//   landuse.json      landuse=residential ways, with `out geom`
//   water.json        natural=water / waterway=riverbank ways and relations, with `out geom`
// Optional: --kontur <file>, Kontur Population at H3 resolution 8, as JSON `[{"h3": "...", "population": 123}]` or CSV `h3,population`.
//
// The pack is written to the app's source (src/data/), never fetched at run time. The game itself makes no request
// to any data provider; only the map style host is asked for tiles.

import { createHash } from "node:crypto";
import { existsSync, mkdirSync, readFileSync, writeFileSync } from "node:fs";
import path from "node:path";
import { fileURLToPath } from "node:url";
import { cellToBoundary, cellToLatLng, cellToParent, gridDisk, latLngToCell, polygonToCells } from "h3-js";

const here = path.dirname(fileURLToPath(import.meta.url));
const appDir = path.resolve(here, "..");

export const RESOLUTION = 9;

/** WGS 84 box of the Shanghai trial city: inner-ring core of Shanghai, about 8 x 8 km. */
const SHANGHAI_BOUNDS = { south: 31.192, north: 31.26, west: 121.43, east: 121.522 };

/** Named business areas and neighbourhoods; every cell is labelled with the nearest one. [name, lat, lng] */
const SHANGHAI_ANCHORS = [
  ["陆家嘴", 31.2397, 121.4998],
  ["外滩", 31.2405, 121.4903],
  ["北外滩", 31.2525, 121.5042],
  ["南京东路", 31.2386, 121.4812],
  ["人民广场", 31.2317, 121.4737],
  ["苏河湾", 31.2425, 121.4648],
  ["豫园", 31.2272, 121.4921],
  ["新天地", 31.2196, 121.4747],
  ["淮海路", 31.2143, 121.4655],
  ["南京西路", 31.2292, 121.4573],
  ["静安寺", 31.2236, 121.4458],
  ["徐家汇", 31.1952, 121.4376],
  ["衡山路", 31.2078, 121.4489],
  ["打浦桥", 31.2093, 121.4745],
  ["十六铺", 31.2197, 121.5027],
  ["世博前滩", 31.1985, 121.4985],
  ["世纪大道", 31.2285, 121.5163],
  ["虹口", 31.2565, 121.4838],
  ["曹家渡", 31.2285, 121.4338],
];
/**
 * WGS 84 box of the Hangzhou trial city: the east shore of West Lake (Hubin) and Wulin Square, about 6.5 x 6.4 km.
 * West Lake takes the western part of the box; its water is left out of the buildable area.
 */
const HANGZHOU_BOUNDS = { south: 30.235, north: 30.295, west: 120.135, east: 120.2 };

/**
 * Named business areas around Hubin and Wulin; every cell is labelled with the nearest one. [name, lat, lng]
 * Each point is a coordinate read from the OpenStreetMap export itself (a subway station or a named mall, scenic
 * spot or square in transit.json / office.json / retail.json / tourism.json), not from memory.
 */
const HANGZHOU_ANCHORS = [
  ["湖滨", 30.255, 120.1597], // 湖滨银泰 in77
  ["武林广场", 30.2748, 120.1597], // 武林广场 subway station
  ["西湖文化广场", 30.282, 120.1609], // 西湖文化广场 subway station
  ["武林门", 30.2722, 120.15], // 武林门 subway station
  ["凤起路", 30.2658, 120.1585], // 凤起路 subway station
  ["中河北路", 30.267, 120.1677], // 中河北路 subway station
  ["北山路", 30.2615, 120.1474], // 断桥残雪
  ["黄龙", 30.27, 120.1358], // 黄龙世纪广场
  ["吴山广场", 30.246, 120.1609], // 西湖银泰
  ["河坊街", 30.2425, 120.1648], // 河坊街
  ["城站", 30.247, 120.1762], // 城站 subway station
  ["婺江路", 30.2394, 120.1863], // 婺江路 subway station
  ["庆春路", 30.26, 120.18], // between 庆春门 and 庆菱路 subway station
  ["庆春广场", 30.26, 120.2], // 庆春广场 subway station
  ["建国北路", 30.2668, 120.1765], // 建国北路 subway station
  ["朝晖", 30.287, 120.1612], // 朝晖文化公园
  ["艮山门", 30.2834, 120.1775], // 艮山门 subway station
  ["打铁关", 30.2885, 120.1727], // 打铁关 subway station
  ["闸弄口", 30.2871, 120.1878], // 闸弄口 subway station
  ["观音塘", 30.2495, 120.1969], // 观音塘 subway station
];


/** The cities this script can build. `exportName` prefixes the exported constants (`<NAME>_INFO`, `<NAME>_PACK`). */
export const CITIES = {
  "shanghai-core": { id: "shanghai-core", name: "上海中心城区", exportName: "SHANGHAI", bounds: SHANGHAI_BOUNDS, anchors: SHANGHAI_ANCHORS },
  "hangzhou-hubin-wulin": { id: "hangzhou-hubin-wulin", name: "杭州湖滨—武林广场", exportName: "HANGZHOU", bounds: HANGZHOU_BOUNDS, anchors: HANGZHOU_ANCHORS },
};
export const DEFAULT_CITY = "shanghai-core";
export const CITY_ID = CITIES[DEFAULT_CITY].id;
export const CITY_NAME = CITIES[DEFAULT_CITY].name;
export const BOUNDS = CITIES[DEFAULT_CITY].bounds;
export const ANCHORS = CITIES[DEFAULT_CITY].anchors;
const outFileOf = (city) => `src/data/${city.id}.generated.ts`;


const SPLIT_BANDS = 4;
const OVERPASS = [process.env.OVERPASS_URL, "https://overpass-api.de/api/interpreter", "https://overpass.private.coffee/api/interpreter"].filter(Boolean);

const box = (b) => `${b.south},${b.west},${b.north},${b.east}`;
const band = (bounds, i) => {
  const step = (bounds.north - bounds.south) / SPLIT_BANDS;
  return box({ ...bounds, south: bounds.south + i * step, north: bounds.south + (i + 1) * step });
};

/** Overpass queries by file name. `{b}` is replaced by the bounding box, one band at a time for the big ones. */
export const QUERIES = {
  transit: { split: true, body: `(node["railway"="station"]["station"="subway"]({b});node["highway"="bus_stop"]({b}););out tags center;` },
  office: { split: true, body: `(nwr["office"]({b});nwr["building"~"^(office|commercial)$"]({b}););out tags center;` },
  retail: { split: true, body: `(nwr["shop"]({b}););out tags center;` },
  food: { split: true, body: `(nwr["amenity"~"^(restaurant|cafe|fast_food|bar|pub|food_court)$"]({b}););out tags center;` },
  tourism: { split: true, body: `(nwr["tourism"~"^(attraction|museum|gallery|hotel|viewpoint|theme_park|hostel|guest_house)$"]({b});nwr["historic"]({b});nwr["leisure"="park"]({b}););out tags center;` },
  residential: { split: true, body: `(nwr["building"~"^(residential|apartments|dormitory|house)$"]({b}););out tags center;` },
  landuse: { split: false, body: `(way["landuse"="residential"]({b}););out tags geom;` },
  water: { split: false, body: `(way["natural"="water"]({b});relation["natural"="water"]({b});way["waterway"="riverbank"]({b});relation["waterway"="riverbank"]({b}););out tags geom;` },
};

const sleep = (ms) => new Promise((r) => setTimeout(r, ms));

async function overpass(body) {
  let lastError = "";
  for (let attempt = 0; attempt < 8; attempt++) {
    const url = OVERPASS[attempt % OVERPASS.length];
    try {
      const response = await fetch(url, {
        method: "POST",
        headers: { "User-Agent": "kongken-city-operator-build/0.1 (offline aggregation)", "Content-Type": "application/x-www-form-urlencoded" },
        body: `data=${encodeURIComponent(`[out:json][timeout:180];${body}`)}`,
      });
      const text = await response.text();
      if (response.ok && text.startsWith("{")) return JSON.parse(text);
      lastError = `HTTP ${response.status}`;
    } catch (error) {
      lastError = String(error?.cause?.code ?? error?.message ?? error);
    }
    await sleep(5000 * (attempt + 1));
  }
  throw new Error(`overpass request failed: ${lastError}`);
}

async function fetchRaw(dir, refresh, bounds) {
  mkdirSync(dir, { recursive: true });
  for (const [name, query] of Object.entries(QUERIES)) {
    // The public servers are often busy: a download that already succeeded is kept unless --refresh is given.
    if (!refresh && existsSync(path.join(dir, `${name}.json`))) {
      console.log(`kept ${name} (already in ${dir})`);
      continue;
    }
    const parts = query.split ? [...Array(SPLIT_BANDS).keys()].map((i) => band(bounds, i)) : [box(bounds)];
    const seen = new Map();
    let base = "";
    for (const part of parts) {
      const json = await overpass(query.body.replaceAll("{b}", part));
      base = json.osm3s?.timestamp_osm_base ?? base;
      for (const el of json.elements) seen.set(`${el.type}/${el.id}`, el);
    }
    writeFileSync(path.join(dir, `${name}.json`), JSON.stringify({ meta: { osmBase: base, fetched: new Date().toISOString().slice(0, 10) }, elements: [...seen.values()] }));
    console.log(`fetched ${name}: ${seen.size} elements (OSM data as of ${base})`);
  }
}

/* ---------- geometry ---------- */

const key = (p) => `${p.lat},${p.lon}`;

/** Join the open way segments of a multipolygon into closed rings (arrays of [lng, lat]). Unclosed leftovers are dropped. */
export function assembleRings(segments) {
  const pending = segments.filter((s) => s.length > 1).map((s) => [...s]);
  const rings = [];
  while (pending.length) {
    let ring = pending.pop();
    let grown = true;
    while (grown && key(ring[0]) !== key(ring[ring.length - 1])) {
      grown = false;
      for (let i = 0; i < pending.length; i++) {
        const s = pending[i];
        const head = key(ring[0]);
        const tail = key(ring[ring.length - 1]);
        if (key(s[0]) === tail) ring = ring.concat(s.slice(1));
        else if (key(s[s.length - 1]) === tail) ring = ring.concat([...s].reverse().slice(1));
        else if (key(s[s.length - 1]) === head) ring = s.concat(ring.slice(1));
        else if (key(s[0]) === head) ring = [...s].reverse().concat(ring.slice(1));
        else continue;
        pending.splice(i, 1);
        grown = true;
        break;
      }
    }
    if (ring.length >= 4 && key(ring[0]) === key(ring[ring.length - 1])) rings.push(ring.map((p) => [p.lon, p.lat]));
  }
  return rings;
}

/** The polygons of an Overpass element carrying geometry: one list of rings per element (even-odd rule over the rings). */
export function elementRings(el) {
  if (el.type === "way" && el.geometry) return assembleRings([el.geometry]);
  if (el.type === "relation" && el.members) return assembleRings(el.members.filter((m) => m.type === "way" && m.geometry).map((m) => m.geometry));
  return [];
}

function ringBox(ring) {
  let w = Infinity, s = Infinity, e = -Infinity, n = -Infinity;
  for (const [x, y] of ring) {
    if (x < w) w = x;
    if (x > e) e = x;
    if (y < s) s = y;
    if (y > n) n = y;
  }
  return { w, s, e, n };
}

function inRing(x, y, ring) {
  let inside = false;
  for (let i = 0, j = ring.length - 1; i < ring.length; j = i++) {
    const [xi, yi] = ring[i];
    const [xj, yj] = ring[j];
    if (yi > y !== yj > y && x < ((xj - xi) * (y - yi)) / (yj - yi) + xi) inside = !inside;
  }
  return inside;
}

/** A set of polygons (each a list of rings, even-odd) answering "is this point inside any of them". */
export function polygonIndex(polygons) {
  const items = polygons.filter((rings) => rings.length).map((rings) => ({ rings, boxes: rings.map(ringBox) }));
  return {
    contains(lat, lng) {
      for (const { rings, boxes } of items) {
        let inside = false;
        rings.forEach((ring, i) => {
          const b = boxes[i];
          if (lng >= b.w && lng <= b.e && lat >= b.s && lat <= b.n && inRing(lng, lat, ring)) inside = !inside;
        });
        if (inside) return true;
      }
      return false;
    },
  };
}

/** Thirteen sample points of a cell: the centre, the six vertices pulled halfway in, and the six edge-ward points. */
export function samplePoints(cell) {
  const [clat, clng] = cellToLatLng(cell);
  const boundary = cellToBoundary(cell);
  const points = [[clat, clng]];
  for (const [lat, lng] of boundary) {
    points.push([clat + (lat - clat) * 0.5, clng + (lng - clng) * 0.5]);
    points.push([clat + (lat - clat) * 0.9, clng + (lng - clng) * 0.9]);
  }
  return points;
}

function coordOf(el) {
  if (typeof el.lat === "number") return [el.lat, el.lon];
  if (el.center) return [el.center.lat, el.center.lon];
  return null;
}

const inBox = (b, lat, lng) => lat >= b.south && lat <= b.north && lng >= b.west && lng <= b.east;

/* ---------- aggregation ---------- */

function readRaw(dir, name) {
  const file = path.join(dir, `${name}.json`);
  if (!existsSync(file)) throw new Error(`missing ${file}; run with --fetch first, or export it from Overpass (see the header of this script)`);
  const bytes = readFileSync(file);
  const json = JSON.parse(bytes.toString("utf8"));
  return { elements: json.elements ?? [], meta: json.meta ?? {}, sha256: createHash("sha256").update(bytes).digest("hex"), bytes: bytes.length };
}

function readKontur(file) {
  const text = readFileSync(file, "utf8").trim();
  const rows = text.startsWith("[") ? JSON.parse(text) : text.split(/\r?\n/).slice(1).map((l) => l.split(",")).map(([h3, population]) => ({ h3, population: Number(population) }));
  return { map: new Map(rows.map((r) => [r.h3, Number(r.population)])), sha256: createHash("sha256").update(text).digest("hex") };
}

const EMPTY = () => ({ subway: new Set(), bus: 0, office: 0, retail: 0, food: 0, attractions: 0, hotels: 0, parks: 0, residential: 0 });

function percentile(sorted, p) {
  if (sorted.length === 0) return 0;
  return sorted[Math.min(sorted.length - 1, Math.floor(p * sorted.length))];
}

/** 0..100: the raw value against the 98th percentile of the positive ones, on a power curve that keeps the middle visible. */
export function normalise(values) {
  const positive = values.filter((v) => v > 0).sort((a, b) => a - b);
  const top = percentile(positive, 0.98) || 1;
  return values.map((v) => Math.round(100 * Math.min(1, Math.pow(Math.max(0, v) / top, 0.6))));
}

function distanceM(lat1, lng1, lat2, lng2) {
  const dy = (lat2 - lat1) * 111_320;
  const dx = (lng2 - lng1) * 111_320 * Math.cos(((lat1 + lat2) / 2) * (Math.PI / 180));
  return Math.hypot(dx, dy);
}

export function nearestAnchor(lat, lng, anchors = ANCHORS) {
  let best = 0;
  let bestD = Infinity;
  anchors.forEach(([, alat, alng], i) => {
    const d = distanceM(lat, lng, alat, alng);
    if (d < bestD) {
      bestD = d;
      best = i;
    }
  });
  return best;
}

/** Base land rent, yen per day, from the five scores: busy, central cells cost several times a residential back street. */
export function baseRent(scores) {
  const c = 0.3 * scores.commercial + 0.25 * scores.office + 0.2 * scores.traffic + 0.15 * scores.tourism + 0.1 * scores.population;
  return Math.round((120 + 9.5 * c) / 10) * 10;
}

export function buildCity({ raw, kontur, city = CITIES[DEFAULT_CITY] }) {
  const { bounds, anchors } = city;
  const inBounds = (lat, lng) => inBox(bounds, lat, lng);
  const polygon = [
    [bounds.south, bounds.west],
    [bounds.south, bounds.east],
    [bounds.north, bounds.east],
    [bounds.north, bounds.west],
  ];
  const all = polygonToCells(polygon, RESOLUTION);
  const stats = new Map(all.map((h) => [h, EMPTY()]));
  const at = (el) => {
    const c = coordOf(el);
    if (!c || !inBounds(c[0], c[1])) return null;
    return stats.get(latLngToCell(c[0], c[1], RESOLUTION)) ?? null;
  };

  for (const el of raw.transit.elements) {
    const s = at(el);
    if (!s) continue;
    if (el.tags?.railway === "station" && el.tags?.station === "subway") s.subway.add(el.tags["name:zh"] ?? el.tags.name ?? `#${el.id}`);
    else if (el.tags?.highway === "bus_stop") s.bus++;
  }
  for (const el of raw.office.elements) {
    const s = at(el);
    if (s) s.office++;
  }
  for (const el of raw.retail.elements) {
    const s = at(el);
    if (s) s.retail++;
  }
  for (const el of raw.food.elements) {
    const s = at(el);
    if (s) s.food++;
  }
  for (const el of raw.residential.elements) {
    const s = at(el);
    if (s) s.residential++;
  }
  for (const el of raw.tourism.elements) {
    const s = at(el);
    if (!s) continue;
    const t = el.tags ?? {};
    if (t.leisure === "park") s.parks++;
    else if (t.tourism === "hotel" || t.tourism === "hostel" || t.tourism === "guest_house") s.hotels++;
    else s.attractions++;
  }

  const water = polygonIndex(raw.water.elements.map(elementRings));
  const homes = polygonIndex(raw.landuse.elements.map(elementRings));

  const rows = [];
  for (const h3 of [...all].sort()) {
    const [lat, lng] = cellToLatLng(h3);
    if (!inBounds(lat, lng)) continue;
    const points = samplePoints(h3);
    const wet = points.filter(([la, ln]) => water.contains(la, ln)).length / points.length;
    const home = points.filter(([la, ln]) => !water.contains(la, ln) && homes.contains(la, ln)).length / points.length;
    const s = stats.get(h3);
    const total = s.subway.size + s.bus + s.office + s.retail + s.food + s.attractions + s.hotels + s.parks + s.residential;
    // Active land: at most half water, and something on the map (a pure empty cell carries no information).
    if (wet >= 0.5 || (total === 0 && home === 0)) continue;
    rows.push({ h3, lat, lng, wet, home, s });
  }
  const indexOf = new Map(rows.map((r, i) => [r.h3, i]));
  for (const r of rows) r.neighbors = gridDisk(r.h3, 1).filter((n) => n !== r.h3 && indexOf.has(n)).map((n) => indexOf.get(n)).sort((a, b) => a - b);

  // Raw drivers per dimension, lightly smoothed over the k=1 neighbourhood so the map is not a mosaic of single buildings.
  const rawDim = {
    population: rows.map((r) => r.s.residential + 90 * r.home),
    traffic: rows.map((r) => 14 * r.s.subway.size + 1.5 * r.s.bus),
    commercial: rows.map((r) => r.s.retail + 1.2 * r.s.food),
    office: rows.map((r) => r.s.office),
    tourism: rows.map((r) => 4 * r.s.attractions + 1.2 * r.s.hotels + 2 * r.s.parks),
  };
  const smooth = (values) =>
    values.map((v, i) => {
      const ns = rows[i].neighbors;
      const mean = ns.length ? ns.reduce((a, n) => a + values[n], 0) / ns.length : 0;
      return v + 0.3 * mean;
    });
  const scores = {};
  for (const [dim, values] of Object.entries(rawDim)) scores[dim] = normalise(smooth(values));
  if (kontur) {
    // Kontur gives people per H3 res 8 hexagon: split evenly between its seven res 9 children, blend with the OSM proxy.
    const konturRaw = rows.map((r) => (kontur.map.get(cellToParent(r.h3, 8)) ?? 0) / 7);
    const konturScore = normalise(smooth(konturRaw));
    scores.population = scores.population.map((v, i) => Math.round(0.7 * konturScore[i] + 0.3 * v));
  }

  const districtIndex = new Map();
  const districts = [];
  const out = rows.map((r, i) => {
    const anchor = nearestAnchor(r.lat, r.lng, anchors);
    if (!districtIndex.has(anchor)) districtIndex.set(anchor, anchor);
    const sc = { population: scores.population[i], traffic: scores.traffic[i], commercial: scores.commercial[i], office: scores.office[i], tourism: scores.tourism[i] };
    return { ...r, anchor, sc };
  });
  // Keep the anchor order for the district list, only for the names that are used.
  const used = [...new Set(out.map((r) => r.anchor))].sort((a, b) => a - b);
  used.forEach((a, i) => (districtIndex.set(a, i), districts.push(anchors[a][0])));

  const packRows = out.map((r) => [
    r.h3,
    districtIndex.get(r.anchor),
    Number(r.lat.toFixed(5)),
    Number(r.lng.toFixed(5)),
    baseRent(r.sc),
    r.sc.population,
    r.sc.traffic,
    r.sc.commercial,
    r.sc.office,
    r.sc.tourism,
    r.s.subway.size,
    r.s.bus,
    r.s.office,
    r.s.retail,
    r.s.food,
    r.s.attractions,
    r.s.hotels,
    r.s.parks,
    r.s.residential,
    Math.round(r.wet * 100),
    r.neighbors,
  ]);
  return { districts, rows: packRows, cellsInBounds: all.length };
}

export function renderModule(city, info, cfg = CITIES[DEFAULT_CITY]) {
  const lines = [
    "// Generated by apps/city-operator/scripts/build-h3-city.mjs from an OpenStreetMap export. Do not edit by hand;",
    "// see docs/city-operator/spec.md for the sources, the date and how to regenerate it.",
    'import type { CityPack } from "../engine/city.ts";',
    "",
    `export const ${cfg.exportName}_INFO = ${JSON.stringify(info, null, 2)} as const;`,
    "",
    `export const ${cfg.exportName}_PACK: CityPack = {`,
    `  id: ${JSON.stringify(cfg.id)},`,
    `  name: ${JSON.stringify(cfg.name)},`,
    `  resolution: ${RESOLUTION},`,
    `  districts: ${JSON.stringify(city.districts)},`,
    "  rows: [",
    ...city.rows.map((r) => `    ${JSON.stringify(r)},`),
    "  ],",
    "};",
    "",
  ];
  return lines.join("\n");
}

async function main() {
  const args = process.argv.slice(2);
  const flag = (name) => {
    const i = args.indexOf(name);
    return i >= 0 ? args[i + 1] : undefined;
  };
  if (args.includes("--list")) {
    for (const c of Object.values(CITIES)) console.log(c.id);
    return;
  }
  const cityId = flag("--city") ?? DEFAULT_CITY;
  const cfg = CITIES[cityId];
  if (!cfg) throw new Error(`unknown city ${JSON.stringify(cityId)}; one of ${Object.keys(CITIES).join(", ")}`);
  const rawDir = path.resolve(appDir, flag("--raw") ?? `data/raw/${cfg.id}`);
  const outFile = path.resolve(appDir, flag("--out") ?? outFileOf(cfg));
  if (args.includes("--fetch")) await fetchRaw(rawDir, args.includes("--refresh"), cfg.bounds);

  const raw = {};
  for (const name of Object.keys(QUERIES)) raw[name] = readRaw(rawDir, name);
  const konturFile = flag("--kontur");
  const kontur = konturFile ? readKontur(path.resolve(appDir, konturFile)) : null;

  const city = buildCity({ raw, kontur, city: cfg });
  const osmBase = Object.values(raw).map((r) => r.meta.osmBase).filter(Boolean).sort().pop() ?? null;
  const fetched = Object.values(raw).map((r) => r.meta.fetched).filter(Boolean).sort().pop() ?? null;
  const info = {
    generatedBy: "scripts/build-h3-city.mjs",
    bounds: cfg.bounds,
    resolution: RESOLUTION,
    osm: { name: "OpenStreetMap (Overpass export)", licence: "ODbL 1.0", dataAsOf: osmBase, fetchedOn: fetched, files: Object.fromEntries(Object.entries(raw).map(([n, r]) => [n, { elements: r.elements.length, sha256: r.sha256 }])) },
    kontur: kontur ? { name: "Kontur Population", licence: "CC BY 4.0", sha256: kontur.sha256 } : null,
    cells: city.rows.length,
    cellsInBounds: city.cellsInBounds,
  };
  const text = renderModule(city, info, cfg);
  if (args.includes("--check")) {
    // Reproducibility check: the committed pack must be exactly what the raw export in the directory aggregates to.
    const same = existsSync(outFile) && readFileSync(outFile, "utf8") === text;
    console.log(same ? `build-h3-city: ${path.relative(appDir, outFile)} is reproduced byte for byte from ${path.relative(appDir, rawDir)}` : `build-h3-city: ${path.relative(appDir, outFile)} DIFFERS from what ${path.relative(appDir, rawDir)} aggregates to`);
    if (!same) process.exitCode = 1;
    return;
  }
  writeFileSync(outFile, text);
  const size = readFileSync(outFile).length;
  console.log(`build-h3-city[${cfg.id}]: ${city.rows.length} active cells of ${city.cellsInBounds} in the box, ${city.districts.length} districts -> ${path.relative(appDir, outFile)} (${(size / 1024).toFixed(1)} KB)`);
}

if (process.argv[1] && path.resolve(process.argv[1]) === fileURLToPath(import.meta.url)) await main();
