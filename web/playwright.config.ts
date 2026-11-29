import { defineConfig, devices } from '@playwright/test'

/**
 * End-to-end flows. Milestone 1 runs a smoke test against the built apps
 * served by `vite preview`; from milestone 2 the flows run against the full
 * docker compose stack (set E2E_BASE_URL to skip the preview servers).
 */
const external = process.env.E2E_BASE_URL
const phoneSpecs = /phone.*\.spec\.ts$/
// The store app has its own preview server and runs each of its mock specs at both sizes. The real-stack
// store specs (store-real.spec.ts, phone-store.spec.ts) run in the chromium and phone projects.
const storeSpecs = /(^|\/)store-.*\.mock\.spec\.ts$/
const storeUrl = 'http://altarpm.localhost:4174'

export default defineConfig({
  testDir: './e2e',
  fullyParallel: true,
  forbidOnly: !!process.env.CI,
  retries: process.env.CI ? 1 : 0,
  reporter: process.env.CI ? [['github'], ['html', { open: 'never' }]] : 'list',
  use: {
    baseURL: external ?? 'http://localhost:4173',
    trace: 'retain-on-failure',
    locale: 'pt-BR',
  },
  projects: [
    { name: 'chromium', testIgnore: [phoneSpecs, storeSpecs], use: { ...devices['Desktop Chrome'] } },
    // The phone layouts (ADR 0029): a 390 x 844 Chromium with touch, as the Android WebView renders them.
    // Only the phone*.spec.ts files run here; the desktop specs keep the desktop project.
    { name: 'phone', testMatch: phoneSpecs, use: { ...devices['Pixel 7'], viewport: { width: 390, height: 844 } } },
    // The store page (step 7.16): {slug}.localhost resolves to the machine, so the Host names a store.
    // These are mock specs against the store preview; with E2E_BASE_URL set they skip themselves.
    { name: 'store', testMatch: storeSpecs, use: { ...devices['Desktop Chrome'], baseURL: storeUrl } },
    { name: 'store-phone', testMatch: storeSpecs, use: { ...devices['Pixel 7'], viewport: { width: 390, height: 844 }, baseURL: storeUrl } },
  ],
  webServer: external
    ? undefined
    : [
        { command: 'pnpm --filter @encomendo/admin preview --strictPort', url: 'http://localhost:4173', reuseExistingServer: !process.env.CI },
        // The store app reads its site from the Host, so it is built for the `localhost` base domain into its own folder.
        {
          command: 'pnpm --filter @encomendo/store e2e:preview',
          // Node cannot resolve *.localhost; Chromium can. Wait on the loopback address the preview binds to.
          url: 'http://127.0.0.1:4174',
          reuseExistingServer: !process.env.CI,
          timeout: 180_000,
        },
      ],
})
