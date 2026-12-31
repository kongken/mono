import { defineConfig } from "@playwright/test";

const port = Number(process.env.E2E_PORT ?? 4175);
const host = "127.0.0.1";
const freePort = `fuser -k ${port}/tcp 2>/dev/null || true`;

// The tests run the built single page app against a fake BFF installed with page.route (tests/fake-backend.ts); the real chain is covered by internal/e2e (TestMetroBrowserChain).
// The product calls the canonical BFF by an absolute address (there is no same-origin /api to share the session
// with), and OzID is a reserved example origin the specs never reach: they stub it. The fake BFF answers /api on
// the preview origin itself, so that origin doubles as the API origin here.
const baseURL = `http://${host}:${port}`;
const ozidOrigin = "https://id.example.com";

// The optional geographic city map (docs/metro/features.md) is a build-time switch, so its specs run against a
// second build of the same app, in its own output folder and on its own port, with VITE_METRO_MAP_STYLE_URL
// pointing at the reserved example host tiles.example.test. The specs answer every request to that host
// themselves (tests/map-serve.ts); none reaches a real map server. Everything else runs on the build without it.
const mapPort = Number(process.env.E2E_MAP_PORT ?? 4181);
const mapURL = `http://${host}:${mapPort}`;
const freeMapPort = `fuser -k ${mapPort}/tcp 2>/dev/null || true`;
const styleUrl = "https://tiles.example.test/styles/liberty";

// The line network over that map is a third switch, on top of the second: VITE_METRO_GEOJSON_BASE_URL points at the
// reserved example host geo.example.test, which tests/geo-serve.ts answers. It is a build of its own because the
// package address is baked in at build time, and a build without it must make no package request at all.
const geoPort = Number(process.env.E2E_GEO_PORT ?? 4182);
const geoURL = `http://${host}:${geoPort}`;
const freeGeoPort = `fuser -k ${geoPort}/tcp 2>/dev/null || true`;
const geoBase = "https://geo.example.test/metro";
// WebGL 2 in headless Chromium without a GPU.
const webgl = { args: ["--use-angle=swiftshader", "--enable-unsafe-swiftshader", "--ignore-gpu-blocklist"] };
const mapSpec = /\/(map|footprint)\.spec\.ts$/;
const geoSpec = /\/geo\.spec\.ts$/;
const others = [mapSpec, geoSpec, "real-stack/**"];

export default defineConfig({
  testDir: "tests",
  // The real-stack specs have their own config and are started by internal/e2e TestMetroBrowserChain.
  testIgnore: "real-stack/**",
  timeout: 30000,
  fullyParallel: false,
  workers: 1,
  use: { baseURL, trace: "retain-on-failure" },
  projects: [
    { name: "desktop", testIgnore: others, use: { viewport: { width: 1280, height: 900 } } },
    { name: "mobile", testIgnore: others, use: { viewport: { width: 390, height: 844 } } },
    { name: "desktop-map", testMatch: mapSpec, timeout: 60000, use: { baseURL: mapURL, viewport: { width: 1280, height: 900 }, launchOptions: webgl } },
    // A phone: touch input, so the map holds back one-finger gestures and the page scrolls.
    { name: "mobile-map", testMatch: mapSpec, timeout: 60000, use: { baseURL: mapURL, viewport: { width: 390, height: 844 }, hasTouch: true, isMobile: true, launchOptions: webgl } },
    { name: "desktop-geo", testMatch: geoSpec, timeout: 60000, use: { baseURL: geoURL, viewport: { width: 1280, height: 900 }, launchOptions: webgl } },
    { name: "mobile-geo", testMatch: geoSpec, timeout: 60000, use: { baseURL: geoURL, viewport: { width: 390, height: 844 }, hasTouch: true, isMobile: true, launchOptions: webgl } },
  ],
  webServer: [
    {
      command: `${freePort}; VITE_API_BASE_URL=${baseURL}/api VITE_OZID_ORIGIN=${ozidOrigin} npm run build -w @kongken/metro && npm run preview -w @kongken/metro -- --host ${host} --port ${port}`,
      url: baseURL,
      reuseExistingServer: false,
      timeout: 180_000,
    },
    {
      command: `${freeMapPort}; METRO_OUT_DIR=dist-map VITE_METRO_MAP_STYLE_URL=${styleUrl} VITE_API_BASE_URL=${mapURL}/api VITE_OZID_ORIGIN=${ozidOrigin} npm run build -w @kongken/metro && METRO_OUT_DIR=dist-map npm run preview -w @kongken/metro -- --host ${host} --port ${mapPort}`,
      url: mapURL,
      reuseExistingServer: false,
      timeout: 180_000,
    },
    {
      command: `${freeGeoPort}; METRO_OUT_DIR=dist-geo VITE_METRO_MAP_STYLE_URL=${styleUrl} VITE_METRO_GEOJSON_BASE_URL=${geoBase} VITE_API_BASE_URL=${geoURL}/api VITE_OZID_ORIGIN=${ozidOrigin} npm run build -w @kongken/metro && METRO_OUT_DIR=dist-geo npm run preview -w @kongken/metro -- --host ${host} --port ${geoPort}`,
      url: geoURL,
      reuseExistingServer: false,
      timeout: 180_000,
    },
  ],
});
