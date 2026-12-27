import { defineConfig, devices } from '@playwright/test';

const backendPort = process.env.RECGRAM_E2E_BACKEND_PORT ?? '18080';
const frontendPort = process.env.RECGRAM_E2E_FRONTEND_PORT ?? '18000';
const baseURL = `http://127.0.0.1:${frontendPort}`;
const backendURL = `http://127.0.0.1:${backendPort}`;

export default defineConfig({
  testDir: './e2e',
  outputDir: './test-results',
  fullyParallel: false,
  workers: 1,
  forbidOnly: Boolean(process.env.CI),
  retries: 0,
  timeout: 30_000,
  expect: { timeout: 8_000 },
  reporter: process.env.CI
    ? [['list'], ['github'], ['html', { open: 'never' }]]
    : [['list'], ['html', { open: 'never' }]],
  use: {
    baseURL,
    locale: 'zh-CN',
    trace: 'retain-on-failure',
    screenshot: 'only-on-failure',
  },
  projects: [
    {
      name: 'chromium',
      use: {
        ...devices['Desktop Chrome'],
        viewport: { width: 1360, height: 820 },
      },
    },
  ],
  webServer: [
    {
      command: 'bash e2e/start-backend.sh',
      cwd: import.meta.dirname,
      env: { PORT: backendPort },
      url: `${backendURL}/api/health`,
      reuseExistingServer: false,
      timeout: 120_000,
      stdout: 'pipe',
      stderr: 'pipe',
    },
    {
      command: `pnpm dev --host 127.0.0.1 --port ${frontendPort} --bypass-lock`,
      cwd: import.meta.dirname,
      env: { API_TARGET: backendURL },
      url: baseURL,
      reuseExistingServer: false,
      timeout: 120_000,
      stdout: 'pipe',
      stderr: 'pipe',
    },
  ],
});
