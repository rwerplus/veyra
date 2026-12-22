import { defineConfig, devices } from "@playwright/test"
export default defineConfig({
  testDir: "./tests",
  forbidOnly: !!process.env.CI,
  retries: 0,
  workers: 1,
  timeout: 30_000,
  use: { ...devices["Desktop Chrome"], baseURL:"http://127.0.0.1:4173", trace:"retain-on-failure", screenshot:"only-on-failure" },
  reporter:[["list"],["html",{open:"never"}]],
  webServer: {
    command:"npx --no-install vite preview --host 127.0.0.1 --port 4173 --strictPort",
    url:"http://127.0.0.1:4173",
    reuseExistingServer:false,
    timeout:20_000,
  },
})
