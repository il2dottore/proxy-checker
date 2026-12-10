import { defineConfig, devices } from "@playwright/test";

const edgeHost = process.env.E2E_EDGE_HOST;

// The specs run against the edge on the test network; the runner container
// passes its address in E2E_BASE_URL.
export default defineConfig({
  testDir: "./e2e",
  outputDir: "/tmp/playwright-results",
  // One worker keeps the shared check queue from interleaving specs.
  workers: 1,
  fullyParallel: false,
  forbidOnly: !!process.env.CI,
  retries: 0,
  timeout: 90_000,
  expect: { timeout: 20_000 },
  reporter: [["list"]],
  use: {
    baseURL: process.env.E2E_BASE_URL ?? "http://localhost",
    trace: "retain-on-failure",
  },
  projects: [
    {
      name: "chromium",
      use: {
        ...devices["Desktop Chrome"],
        // The clipboard API needs a secure context, and the edge is plain
        // HTTP on the test network. Chromium treats localhost as secure, so
        // the specs use http://localhost and the browser resolves that name
        // to the edge container.
        launchOptions: edgeHost ? { args: [`--host-resolver-rules=MAP localhost ${edgeHost}`] } : {},
      },
    },
  ],
});
