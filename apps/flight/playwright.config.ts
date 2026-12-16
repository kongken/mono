import { defineConfig } from "@playwright/test";

const port = Number(process.env.E2E_PORT ?? 4179);
const host = "127.0.0.1";
const freePort = `fuser -k ${port}/tcp 2>/dev/null || true`;

// The specs run the built page against the app's synthetic airport service (src/test-support), steered through
// `window.__flightFake`. No network is used. The real BFF chain is covered by internal/e2e (TestFlightBrowserChain).
const baseURL = `http://${host}:${port}`;

// The optional airport map (docs/flight/web.md) is a build-time switch, so its specs run against a second build
// of the same app, in its own output folder and on its own port, with VITE_FLIGHT_MAP_STYLE_URL pointing at the
// reserved example host tiles.example.test. The specs answer every request to that host themselves
// (tests/map-serve.ts); none reaches a real map server. The first build has no map at all, and its specs check
// that the page behaves exactly as before.
const mapPort = Number(process.env.E2E_MAP_PORT ?? 4180);
const mapURL = `http://${host}:${mapPort}`;
const freeMapPort = `fuser -k ${mapPort}/tcp 2>/dev/null || true`;
const styleUrl = "https://tiles.example.test/styles/liberty";
// WebGL 2 in headless Chromium without a GPU.
const webgl = { args: ["--use-angle=swiftshader", "--enable-unsafe-swiftshader", "--ignore-gpu-blocklist"] };

// The global airport directory (docs/flight/airport-directory.md) is a build-time switch too (VITE_FLIGHT_DIRECTORY),
// off by default, so its specs run against a third build of the same app, in its own output folder and on its own
// port. The first build has no directory at all, and `nodirectory.spec.ts` checks that the page behaves exactly as
// before and that the bundle holds none of it.
const directoryPort = Number(process.env.E2E_DIRECTORY_PORT ?? 4181);
const directoryURL = `http://${host}:${directoryPort}`;
const freeDirectoryPort = `fuser -k ${directoryPort}/tcp 2>/dev/null || true`;

// The map specs run only against the map build, the directory specs only against the directory build; everything
// else only against the build without them. (A project's own testIgnore replaces the top-level one, so the
// real-stack and preview folders are listed here too.)
const mapSpec = /\/map\.spec\.ts$/;
const directorySpec = /\/directory\.spec\.ts$/;
const others = [mapSpec, directorySpec, "real-stack/**", "preview/**"];

export default defineConfig({
  testDir: "tests",
  // The real-stack and preview specs have their own configs and are started by internal/e2e
  // (TestFlightBrowserChain, TestFlightPreviewAcceptance).
  testIgnore: ["real-stack/**", "preview/**"],
  timeout: 30000,
  fullyParallel: false,
  workers: 1,
  use: { baseURL, trace: "retain-on-failure" },
  projects: [
    { name: "desktop", testIgnore: others, use: { viewport: { width: 1280, height: 900 } } },
    { name: "mobile", testIgnore: others, use: { viewport: { width: 390, height: 844 } } },
    { name: "desktop-map", testMatch: mapSpec, timeout: 60000, use: { baseURL: mapURL, viewport: { width: 1280, height: 900 }, launchOptions: webgl } },
    // A phone: touch input, so the map holds back one-finger gestures (cooperativeGestures) and the page scrolls.
    { name: "mobile-map", testMatch: mapSpec, timeout: 60000, use: { baseURL: mapURL, viewport: { width: 390, height: 844 }, hasTouch: true, isMobile: true, launchOptions: webgl } },
    { name: "desktop-directory", testMatch: directorySpec, use: { baseURL: directoryURL, viewport: { width: 1280, height: 900 } } },
    { name: "mobile-directory", testMatch: directorySpec, use: { baseURL: directoryURL, viewport: { width: 390, height: 844 } } },
  ],
  webServer: [
    {
      command: `${freePort}; VITE_FLIGHT_SOURCE=test-fixture npm run build -w @kongken/flight && npm run preview -w @kongken/flight -- --host ${host} --port ${port}`,
      url: baseURL,
      reuseExistingServer: false,
      timeout: 180_000,
    },
    {
      command: `${freeMapPort}; FLIGHT_OUT_DIR=dist-map VITE_FLIGHT_SOURCE=test-fixture VITE_FLIGHT_MAP_STYLE_URL=${styleUrl} npm run build -w @kongken/flight && FLIGHT_OUT_DIR=dist-map npm run preview -w @kongken/flight -- --host ${host} --port ${mapPort}`,
      url: mapURL,
      reuseExistingServer: false,
      timeout: 180_000,
    },
    {
      command: `${freeDirectoryPort}; FLIGHT_OUT_DIR=dist-directory VITE_FLIGHT_SOURCE=test-fixture VITE_FLIGHT_DIRECTORY=1 npm run build -w @kongken/flight && FLIGHT_OUT_DIR=dist-directory npm run preview -w @kongken/flight -- --host ${host} --port ${directoryPort}`,
      url: directoryURL,
      reuseExistingServer: false,
      timeout: 180_000,
    },
  ],
});
