import vue from "@vitejs/plugin-vue";
import { defineConfig } from "vitest/config";

const apiOrigin = `http://127.0.0.1:${process.env.DEV_API_PORT || "8080"}`;

export default defineConfig({
  plugins: [vue()],
  build: { assetsInlineLimit: 0 },
  server: {
    proxy: {
      "/api/": apiOrigin,
      "/oauth/": apiOrigin,
      "/healthz": apiOrigin,
      "/metrics": apiOrigin,
    },
  },
  test: { include: ["src/**/*.test.ts"] },
});
