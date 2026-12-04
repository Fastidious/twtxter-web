import tailwindcss from "@tailwindcss/vite";
import { tanstackRouter } from "@tanstack/router-plugin/vite";
import react from "@vitejs/plugin-react";
import { msw } from "msw/vite";
import { defineConfig } from "vite";

// VITE_MOCK=1 runs the client on the mock API (MSW), with no Go server.
const mock = process.env.VITE_MOCK === "1";

// Paths the Go server answers in development (make dev).
const backend = process.env.TWTXTER_BACKEND ?? "http://127.0.0.1:8080";
const proxied = ["/api", "/~", "/img", "/av", "/media", "/whoFollows"];

export default defineConfig({
  plugins: [
    tanstackRouter({ target: "react", autoCodeSplitting: true, routesDirectory: "src/routes" }),
    react(),
    tailwindcss(),
    ...(mock ? [msw()] : []),
  ],
  define: {
    "import.meta.env.VITE_APP_VERSION": JSON.stringify(process.env.VITE_APP_VERSION ?? "0.1.0-dev"),
  },
  resolve: {
    alias: { "@": new URL("./src", import.meta.url).pathname },
  },
  server: {
    port: 5173,
    proxy: mock ? undefined : Object.fromEntries(proxied.map((p) => [p, { target: backend, changeOrigin: false }])),
  },
  build: {
    // Embedded into the Go binary by internal/webui; `make web` clears it,
    // keeping dist/.keep so that `go build` works without a web build.
    outDir: "../internal/webui/dist",
    emptyOutDir: false,
    sourcemap: false,
    target: "es2022",
  },
});
