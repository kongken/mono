import react from "@vitejs/plugin-react";
import { defineConfig, loadEnv } from "vite";
import { parseStyleUrl } from "./src/lib/config.ts";

// The app is static: no backend, no account, no API key. The one setting is where the map style lives
// (VITE_MAPS_STYLE_URL, default the public OpenFreeMap Liberty style). A value that cannot be used fails the
// build instead of shipping a page that silently shows the default map.
export default defineConfig(({ command, mode }) => {
  if (command === "build") {
    const env = loadEnv(mode, process.cwd(), "VITE_");
    const style = parseStyleUrl(env.VITE_MAPS_STYLE_URL);
    if (!style.ok) throw new Error(`@kongken/maps cannot be built: ${style.error}`);
  }
  return {
    server: { port: 5179, strictPort: true },
    plugins: [react()],
    build: { target: "es2022" },
  };
});
