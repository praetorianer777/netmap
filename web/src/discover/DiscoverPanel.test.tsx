import { fireEvent, render, screen, within } from "@testing-library/react";
import { afterEach, expect, test, vi } from "vitest";
import type { Discovery, PendingImport } from "../api";
import { verifies } from "../test/req";
import { DiscoverPanel } from "./DiscoverPanel";

afterEach(() => {
	vi.unstubAllGlobals();
});

function json(body: unknown, status = 200): Response {
	return new Response(JSON.stringify(body), {
		status,
		headers: { "Content-Type": "application/json" },
	});
}

const base: Discovery = {
	id: "1",
	state: "running",
	seeds: ["10.0.0.1", "10.0.0.9"],
	hopLimit: 2,
	snmpVersion: "2c",
	startedAt: "2026-12-11T10:00:00Z",
	devicesVisited: 0,
	devicesTotal: 2,
	errors: [],
};

const timeout = {
	address: "10.0.0.9",
	error: "request timeout (after 1 retries)",
};

const staged: PendingImport = {
	id: "IMP1",
	importer: "snmp-lldp",
	source: "discovery:snmp-lldp",
	preview: {
		nodes: [
			{
				action: "add",
				id: "router:a.lab",
				from: "a",
				type: "router",
				layer: "physical",
				values: [],
			},
			{
				action: "add",
				id: "switch:b.lab",
				from: "b",
				type: "switch",
				layer: "physical",
				values: [],
			},
		],
		links: [
			{
				action: "add",
				id: "ethernet-link:0",
				from: "l0",
				type: "ethernet-link",
				layer: "physical",
				a: "router:a.lab",
				b: "switch:b.lab",
				values: [],
			},
		],
		ridesOver: [],
	},
};

interface Call {
	method: string;
	url: string;
	body?: string;
}

function fakeServer(progress: Discovery[]) {
	const calls: Call[] = [];
	let polls = 0;
	let cancelled: Discovery | undefined;
	vi.stubGlobal(
		"fetch",
		vi.fn(async (url: string, init?: RequestInit) => {
			const method = init?.method ?? "GET";
			calls.push({ method, url, body: init?.body as string | undefined });
			if (method === "POST" && url === "/api/v1/discoveries") {
				return json(base, 202);
			}
			if (method === "GET" && url === "/api/v1/discoveries/1") {
				return json(
					cancelled ?? progress[Math.min(polls++, progress.length - 1)],
				);
			}
			if (method === "DELETE" && url === "/api/v1/discoveries/1") {
				cancelled = {
					...base,
					state: "cancelled",
					reason: "cancelled",
					error: "cancelled before it finished; nothing was staged",
				};
				return json(cancelled);
			}
			if (method === "GET" && url === "/api/v1/imports/IMP1") {
				return json(staged);
			}
			if (method === "POST" && url === "/api/v1/imports/IMP1/confirm") {
				return new Response(null, { status: 204 });
			}
			return json({ error: `unexpected ${method} ${url}` }, 500);
		}),
	);
	return calls;
}

function startRun(seeds: string, community: string) {
	const form = screen.getByRole("form", { name: "Discover" });
	fireEvent.change(within(form).getByLabelText("Seed addresses"), {
		target: { value: seeds },
	});
	fireEvent.change(within(form).getByLabelText("SNMP v2c community"), {
		target: { value: community },
	});
	fireEvent.click(
		within(form).getByRole("button", { name: "Start discovery" }),
	);
}

