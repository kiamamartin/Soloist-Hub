import { svelte } from "@sveltejs/vite-plugin-svelte";
import { defineConfig } from "vite";

const hub = "https://127.0.0.1:8443";

export default defineConfig({
  plugins: [svelte()],
  build: {
    outDir: "dist",
    // Keep false so the committed dist/.gitkeep survives builds (go:embed
    // needs dist/ to exist on a fresh checkout before the web build runs).
    emptyOutDir: false,
    // Inlined assets would be data: URLs, which the CSP refuses.
    assetsInlineLimit: 0,
  },
  server: {
    // Dev only: use the running hub's API. It refuses other origins, so the
    // proxy presents its own.
    proxy: {
      "/api": {
        target: hub,
        changeOrigin: true,
        secure: false,
        headers: { origin: hub },
      },
    },
  },
});
