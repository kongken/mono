import { execSync } from "node:child_process";
import { existsSync, readFileSync, writeFileSync } from "node:fs";
import { tmpdir } from "node:os";
import { join } from "node:path";
import { defineConfig } from "@playwright/test";

const portStamp = join(tmpdir(), "trip-map-playwright-port");
const vectorPortStamp = join(tmpdir(), "trip-map-playwright-vector-port");

const realBff = process.env.E2E_REAL_BFF === "1";
const backend = process.env.TRIPMAP_DEV_BACKEND ?? "http://127.0.0.1:18081";

/** Bind probe: exit 0 when the port is free on 127.0.0.1. */
function pickPort(preferred = 4174, attempts = 32, skip: number[] = []): number {
  for (let p = preferred; p < preferred + attempts; p++) {
    if (skip.includes(p)) continue;
    try {
      execSync(
        `node -e "require('net').createServer().once('error',()=>process.exit(1)).listen(${p},'127.0.0.1',()=>process.exit(0))"`,
        { stdio: "ignore", timeout: 3000 },
      );
      return p;
    } catch {
      /* port in use */
    }
  }
  throw new Error(`no free port in ${preferred}..${preferred + attempts - 1}`);
}

// Runner and workers each reload this file; share one picked port via stamp (or E2E_PORT).
function resolvePort(): number {
  if (process.env.E2E_PORT) return Number(process.env.E2E_PORT);
  if (existsSync(portStamp)) return Number(readFileSync(portStamp, "utf8"));
  const chosen = pickPort(4174);
  writeFileSync(portStamp, String(chosen));
  return chosen;
}
const port = resolvePort();
// The vector basemap is a build-time option (VITE_VECTOR_BASEMAP_STYLE_URL), so its specs run against a
// second build, served on its own port; every other spec runs against the default build, which has it off.
function resolveVectorPort(): number {
  if (process.env.E2E_VECTOR_PORT) return Number(process.env.E2E_VECTOR_PORT);
  if (existsSync(vectorPortStamp)) return Number(readFileSync(vectorPortStamp, "utf8"));
  const chosen = pickPort(port + 1, 32, [port]);
  writeFileSync(vectorPortStamp, String(chosen));
  return chosen;
}
const vectorPort = resolveVectorPort();
const host = "127.0.0.1";
const baseURL = `http://${host}:${port}`;
const ozidOrigin = "https://id.example.com";
const preview = `npm run preview -w @kongken/trip-map -- --host ${host} --port ${port}`;
// The product calls the canonical BFF by an absolute address (there is no same-origin /api to share the
// session with), and OzID is a reserved example origin the specs never reach: they stub the navigation.
// The fake BFF answers /api on the preview origin itself, so that origin doubles as the API origin here.
const build = `VITE_API_BASE_URL=${baseURL}/api VITE_OZID_ORIGIN=${ozidOrigin} npm run build -w @kongken/trip-map`;
const freePort = `fuser -k ${port}/tcp 2>/dev/null || true`;
// A reserved example host: the specs answer its requests themselves and never reach a real server.
const vectorStyle = "https://vector.example.test/styles/liberty";
const vectorBaseURL = `http://${host}:${vectorPort}`;
// Same app, built with the vector basemap enabled into its own output directory (plain vite build: the type
// check of the default build has already run, and two concurrent tsc -b would share one incremental state).
const vectorBuild = `VITE_API_BASE_URL=${vectorBaseURL}/api VITE_OZID_ORIGIN=${ozidOrigin} VITE_VECTOR_BASEMAP_STYLE_URL=${vectorStyle} npm exec -w @kongken/trip-map -- vite build --outDir dist-vector --emptyOutDir`;
const vectorPreview = `npm run preview -w @kongken/trip-map -- --outDir dist-vector --host ${host} --port ${vectorPort}`;
const freeVectorPort = `fuser -k ${vectorPort}/tcp 2>/dev/null || true`;
const vectorServer = {
  command: `${freeVectorPort}; ${vectorBuild} && ${vectorPreview}`,
  url: vectorBaseURL,
  reuseExistingServer: false,
  timeout: 180_000,
};

/** Where the vector basemap specs (tests/vector-basemap.spec.ts) open the app. */
process.env.E2E_VECTOR_BASE_URL = vectorBaseURL;

export default defineConfig({
  testDir: "tests",
  // The real-stack specs have their own config and are started by internal/e2e TestTripMapBrowserChain.
  testIgnore: "real-stack/**",
  timeout: 30000,
  // Every test opens a page of its own and shares nothing, so they run in any order: CI runs them as several jobs
  // (BROWSER_PARTS in scripts/ci-scope.mjs), each with a share of the tests and two at a time.
  fullyParallel: true,
  workers: 2,
  use: { baseURL, trace: "retain-on-failure" },
  projects: [
    { name: "desktop", use: { viewport: { width: 1280, height: 960 } } },
    { name: "mobile", use: { viewport: { width: 390, height: 844 } } },
  ],
  webServer: [
    realBff
      ? {
          command: `${freePort}; ${build} && TRIPMAP_DEV_BACKEND=${backend} ${preview}`,
          url: baseURL,
          reuseExistingServer: false,
          timeout: 180_000,
        }
      : {
          command: `${freePort}; ${build} && ${preview}`,
          url: baseURL,
          reuseExistingServer: false,
          timeout: 180_000,
        },
    vectorServer,
  ],
});
