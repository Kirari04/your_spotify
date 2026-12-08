import { defineConfig } from "@playwright/test";

const baseURL = "http://127.0.0.1:4173";

export default defineConfig({
  testDir: "./tests",
  use: { baseURL },
  webServer: {
    command:
      "corepack pnpm exec vite --host 127.0.0.1 --port 4173 --strictPort",
    url: baseURL,
  },
});
