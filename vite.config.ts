import { writeFileSync } from "node:fs"
import { resolve } from "node:path"
import { surfacePage } from "@hollis-labs/surface-page/vite"
import tailwindcss from "@tailwindcss/vite"
import { defineConfig } from "vite"
import { moduleSources } from "./scripts/module-sources"
import sources from "./web/src/generated/manifold.sources.json"

// The server (manifold serve) embeds the built page from cmd/manifold/webui/dist (the directory
// `manifold generate` gives the app). In development the page is
// served here with hot reload and talks to the running server.
const api = process.env.MANIFOLD_API ?? "http://127.0.0.1:8196"
// Absolute, so the page lands where cmd/manifold/webui embeds it whatever the working directory
// (a relative outDir once shipped a binary without its page). SURFACE_OUT overrides it, as the
// fleet build sets it.
const outDir = resolve(process.env.SURFACE_OUT ?? resolve(import.meta.dirname, "cmd/manifold/webui/dist"))

export default defineConfig({
  // surfacePage(): the page package draws with this app's own components (@/components/ui/*).
  plugins: [
    tailwindcss(),
    surfacePage({ moduleSources: moduleSources(import.meta.dirname, sources) }),
    {
      // emptyOutDir removes cmd/manifold/webui/dist/.gitkeep, which the Go embed needs to compile before a build.
      name: "keep-gitkeep",
      closeBundle() {
        writeFileSync(resolve(outDir, ".gitkeep"), "")
      },
    },
  ],
  // Components import each other, and the page imports them, as @/components/ui/<name>.
  resolve: { alias: { "@": resolve(import.meta.dirname, "src") } },
  esbuild: { jsx: "automatic" },
  build: {
    outDir,
    emptyOutDir: true,
    chunkSizeWarningLimit: 4000,
    rollupOptions: {
      // Base UI and the components mark their modules "use client", which means nothing to a page that
      // only runs in the browser; dropping the directive is what produces both warnings.
      onwarn(warning, warn) {
        if (warning.code !== "MODULE_LEVEL_DIRECTIVE" && warning.code !== "SOURCEMAP_ERROR") warn(warning)
      },
    },
  },
  server: { proxy: { "/api": api, "/mcp": api } },
})
