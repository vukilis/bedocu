/// <reference types="vitest/config" />
import { fileURLToPath, URL } from "node:url";
import tailwindcss from "@tailwindcss/vite";
import { tanstackRouter } from "@tanstack/router-plugin/vite";
import react from "@vitejs/plugin-react";
import { defineConfig } from "vite";
import { chunkGroupName } from "./build/chunks.ts";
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
    rolldownOptions: {
      // A few shared chunks for the app routes instead of one per icon/UI
      // primitive; the entry and the cold routes (login, public page) stay
      // lean. See build/chunks.ts.
      output: {
        codeSplitting: {
          includeDependenciesRecursively: false,
          groups: [{ name: chunkGroupName }],
        },
      },
    },
  },
  server: {
    port: 5173,
    strictPort: true,
    // Host/Origin stay localhost:5173, so the backend's Origin check sees a same-origin request.
    proxy: {
      "/api": backend,
      "/healthz": backend,
      "/.well-known": backend,
    },
  },
  test: {
    environment: "node",
    include: ["src/**/*.test.ts", "src/**/*.test.tsx", "build/**/*.test.ts"],
  },
});
