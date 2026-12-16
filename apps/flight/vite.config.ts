import { parseOptionalStyleUrl } from "@kongken/map-core/style-url";
import react from "@vitejs/plugin-react";
import tailwindcss from "@tailwindcss/vite";
import { fileURLToPath, URL } from "node:url";
import { defineConfig, loadEnv } from "vite";
import { parseDirectoryFlag, resolveFlightSource } from "./src/lib/source-gate.ts";

// Dev-server proxy target: the BFF (make dev). Only used when the dev server runs without VITE_API_BASE_URL.
const backend = process.env.FLIGHT_DEV_BACKEND ?? "http://127.0.0.1:18081";

// A build must say where its airports come from (src/lib/source-gate.ts): an absolute BFF address, or, for the
// browser tests only, the synthetic source by name. A missing or malformed address fails the build instead of
// shipping a page that cannot reach its data, and nothing ever falls back to the synthetic airports. Both are
// public build settings; the page holds no token and no session.
export default defineConfig(({ command, mode }) => {
  const env = loadEnv(mode, process.cwd(), "VITE_");
  const decision = resolveFlightSource(command, {
    source: process.env.VITE_FLIGHT_SOURCE ?? env.VITE_FLIGHT_SOURCE,
    apiBase: process.env.VITE_API_BASE_URL ?? env.VITE_API_BASE_URL,
  });
  if (!decision.ok) throw new Error(`@kongken/flight cannot be built: ${decision.error}.`);
  // The airport map is opt-in: with no style address the page has no map block and the build holds no MapLibre
  // code; an address that cannot be used fails the build instead of shipping a map that can never draw.
  const map = parseOptionalStyleUrl(process.env.VITE_FLIGHT_MAP_STYLE_URL ?? env.VITE_FLIGHT_MAP_STYLE_URL, { name: "VITE_FLIGHT_MAP_STYLE_URL" });
  if (!map.ok) throw new Error(`@kongken/flight cannot be built: ${map.error}.`);
  // The global airport directory is opt-in as well: without VITE_FLIGHT_DIRECTORY the build has no directory entry and
  // none of its code; a value that is not a switch fails the build.
  const directory = parseDirectoryFlag(process.env.VITE_FLIGHT_DIRECTORY ?? env.VITE_FLIGHT_DIRECTORY);
  if (!directory.ok) throw new Error(`@kongken/flight cannot be built: ${directory.error}.`);
  return {
    server: { port: 5176, strictPort: true, proxy: { "/api": backend } },
    plugins: [react(), tailwindcss()],
    // The browser tests build a second copy next to the first (FLIGHT_OUT_DIR), one with the map and one without.
    build: { outDir: process.env.FLIGHT_OUT_DIR ?? "dist" },
    define: {
      __FLIGHT_MAP_STYLE_URL__: JSON.stringify(map.url ?? ""),
      __FLIGHT_DIRECTORY__: JSON.stringify(directory.enabled),
      __FLIGHT_SOURCE__: JSON.stringify(decision.source),
      __FLIGHT_API_BASE__: JSON.stringify(decision.source === "bff" ? decision.apiBase : ""),
    },
    resolve: { alias: { "@": fileURLToPath(new URL("./src", import.meta.url)) } },
  };
});
