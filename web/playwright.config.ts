import { defineConfig, devices } from "@playwright/test";

// Runs the real hub binary against the fake Soloist; see e2e/setup.ts.
export default defineConfig({
  testDir: "e2e",
  globalSetup: "./e2e/setup.ts",
  // One hub, one player: the tests share its state and its rate limits.
  workers: 1,
  fullyParallel: false,
  forbidOnly: !!process.env.CI,
  reporter: "list",
  use: {
    baseURL: "https://localhost:18443",
    ignoreHTTPSErrors: true, // the hub's private CA isn't in this browser
    trace: "retain-on-failure",
  },
  projects: [
    {
      name: "desktop",
      use: { ...devices["Desktop Chrome"] },
      testMatch: "desktop.spec.ts",
    },
    {
      name: "phone",
      use: { ...devices["Pixel 7"], viewport: { width: 360, height: 740 } },
      testMatch: "phone.spec.ts",
    },
  ],
});
