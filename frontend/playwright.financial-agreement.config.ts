import { defineConfig } from "@playwright/test";

export default defineConfig({
  testDir: "./tests/financial-agreements",
  fullyParallel: false,
  workers: 1,
  timeout: 120_000,
  use: {
    baseURL:
      process.env["CALENDARIUS_E2E_BASE_URL"] || "https://localhost:4222",
    ignoreHTTPSErrors: true,
    serviceWorkers: "block",
    trace: "off",
  },
});
