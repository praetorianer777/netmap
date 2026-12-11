import { spawn, type ChildProcess } from "node:child_process";
import { mkdtemp, readFile, rm } from "node:fs/promises";
import { networkInterfaces, tmpdir } from "node:os";
import path from "node:path";
import { createInterface } from "node:readline";
import {
	test as base,
	expect,
	type APIRequestContext,
	type Locator,
	type Page,
} from "@playwright/test";

export const repoRoot = path.resolve(import.meta.dirname, "../../..");

function binary(name: "NETMAP_JOURNEY_BIN" | "NETMAP_JOURNEY_SNMPSIM"): string {
	const bin = process.env[name];
	if (!bin)
		throw new Error(
			`${name} is not set: run the journeys with playwright.journeys.config.ts`,
		);
	return bin;
}

/** Waits for the first line of out that matches re and returns its match. */
function firstLine(
	proc: ChildProcess,
	out: NodeJS.ReadableStream,
	re: RegExp,
	log: string[],
): Promise<RegExpMatchArray> {
	return new Promise((resolve, reject) => {
		const lines = createInterface({ input: out });
		let found = false;
		lines.on("line", (line) => {
			log.push(line);
			const m = line.match(re);
			if (m && !found) {
				found = true;
				resolve(m);
			}
		});
		proc.once("exit", (code) => {
			if (!found)
				reject(
					new Error(
						`${proc.spawnfile} exited with ${code} before it was ready:\n${log.join("\n")}`,
					),
				);
		});
	});
}

function exited(proc: ChildProcess): Promise<void> {
	if (proc.exitCode !== null || proc.signalCode !== null)
		return Promise.resolve();
	return new Promise((resolve) => proc.once("exit", () => resolve()));
}

/**
 * The built netmap program with its own data folder, which outlives a stop
 * so that a journey can start the program again on the same data.
 */
export class Netmap {
	private proc?: ChildProcess;
	/** Everything the program wrote to stderr, over all its starts. */
	readonly log: string[] = [];
	url = "";

	constructor(readonly dataDir: string) {}

	/** Starts netmap listening on host at a free port and waits until it serves. */
	async start(host = "127.0.0.1"): Promise<string> {
		if (this.proc) throw new Error("netmap is already running");
		const proc = spawn(
			binary("NETMAP_JOURNEY_BIN"),
			["--listen", `${host}:0`, "--data-dir", this.dataDir],
			{
				cwd: this.dataDir,
				stdio: ["ignore", "inherit", "pipe"],
			},
		);
		this.proc = proc;
		const [, url] = await firstLine(
			proc,
			proc.stderr!,
			/^netmap listening on (http:\/\/\S+)$/,
			this.log,
		);
		this.url = url!;
		return this.url;
	}

	/** Stops netmap as an operator would, with an interrupt, and waits until it has exited. */
	async stop(): Promise<void> {
		const proc = this.proc;
		if (!proc) return;
		this.proc = undefined;
		proc.kill("SIGINT");
		await exited(proc);
	}

	/** Adds a user with `netmap user add`, the password given on stdin. */
	async addUser(name: string, password: string): Promise<void> {
		const proc = spawn(
			binary("NETMAP_JOURNEY_BIN"),
			["user", "add", "--data-dir", this.dataDir, name],
			{
				stdio: ["pipe", "inherit", "pipe"],
			},
		);
		let err = "";
		proc.stderr!.on("data", (d: Buffer) => (err += d.toString()));
		proc.stdin!.end(`${password}\n`);
		await exited(proc);
		if (proc.exitCode !== 0)
			throw new Error(`netmap user add exited with ${proc.exitCode}: ${err}`);
	}
}

/** The simulated SNMP devices of snmpsim, all on one UDP port. */
export interface SnmpLab {
	port: number;
	/** The address to seed a discovery with: the router core-1.lab. */
	seed: string;
	community: string;
	devices: string[];
}

async function startSnmpLab(): Promise<{
	lab: SnmpLab;
	stop: () => Promise<void>;
}> {
	const proc = spawn(binary("NETMAP_JOURNEY_SNMPSIM"), [], {
		stdio: ["pipe", "pipe", "inherit"],
	});
	const [, port] = await firstLine(
		proc,
		proc.stdout!,
		/^snmpsim port (\d+)$/,
		[],
	);
	return {
		lab: {
			port: Number(port),
			seed: "127.0.0.41",
			community: "lab-ro",
			devices: ["core-1.lab", "access-1.lab", "access-2.lab"],
		},
		async stop() {
			proc.stdin!.end();
			await exited(proc);
			expect(proc.exitCode, "snmpsim reports no agent errors").toBe(0);
		},
	};
}

