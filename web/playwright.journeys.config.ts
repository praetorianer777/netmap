import { defineConfig, devices } from "@playwright/test";

// Drives the built netmap program, which embeds the production build, so
// `npm run build` comes first. The global setup builds the program; each
// journey starts it with its own data folder.
export default defineConfig({
	testDir: "e2e/journeys",
	testMatch: "*.e2e.ts",
	globalSetup: "./e2e/journeys/global-setup.ts",
	fullyParallel: false,
	workers: 1,
	forbidOnly: !!process.env.CI,
	timeout: 60_000,
	reporter: [["list"], ["json", { outputFile: "playwright-journeys.json" }]],
	use: { trace: "retain-on-failure" },
	projects: [{ name: "chromium", use: { ...devices["Desktop Chrome"] } }],
});