test("a discovery started in the panel shows progress, device errors and its staged import", async (ctx) => {
	verifies(ctx, "NETMAP-R109");
	const calls = fakeServer([
		{ ...base, devicesVisited: 1, devicesTotal: 3 },
		{ ...base, devicesVisited: 2, devicesTotal: 3, errors: [timeout] },
		{
			...base,
			state: "done",
			devicesVisited: 3,
			devicesTotal: 3,
			errors: [timeout],
			finishedAt: "2026-12-11T10:00:05Z",
			import: "IMP1",
		},
	]);
	const onImported = vi.fn();
	render(<DiscoverPanel pollMs={5} onImported={onImported} />);

	startRun("10.0.0.1, 10.0.0.9", "lab-ro");

	const start = calls.find((c) => c.method === "POST");
	expect(JSON.parse(start!.body!)).toEqual({
		seeds: ["10.0.0.1", "10.0.0.9"],
		snmp: { version: "2c", community: "lab-ro" },
	});
	expect(
		await screen.findByText(/Running: 0 of 2 devices visited/),
	).toBeInTheDocument();
	expect(screen.getByLabelText("SNMP v2c community")).toHaveValue("");

	expect(
		await screen.findByText(/Running: 2 of 3 devices visited/),
	).toBeInTheDocument();
	expect(
		within(screen.getByRole("list", { name: "Device errors" })).getByText(
			/10\.0\.0\.9: request timeout/,
		),
	).toBeInTheDocument();

	expect(
		await screen.findByText(/Done: 3 of 3 devices visited/),
	).toBeInTheDocument();
	const polls = calls.filter((c) => c.url === "/api/v1/discoveries/1").length;
	await new Promise((r) => setTimeout(r, 30));
	expect(calls.filter((c) => c.url === "/api/v1/discoveries/1")).toHaveLength(
		polls,
	);

	fireEvent.click(screen.getByRole("button", { name: "Review import" }));
	const preview = await screen.findByRole("region", { name: "Import preview" });
	expect(within(preview).getByText(/2 nodes and 1 links/)).toBeInTheDocument();
	expect(
		within(preview).getByText("add router router:a.lab"),
	).toBeInTheDocument();

	fireEvent.click(
		within(preview).getByRole("button", { name: "Confirm import" }),
	);
	expect(await screen.findByText(/now in the graph/)).toBeInTheDocument();
	expect(
		calls.some(
			(c) => c.method === "POST" && c.url === "/api/v1/imports/IMP1/confirm",
		),
	).toBe(true);
	expect(onImported).toHaveBeenCalledOnce();
});

test("a running discovery can be cancelled and then offers no import", async () => {
	const calls = fakeServer([{ ...base }]);
	render(<DiscoverPanel pollMs={5} />);

	startRun("10.0.0.1", "lab-ro");
	fireEvent.click(await screen.findByRole("button", { name: "Cancel" }));

	expect(
		await screen.findByText(/Cancelled: 0 of 2 devices visited/),
	).toBeInTheDocument();
	expect(
		await screen.findByText("cancelled before it finished; nothing was staged"),
	).toBeInTheDocument();
	expect(calls.some((c) => c.method === "DELETE")).toBe(true);
	expect(screen.queryByRole("button", { name: "Review import" })).toBeNull();
});

test("a discovery that found nothing says so with its device errors and offers no import", async () => {
	fakeServer([
		{
			...base,
			state: "failed",
			reason: "nothing-found",
			error: "found no device, interface or link; nothing was staged",
			finishedAt: "2026-12-11T10:00:05Z",
			devicesVisited: 2,
			errors: [timeout],
		},
	]);
	render(<DiscoverPanel pollMs={5} />);

	startRun("10.0.0.1", "lab-ro");

	expect(
		await screen.findByText(/Found nothing: 2 of 2 devices visited/),
	).toBeInTheDocument();
	expect(
		screen.getByText("found no device, interface or link; nothing was staged"),
	).toBeInTheDocument();
	expect(
		within(screen.getByRole("list", { name: "Device errors" })).getByText(
			/10\.0\.0\.9/,
		),
	).toBeInTheDocument();
	expect(screen.queryByRole("button", { name: "Review import" })).toBeNull();
});

test("a refused start shows the server's error", async () => {
	vi.stubGlobal(
		"fetch",
		vi.fn(async () =>
			json(
				{ error: "discovery 1 is still running; wait for it or cancel it" },
				409,
			),
		),
	);
	render(<DiscoverPanel />);
	startRun("10.0.0.1", "lab-ro");
	expect(await screen.findByRole("alert")).toHaveTextContent("still running");
});
