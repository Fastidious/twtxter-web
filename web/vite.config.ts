import tailwindcss from "@tailwindcss/vite";
import { tanstackRouter } from "@tanstack/router-plugin/vite";
import react from "@vitejs/plugin-react";
import { createHash } from "node:crypto";
import { readFileSync } from "node:fs";
import { msw } from "msw/vite";
import { defineConfig, type Plugin, transformWithOxc } from "vite";

// VITE_MOCK=1 runs the client on the mock API (MSW), with no Go server.
const mock = process.env.VITE_MOCK === "1";

// Paths the Go server answers in development (make dev).
const backend = process.env.TWTXTER_BACKEND ?? "http://127.0.0.1:8080";
const proxied = ["/api", "/~", "/img", "/av", "/media", "/whoFollows"];

// sonner puts its stylesheet in a <style> element, which the pod's content
// security policy (style-src 'self') refuses. The bundle carries the same
// CSS instead (main.tsx imports sonner/dist/styles.css); this stops the
// injection. Development has no CSP, and its prebundled sonner keeps both.
function sonnerCSS(): Plugin {
  return {
    name: "twtxter:sonner-css",
    apply: "build",
    transform(code, id) {
      if (!/node_modules\/sonner\/dist\/index\.m?js$/.test(id)) return;
      const out = code.replace(/^__insertCSS\(/m, "void (");
      if (out === code) this.error("sonner no longer injects its CSS with __insertCSS: update sonnerCSS in vite.config.ts");
      return out;
    },
  };
}

// The service worker (sw/sw.ts) is a classic script of its own, built
// beside the app as /sw.js and stamped with the build's files, which it
// keeps for when the network is gone. A new build is a new worker.
function serviceWorker(): Plugin {
  return {
    name: "twtxter:service-worker",
    apply: "build",
    async generateBundle(_, bundle) {
      if (mock) return; // the mock's own worker (MSW) has the scope
      const assets = Object.keys(bundle)
        // .woff is the fonts' fallback for browsers that can't read .woff2.
        .filter((f) => f.startsWith("assets/") && !f.endsWith(".map") && !f.endsWith(".woff"))
        .sort()
        .map((f) => `/${f}`);
      const version = createHash("sha256").update(assets.join("\n")).digest("hex").slice(0, 12);
      const src = readFileSync(new URL("./sw/sw.ts", import.meta.url), "utf8");
      const { code } = await transformWithOxc(src, "sw.ts", { lang: "ts" });
      const head = `const VERSION = ${JSON.stringify(version)};\nconst ASSETS = ${JSON.stringify(assets)};\n`;
      this.emitFile({ type: "asset", fileName: "sw.js", source: head + code });
    },
  };
}

export default defineConfig({
  plugins: [
    tanstackRouter({ target: "react", autoCodeSplitting: true, routesDirectory: "src/routes" }),
    react(),
    tailwindcss(),
    sonnerCSS(),
    serviceWorker(),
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
    // The browser scripts keep Chrome's profile and screenshots in shots/:
    // a file Chrome writes there must not reload the page under test.
    watch: { ignored: ["**/shots/**", "**/dist-prototype/**"] },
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
