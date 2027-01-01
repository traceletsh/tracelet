import { mkdtempSync } from 'node:fs'
import { tmpdir } from 'node:os'
import { join } from 'node:path'
import { defineConfig } from '@playwright/test'

const port = Number(process.env.TRACELET_E2E_PORT ?? 18080)
export const baseURL = `http://127.0.0.1:${port}`

export default defineConfig({
  testDir: 'e2e',
  testMatch: '*.e2e.ts',
  // The flows share one server and build on each other, starting from its first account.
  workers: 1,
  forbidOnly: !!process.env.CI,
  reporter: process.env.CI ? [['list'], ['html', { open: 'never' }]] : 'list',
  use: {
    baseURL,
    channel: process.env.PLAYWRIGHT_CHANNEL,
    trace: 'retain-on-failure',
  },
  webServer: {
    command: '../bin/tracelet serve',
    url: `${baseURL}/api/v1/instance`,
    reuseExistingServer: false,
    env: {
      TRACELET_DATA_DIR: mkdtempSync(join(tmpdir(), 'tracelet-e2e-')),
      TRACELET_HTTP_PORT: String(port),
      TRACELET_PUBLIC_URL: baseURL,
      TRACELET_OTLP_GRPC_ENABLED: 'false',
      TRACELET_ALERTS_ALLOW_PRIVATE_NETWORKS: 'true',
      TRACELET_SERVER_LOG_LEVEL: 'warn',
    },
  },
})
