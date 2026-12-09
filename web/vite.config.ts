import { readFileSync } from "node:fs";

import vue from "@vitejs/plugin-vue";
import { defineConfig } from "vitest/config";

// The admin overview shows the release this build belongs to.
const { version } = JSON.parse(
  readFileSync(new URL("../package.json", import.meta.url), "utf8"),
) as { version: string };

const apiOrigin = `http://127.0.0.1:${process.env.DEV_API_PORT || "8080"}`;

export default defineConfig({
  plugins: [vue()],
  define: { __APP_VERSION__: JSON.stringify(version) },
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
