import { defineConfig } from "@playwright/test";

const port = Number(process.env.E2E_PORT ?? 4179);
const host = "127.0.0.1";
const freePort = `fuser -k ${port}/tcp 2>/dev/null || true`;

// The specs run the built page against the app's synthetic airport service (src/test-support), steered through
// `window.__flightFake`. No network is used. The real BFF chain is covered by internal/e2e (TestFlightBrowserChain).
const baseURL = `http://${host}:${port}`;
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
    { name: "desktop", use: { viewport: { width: 1280, height: 900 } } },
    { name: "mobile", use: { viewport: { width: 390, height: 844 } } },
  ],
  webServer: {
    command: `${freePort}; VITE_FLIGHT_SOURCE=test-fixture npm run build -w @kongken/flight && npm run preview -w @kongken/flight -- --host ${host} --port ${port}`,
    url: baseURL,
    reuseExistingServer: false,
    timeout: 180_000,
  },
});
