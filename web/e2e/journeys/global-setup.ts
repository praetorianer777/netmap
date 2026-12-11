import { execFileSync } from "node:child_process";
import { existsSync, mkdirSync } from "node:fs";
import path from "node:path";

const root = path.resolve(import.meta.dirname, "../../..");

/**
 * Builds netmap, which embeds web/dist/app, and the simulated SNMP agents
 * into web/test-results-journeys/bin, and hands their paths to the journeys
 * through the environment.
 */
export default function globalSetup() {
	if (!existsSync(path.join(root, "web/dist/app/index.html"))) {
		throw new Error(
			"web/dist/app is missing: run `npm run build` before the journeys, so that netmap embeds the web interface",
		);
	}
	const bin = path.join(root, "web/test-results-journeys/bin");
	mkdirSync(bin, { recursive: true });
	const build = (out: string, pkg: string) =>
		execFileSync("go", ["build", "-o", path.join(bin, out), pkg], {
			cwd: root,
			stdio: "inherit",
			env: { ...process.env, CGO_ENABLED: "0" },
		});
	build("netmap", "./cmd/netmap");
	build("snmpsim", "./internal/discovery/snmplldp/snmptest/snmpsim");
	process.env.NETMAP_JOURNEY_BIN = path.join(bin, "netmap");
	process.env.NETMAP_JOURNEY_SNMPSIM = path.join(bin, "snmpsim");
}
