import react from "@vitejs/plugin-react";
import tailwindcss from "@tailwindcss/vite";
import { fileURLToPath, URL } from "node:url";
import { defineConfig, loadEnv } from "vite";
import { resolveFlightSource } from "./src/lib/source-gate.ts";

// Unlike the other apps this one needs no backend address yet: the first phase answers only from synthetic
// airports (see docs/flight/web.md). The build gate below is what keeps it from being mistaken for the real
// thing: a build must ask for the synthetic source by name, and no other source exists until the BFF contract
// of kongken/mono#140 is merged and `@kongken/api-client` carries the generated client.
export default defineConfig(({ command, mode }) => {
  const env = loadEnv(mode, process.cwd(), "VITE_");
  const decision = resolveFlightSource(command, process.env.VITE_FLIGHT_SOURCE ?? env.VITE_FLIGHT_SOURCE);
  if (!decision.ok) throw new Error(`@kongken/flight cannot be built: ${decision.error}.`);
  return {
    server: { port: 5176, strictPort: true },
    plugins: [react(), tailwindcss()],
    define: { __FLIGHT_SOURCE__: JSON.stringify(decision.source) },
    resolve: { alias: { "@": fileURLToPath(new URL("./src", import.meta.url)) } },
  };
});
