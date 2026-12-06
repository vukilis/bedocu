/// <reference types="vitest/config" />
import { fileURLToPath, URL } from "node:url";
import tailwindcss from "@tailwindcss/vite";
import { tanstackRouter } from "@tanstack/router-plugin/vite";
import react from "@vitejs/plugin-react";
import { defineConfig } from "vite";
import { distPlugin } from "./build/dist-plugin.ts";

const backend = "http://localhost:8080";

export default defineConfig({
  plugins: [
    // Must come before the React plugin.
    tanstackRouter({ target: "react", autoCodeSplitting: true }),
    react(),
    tailwindcss(),
    distPlugin(),
  ],
  resolve: {
    alias: { "@": fileURLToPath(new URL("./src", import.meta.url)) },
  },
  build: {
    // go:embed can't reach outside the Go module, so the build lands inside it.
    outDir: "../backend/internal/web/dist",
    emptyOutDir: true,
    target: "es2023",
  },
  server: {
    port: 5173,
    strictPort: true,
    // Host/Origin stay localhost:5173, so the backend's Origin check sees a same-origin request.
    proxy: {
      "/api": backend,
      "/healthz": backend,
    },
  },
  test: {
    environment: "node",
    include: ["src/**/*.test.ts", "src/**/*.test.tsx", "build/**/*.test.ts"],
  },
});
