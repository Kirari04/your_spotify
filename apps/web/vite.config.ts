import vue from "@vitejs/plugin-vue";
import { defineConfig } from "vitest/config";

export default defineConfig({
  plugins: [vue()],
  build: { assetsInlineLimit: 0 },
  server: {
    proxy: {
      "/api/": "http://localhost:8080",
      "/oauth/": "http://localhost:8080",
    },
  },
  test: { include: ["src/**/*.test.ts"] },
});