/** An IPv4 address of this machine that other machines could reach, if it has one. */
export function lanAddress(): string | undefined {
	for (const addrs of Object.values(networkInterfaces())) {
		for (const a of addrs ?? []) {
			if (a.family === "IPv4" && !a.internal) return a.address;
		}
	}
	return undefined;
}

export const test = base.extend<{ netmap: Netmap; snmpLab: SnmpLab }>({
	// biome-ignore lint/correctness/noEmptyPattern: Playwright reads the fixtures a fixture depends on from this pattern
	netmap: async ({}, use, testInfo) => {
		const dir = await mkdtemp(path.join(tmpdir(), "netmap-journey-"));
		const netmap = new Netmap(dir);
		try {
			await use(netmap);
		} finally {
			await netmap.stop();
			if (testInfo.status !== testInfo.expectedStatus) {
				await testInfo.attach("netmap.log", {
					body: netmap.log.join("\n"),
					contentType: "text/plain",
				});
			}
			await rm(dir, { recursive: true, force: true });
		}
	},
	// biome-ignore lint/correctness/noEmptyPattern: Playwright reads the fixtures a fixture depends on from this pattern
	snmpLab: async ({}, use) => {
		const { lab, stop } = await startSnmpLab();
		try {
			await use(lab);
		} finally {
			await stop();
		}
	},
});

export { expect };

/**
 * Stages a capture from testdata/captures through the API, as another
 * client would, and confirms it.
 */
export async function importCapture(
	request: APIRequestContext,
	url: string,
	capture: string,
	host: string,
): Promise<void> {
	const text = await readFile(
		path.join(repoRoot, "testdata/captures", capture),
		"utf8",
	);
	const staged = await request.post(`${url}/api/v1/imports`, {
		multipart: { text, host },
	});
	expect(staged.status(), await staged.text()).toBe(201);
	const { id } = (await staged.json()) as { id: string };
	const confirmed = await request.post(
		`${url}/api/v1/imports/${encodeURIComponent(id)}/confirm`,
	);
	expect(confirmed.status(), await confirmed.text()).toBe(204);
}

/**
 * The map node of the given type whose attribute name holds value, found
 * through GET /api/v1/graph so that the journey does not depend on how the
 * server derives node IDs.
 */
export async function mapNodeWith(
	page: Page,
	request: APIRequestContext,
	url: string,
	type: string,
	name: string,
	value: string,
): Promise<Locator> {
	const res = await request.get(`${url}/api/v1/graph`);
	expect(res.status(), await res.text()).toBe(200);
	const graph = (await res.json()) as {
		nodes: { id: string; type: string; attrs: { name: string; value: string }[] }[];
	};
	const ids = graph.nodes
		.filter(
			(n) =>
				n.type === type &&
				n.attrs.some((a) => a.name === name && a.value === value),
		)
		.map((n) => n.id);
	expect(ids, `${type} nodes with ${name} ${value}`).toHaveLength(1);
	return page.locator(
		`.react-flow__node[data-id=${JSON.stringify(ids[0])}]`,
	);
}

/** The node on the map labelled label. */
export function mapNode(page: Page, label: string): Locator {
	return page
		.locator(".react-flow__node")
		.filter({ has: page.getByText(label, { exact: true }) });
}

/** Waits until the map has loaded the graph and laid it out. */
export async function mapReady(page: Page): Promise<void> {
	await expect(page.locator(".react-flow__renderer")).toBeVisible();
	await expect(page.getByText("Loading the map…")).toHaveCount(0);
}

/** The position React Flow draws node at, in map coordinates. */
export async function nodePosition(
	node: Locator,
): Promise<{ x: number; y: number }> {
	return node.evaluate((el) => {
		const m = new DOMMatrixReadOnly(getComputedStyle(el).transform);
		return { x: m.e, y: m.f };
	});
}

/**
 * Drags node by dx, dy screen pixels and waits until the server has stored
 * the new position.
 */
export async function dragNode(
	page: Page,
	node: Locator,
	dx: number,
	dy: number,
): Promise<void> {
	const box = (await node.boundingBox())!;
	const x = box.x + box.width / 2;
	const y = box.y + box.height / 2;
	const stored = page.waitForResponse(
		(r) =>
			r.url().endsWith("/api/v1/positions") && r.request().method() === "PUT",
	);
	await page.mouse.move(x, y);
	await page.mouse.down();
	await page.mouse.move(x + dx / 2, y + dy / 2, { steps: 5 });
	await page.mouse.move(x + dx, y + dy, { steps: 5 });
	await page.mouse.up();
	expect((await stored).status()).toBe(204);
}
