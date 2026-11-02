import { defineConfig } from "@playwright/test";

export default defineConfig({
  testDir: "./browser",
  testMatch: "**/*.spec.ts",
  fullyParallel: true,
  use: { baseURL: "http://127.0.0.1:1421", browserName: "chromium" },
  projects: [
    { name: "compact", use: { viewport: { width: 900, height: 900 } } },
    { name: "wide", use: { viewport: { width: 1440, height: 1000 } } },
    { name: "webkit-keybindings", grep: /keybinding controls|refreshing the catalog/, use: { browserName: "webkit", viewport: { width: 900, height: 900 } } },
  ],
  webServer: {
    command: "npx vite --host 127.0.0.1 --port 1421 --strictPort",
    url: "http://127.0.0.1:1421/browser/fixture.html",
    reuseExistingServer: false,
  },
});
