import { defineConfig } from "vite";
import react from "@vitejs/plugin-react";
import tailwindcss from "@tailwindcss/vite";
import { fileURLToPath } from "node:url";

// One UI, two targets:
//   --mode desktop -> embedded into the Go binary (apps/local-app/internal/webui/dist/app)
//   --mode cloud -> web app (dist/), served by the cloud service (apps/cloud-worker)
export default defineConfig(({ mode }) => ({
  plugins: [react(), tailwindcss()],
  resolve: { alias: { "@": fileURLToPath(new URL("./src", import.meta.url)) } },
  define: { __WASYNC_TARGET__: JSON.stringify(mode === "cloud" ? "cloud" : "local") },
  build: {
    outDir: mode === "cloud" ? "dist" : "../local-app/internal/webui/dist/app",
    emptyOutDir: true,
    sourcemap: mode === "cloud",
  },
  server: {
    // `npm run dev` proxies to a running local app (start it with --no-browser);
    // `npm run dev:cloud` to the cloud service (apps/cloud-worker, :8080).
    proxy: mode === "cloud"
      ? { "/api": "http://127.0.0.1:8080" }
      : { "/api": "http://127.0.0.1:18765", "/auth": "http://127.0.0.1:18765" },
  },
}));
