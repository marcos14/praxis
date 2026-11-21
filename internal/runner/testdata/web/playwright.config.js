// The product's own Playwright configuration. `navegar executar` inherits it: test folder,
// server, base URL and timeouts stay as they are here; reports, screenshots, trace, video
// and output folders come from the platform configuration.
const { defineConfig } = require('@playwright/test');

module.exports = defineConfig({
  testDir: 'testes/navegacao',
  timeout: 20000,
  workers: 1,
  expect: { timeout: 3000 },
  use: { baseURL: 'http://127.0.0.1:3100' },
  webServer: {
    command: 'node servidor.js',
    url: 'http://127.0.0.1:3100/',
    env: { PORT: '3100' },
    reuseExistingServer: false,
    timeout: 30000,
  },
});
