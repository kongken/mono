import { defineConfig } from "@playwright/test";

const port = Number(process.env.E2E_PORT ?? 4180);
/** A second server, from the dev server, whose style address is invalid on purpose (the production build refuses to build with one). */
const badPort = port + 1;
const host = "127.0.0.1";
const baseURL = `http://${host}:${port}`;
const badURL = `http://${host}:${badPort}`;
const free = (target: number) => `fuser -k ${target}/tcp 2>/dev/null || true`;
// The specs run the built app against a reserved example tile host (tiles.example.test) whose every request they
// answer themselves (tests/serve.ts): no spec reaches a real map server. The look on the real OpenFreeMap tiles is
// checked by hand (docs/pulsegrid/spec.md, "试玩与平衡").
const styleUrl = "https://tiles.example.test/styles/liberty";

export default defineConfig({
  testDir: "tests",
  timeout: 60000,
  expect: { timeout: 10000 },
  fullyParallel: false,
  workers: 1,
  use: {
    baseURL,
    trace: "retain-on-failure",
    // WebGL 2 in headless Chromium without a GPU.
    launchOptions: { args: ["--use-angle=swiftshader", "--enable-unsafe-swiftshader", "--ignore-gpu-blocklist"] },
  },
  metadata: { badURL },
  projects: [
    { name: "desktop", use: { viewport: { width: 1280, height: 800 } } },
    { name: "mobile", use: { viewport: { width: 390, height: 844 }, hasTouch: true, isMobile: true } },
  ],
  webServer: [
    {
      command: `${free(port)}; VITE_PULSEGRID_STYLE_URL=${styleUrl} npm run build -w @kongken/pulsegrid && npm run preview -w @kongken/pulsegrid -- --host ${host} --port ${port}`,
      url: baseURL,
      reuseExistingServer: false,
      timeout: 180_000,
    },
    {
      command: `${free(badPort)}; VITE_PULSEGRID_STYLE_URL=ftp://not-a-map npm run dev -w @kongken/pulsegrid -- --host ${host} --port ${badPort} --strictPort`,
      url: badURL,
      reuseExistingServer: false,
      timeout: 60_000,
    },
  ],
});
