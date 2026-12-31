import assert from "node:assert/strict";
import { test } from "node:test";
import { loadConfigFromFile } from "vite";

// The geographic package's build gate (vite.config.ts). The address is optional — without it the map is the plain base
// map of M1 and the build holds no package request — but a value that cannot be used, or one that names a package
// with no map to draw it on, fails the build rather than shipping a page that can never use it.

const API = "https://api.example.com/api";
const OZID = "https://id.example.com";
const STYLE = "https://tiles.example.test/styles/liberty";
const GEO = "https://geo.example.test/metro";
const KEYS = ["VITE_API_BASE_URL", "VITE_OZID_ORIGIN", "VITE_METRO_MAP_STYLE_URL", "VITE_METRO_GEOJSON_BASE_URL"];

async function build(env: Record<string, string>) {
  const saved: Record<string, string | undefined> = {};
  for (const key of KEYS) {
    saved[key] = process.env[key];
    delete process.env[key];
  }
  Object.assign(process.env, env);
  try {
    return await loadConfigFromFile({ command: "build", mode: "production" }, "vite.config.ts", process.cwd(), "silent");
  } finally {
    for (const [key, value] of Object.entries(saved)) {
      if (value === undefined) delete process.env[key];
      else process.env[key] = value;
    }
  }
}

/** The `define` values a configuration produced, as the build would replace them. */
async function defined(env: Record<string, string>): Promise<Record<string, unknown>> {
  const loaded = await build(env);
  const define = (loaded?.config.define ?? {}) as Record<string, unknown>;
  return define;
}

const full = { VITE_API_BASE_URL: API, VITE_OZID_ORIGIN: OZID, VITE_METRO_MAP_STYLE_URL: STYLE };

test("the package address is optional: a build without it draws the plain base map and names no package", async () => {
  assert.deepEqual(await defined(full), {
    __METRO_MAP_STYLE_URL__: JSON.stringify(STYLE),
    __METRO_GEO_BASE_URL__: '""',
  });
  // A build with neither switch is the M1 behaviour and holds neither address.
  assert.deepEqual(await defined({ VITE_API_BASE_URL: API, VITE_OZID_ORIGIN: OZID }), {
    __METRO_MAP_STYLE_URL__: '""',
    __METRO_GEO_BASE_URL__: '""',
  });
});

test("a usable package address is normalised and carried into the build", async () => {
  assert.deepEqual(await defined({ ...full, VITE_METRO_GEOJSON_BASE_URL: GEO }), {
    __METRO_MAP_STYLE_URL__: JSON.stringify(STYLE),
    __METRO_GEO_BASE_URL__: JSON.stringify(GEO),
  });
  // A trailing slash is not part of the base: every request appends its own path.
  assert.deepEqual(await defined({ ...full, VITE_METRO_GEOJSON_BASE_URL: `${GEO}/` }), {
    __METRO_MAP_STYLE_URL__: JSON.stringify(STYLE),
    __METRO_GEO_BASE_URL__: JSON.stringify(GEO),
  });
  // A blank value is the same as no value: the feature is off, not an error.
  assert.deepEqual(await defined({ ...full, VITE_METRO_GEOJSON_BASE_URL: "  " }), {
    __METRO_MAP_STYLE_URL__: JSON.stringify(STYLE),
    __METRO_GEO_BASE_URL__: '""',
  });
});

test("the build gate refuses a package address that cannot be used, and one with no map to draw it on", async () => {
  // A package needs the geographic map: there is nothing to draw a line network on without a style.
  await build({ ...full, VITE_METRO_GEOJSON_BASE_URL: GEO });
  await assert.rejects(build({ VITE_API_BASE_URL: API, VITE_OZID_ORIGIN: OZID, VITE_METRO_GEOJSON_BASE_URL: GEO }), /VITE_METRO_MAP_STYLE_URL/);
  for (const bad of ["geo.example.test", "/geo", "ftp://geo.example.test", `${GEO}?key=1`, `${GEO}#x`, "https://u:p@geo.example.test"]) {
    await assert.rejects(build({ ...full, VITE_METRO_GEOJSON_BASE_URL: bad }), /VITE_METRO_GEOJSON_BASE_URL/, bad);
  }
});
