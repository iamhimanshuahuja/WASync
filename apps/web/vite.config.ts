import { defineConfig } from "vite";
import react from "@vitejs/plugin-react";
import tailwindcss from "@tailwindcss/vite";
import { fileURLToPath } from "node:url";

// One UI, two targets:
//   --mode desktop -> embedded into the Go binary (apps/local-app/internal/webui/dist/app)
//   --mode cloud -> Netlify web app (dist/)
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
    // `npm run dev` proxies to a running local app (start it with --no-browser).
    proxy: { "/api": "http://127.0.0.1:18765", "/auth": "http://127.0.0.1:18765" },
  },
}));
