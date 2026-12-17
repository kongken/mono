import { parseStyleUrl } from "@kongken/map-core/style-url";
import react from "@vitejs/plugin-react";
import { defineConfig, loadEnv } from "vite";

// The app is static: no backend, no account, no API key. The one setting is where the map style lives
// (VITE_PULSEGRID_STYLE_URL; unset means the public OpenFreeMap Liberty style, the same default as apps/maps, see
// src/lib/config.ts). A value that cannot be used fails the build instead of shipping a page that silently
// shows the default map.
export default defineConfig(({ command, mode }) => {
  if (command === "build") {
    const env = loadEnv(mode, process.cwd(), "VITE_");
    const raw = process.env.VITE_PULSEGRID_STYLE_URL ?? env.VITE_PULSEGRID_STYLE_URL;
    if ((raw?.trim() ?? "") !== "") {
      const style = parseStyleUrl(raw, { name: "VITE_PULSEGRID_STYLE_URL" });
      if (!style.ok) throw new Error(`@kongken/pulsegrid cannot be built: ${style.error}`);
    }
  }
  return {
    server: { port: 5180, strictPort: true },
    plugins: [react()],
    build: { target: "es2022" },
  };
});
