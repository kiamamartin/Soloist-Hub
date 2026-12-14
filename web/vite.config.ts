import { svelte } from "@sveltejs/vite-plugin-svelte";
import { defineConfig } from "vite";

export default defineConfig({
  plugins: [svelte()],
  build: {
    outDir: "dist",
    // Keep false so the committed dist/.gitkeep survives builds (go:embed
    // needs dist/ to exist on a fresh checkout before the web build runs).
    emptyOutDir: false,
  },
  server: {
    // Dev only: proxy API calls to the hub (TLS arrives in M3).
    // TODO(M3): point at the real https://127.0.0.1:8443 listener.
    proxy: {
      "/api": {
        target: "https://127.0.0.1:8443",
        changeOrigin: true,
        secure: false,
      },
    },
  },
});
