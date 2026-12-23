import { resolve } from "node:path"
import tailwindcss from "@tailwindcss/vite"
import react from "@vitejs/plugin-react"
import type { Plugin } from "vite"
import { defineConfig } from "vitest/config"

// Where `bun run dev` sends API calls: the running dashboard, or another one,
// such as `commit-queue dashboard --port 4181`.
const server = process.env.DASHBOARD_URL ?? "http://127.0.0.1:4180"

// The server serves the page built last, this one or the one in its binary
// (internal/queuedash/page.go).
const builtAt: Plugin = {
  name: "built-at",
  apply: "build",
  generateBundle() {
    const seconds = Math.floor(Date.now() / 1000)
    this.emitFile({
      type: "asset",
      fileName: "built-at.txt",
      source: String(seconds),
    })
  },
}

export default defineConfig({
  plugins: [react(), tailwindcss(), builtAt],
  define: {
    __PAGE_VERSION__: JSON.stringify(process.env.DASHBOARD_VERSION || "dev"),
  },
  resolve: {
    alias: {
      "@": resolve(import.meta.dirname, "./src"),
    },
  },
  // One file, served from this machine: splitting it would gain nothing, and a
  // page left open could miss a part that a newer build replaced.
  build: { chunkSizeWarningLimit: 1500 },
  server: {
    // The server refuses a POST whose Origin is not its Host, so the proxy
    // keeps the browser's Host (changeOrigin stays off).
    proxy: { "/api": server, "/reports": server },
  },
  test: { environment: "jsdom" },
})
