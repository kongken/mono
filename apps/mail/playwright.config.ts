import { defineConfig } from "@playwright/test";

const port = Number(process.env.E2E_PORT ?? 4182);
const host = "127.0.0.1";
const freePort = `fuser -k ${port}/tcp 2>/dev/null || true`;

// These specs run the built single page app against a fake BFF installed with page.route
// (UI behaviour only). The build points the API base at the preview server itself so the
// fake sees every request, and OzID at a stand-in origin that is only ever navigated to.
// The real chain (BFF, usersrv, mail and a local fake of Google) is exercised by internal/e2e (TestChainMail*).
export default defineConfig({
  testDir: "tests",
  timeout: 30000,
  // Every test brings its own fake BFF, so they can run side by side.
  fullyParallel: true,
  workers: 4,
  use: { baseURL: `http://${host}:${port}`, trace: "retain-on-failure" },
  projects: [
    { name: "desktop", use: { viewport: { width: 1280, height: 900 } } },
    { name: "mobile", use: { viewport: { width: 390, height: 844 } } },
  ],
  webServer: {
    command: `${freePort}; VITE_API_BASE_URL=http://${host}:${port}/api VITE_OZID_ORIGIN=https://id.example.com npm run build -w @kongken/mail && npm run preview -w @kongken/mail -- --host ${host} --port ${port}`,
    url: `http://${host}:${port}`,
    reuseExistingServer: false,
    timeout: 180_000,
  },
});
