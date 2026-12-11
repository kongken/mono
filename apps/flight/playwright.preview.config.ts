import { defineConfig } from "@playwright/test";

// The preview acceptance specs (tests/preview) are started by internal/e2e TestFlightPreviewAcceptance, which runs the
// real `flight` binary on the real open airport catalogue, the real BFF with the preview overlay's settings and one
// local HTTPS front, passes the stack in FLIGHT_PREVIEW_STACK and the front's port in FLIGHT_PREVIEW_PORT. There is
// no web server to start here. The page, the BFF and the unlisted origin keep the reserved example names of the
// shipped examples (https://flight.example.com, https://api.example.com, https://other.example.com): Chromium is
// only told to send every *.example.com connection to the local front (that rule also replaces the port, so the
// origins stay exactly the ones in the examples). Nothing else about the browser is relaxed except the front's
// throwaway certificate.
const port = process.env.FLIGHT_PREVIEW_PORT ?? "0";
export default defineConfig({
  testDir: "tests/preview",
  timeout: 60_000,
  fullyParallel: false,
  workers: 1,
  use: {
    ignoreHTTPSErrors: true,
    launchOptions: { args: [`--host-resolver-rules=MAP *.example.com 127.0.0.1:${port}`] },
    trace: "retain-on-failure",
  },
  projects: [
    { name: "desktop", use: { viewport: { width: 1280, height: 900 } } },
    { name: "mobile", use: { viewport: { width: 390, height: 844 } } },
  ],
});
