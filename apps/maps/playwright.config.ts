import { defineConfig } from "@playwright/test";

const port = Number(process.env.E2E_PORT ?? 4179);
const host = "127.0.0.1";
const freePort = `fuser -k ${port}/tcp 2>/dev/null || true`;
const baseURL = `http://${host}:${port}`;
// The specs run the built app against a reserved example tile host (tiles.example.test) whose every request
// they answer themselves (tests/serve.ts): no spec reaches a real map server. The look of the real
// OpenFreeMap Liberty style and of the game theme on real tiles is checked by hand (docs/maps/features.md).
const styleUrl = "https://tiles.example.test/styles/liberty";

export default defineConfig({
  testDir: "tests",
  timeout: 45000,
  // Every test opens a page of its own and shares nothing, so they run in any order: CI runs them as several jobs
  // (BROWSER_PARTS in scripts/ci-scope.mjs), each with a share of the tests and two at a time.
  fullyParallel: true,
  workers: 2,
  use: {
    baseURL,
    trace: "retain-on-failure",
    // WebGL 2 in headless Chromium without a GPU.
    launchOptions: { args: ["--use-angle=swiftshader", "--enable-unsafe-swiftshader", "--ignore-gpu-blocklist"] },
  },
  projects: [
    { name: "desktop", use: { viewport: { width: 1280, height: 800 } } },
    { name: "mobile", use: { viewport: { width: 390, height: 844 }, hasTouch: true, isMobile: true } },
  ],
  webServer: {
    command: `${freePort}; VITE_MAPS_STYLE_URL=${styleUrl} npm run build -w @kongken/maps && npm run preview -w @kongken/maps -- --host ${host} --port ${port}`,
    url: baseURL,
    reuseExistingServer: false,
    timeout: 180_000,
  },
});
